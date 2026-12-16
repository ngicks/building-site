// Package scaffold creates the builder VM's base disk.
//
// A scaffold VM boots a stock Fedora cloud image under Lima, builds the
// builder VM's bootc image inside itself, installs that image over its own
// root, restarts into it, removes the old OS, resets its identity and powers
// off. Its disk then becomes the base disk.
//
// The machine definition named [MachineName] describes the VM, and the builder
// definition provides the image. The phase sequence and the guest scripts are
// fixed here and are not configurable through resources, since every phase
// depends on what the previous one left behind.
package scaffold

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"time"

	"github.com/ngicks/building-site/builder/internal/artifact"
	"github.com/ngicks/building-site/builder/internal/commwrap/limactl"
)

const (
	// MachineName is the machine definition the scaffold VM boots from.
	MachineName = "scaffold"
	// MachineProfile is the Lima template inside the machine definition.
	MachineProfile = "lima.yaml"
	// Containerfile is the image definition inside the builder definition. The
	// builder definition is its build context.
	Containerfile = "Containerfile"
)

const (
	imageRef        = "localhost/building-site/builder-vm:scaffold"
	guestContextDir = "/var/tmp/building-site-builder"
	resetUnit       = "building-site-reset"
	statusRunning   = "Running"
	statusStopped   = "Stopped"
)

var (
	//go:embed script/install.sh
	installScript string
	//go:embed script/cleanup-oldroot.sh
	cleanupScript string
	//go:embed script/reset.sh
	resetScript string
)

// Vm is the subset of *limactl.Cli the scaffold drives.
type Vm interface {
	Status(ctx context.Context, name string) (string, error)
	Create(ctx context.Context, name string, profile fs.FS, profileName string, ov limactl.Overrides) error
	Start(ctx context.Context, name string) error
	Stop(ctx context.Context, name string) error
	Delete(ctx context.Context, name string) error
	Shell(ctx context.Context, name string, args ...string) error
	ShellInput(ctx context.Context, name string, in io.Reader, args ...string) error
	ForgetHostKeys(ctx context.Context, name string) error
	DiskPath(ctx context.Context, name string) (string, error)
}

// ImageConverter is the subset of *qemuimg.Cli the scaffold uses.
type ImageConverter interface {
	ConvertQcow2(ctx context.Context, src, dst string) error
}

type Scaffolder struct {
	vm     Vm
	img    ImageConverter
	cpus   int
	memory func() (string, error)
	log    io.Writer

	pollInterval    time.Duration
	powerOffTimeout time.Duration
	cleanupTimeout  time.Duration
}

// New returns a Scaffolder. memory returns the Lima memory size of the VM.
// log receives progress messages; nil discards them.
func New(vm Vm, img ImageConverter, cpus int, memory func() (string, error), log io.Writer) *Scaffolder {
	if log == nil {
		log = io.Discard
	}
	return &Scaffolder{
		vm:              vm,
		img:             img,
		cpus:            cpus,
		memory:          memory,
		log:             log,
		pollInterval:    5 * time.Second,
		powerOffTimeout: 15 * time.Minute,
		cleanupTimeout:  10 * time.Minute,
	}
}

// InstanceName returns the scaffold VM's Lima instance name for arch.
func InstanceName(arch artifact.Arch) string {
	return "building-site-" + MachineName + "-" + arch.String()
}

// Run scaffolds a base disk for arch and writes it as a standalone qcow2 to
// out. machine is the machine definition and builder the builder definition.
//
// The scaffold VM is deleted afterwards, also on failure and cancellation. A
// failure to delete it is only logged.
func (s *Scaffolder) Run(ctx context.Context, arch artifact.Arch, machine, builder fs.FS, out string) (err error) {
	name := InstanceName(arch)
	// A previous run that was killed leaves its VM behind, and Create would
	// refuse the taken name.
	if err := s.deleteVm(ctx, name); err != nil {
		return fmt.Errorf("deleting leftover VM %s: %w", name, err)
	}
	defer func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.cleanupTimeout)
		defer cancel()
		if derr := s.deleteVm(cctx, name); derr != nil {
			s.logf(arch, "warning: deleting VM %s: %v", name, derr)
		}
	}()

	memory, err := s.memory()
	if err != nil {
		return err
	}
	s.logf(arch, "creating VM %s", name)
	err = s.vm.Create(ctx, name, machine, MachineProfile, limactl.Overrides{
		// A native guest per arch, as for artifact builds: the guest that
		// matches the host runs accelerated and the other one is emulated.
		Arch:   arch.LimaArch(),
		Cpus:   s.cpus,
		Memory: memory,
	})
	if err := s.started(ctx, arch, name, err); err != nil {
		return fmt.Errorf("creating VM %s: %w", name, err)
	}

	s.logf(arch, "building the builder VM image")
	if err := s.copyContext(ctx, name, builder); err != nil {
		return fmt.Errorf("copying the builder definition into VM %s: %w", name, err)
	}
	if err := s.vm.Shell(ctx, name, "sudo", "podman", "build",
		"-t", imageRef, "-f", guestContextDir+"/"+Containerfile, guestContextDir); err != nil {
		return fmt.Errorf("building the builder VM image: %w", err)
	}

	s.logf(arch, "installing the image over the running root")
	if err := s.vm.Shell(ctx, name, "sudo", "bash", "-c", installScript, "install", imageRef); err != nil {
		return fmt.Errorf("installing the builder VM image: %w", err)
	}
	// The installed system has new SSH host keys, which Lima would reject.
	if err := s.restart(ctx, arch, name, true); err != nil {
		return fmt.Errorf("restarting into the installed system: %w", err)
	}

	s.logf(arch, "removing the old OS")
	if err := s.vm.Shell(ctx, name, "sudo", "bash", "-c", cleanupScript, "cleanup-oldroot"); err != nil {
		return fmt.Errorf("removing the old OS: %w", err)
	}
	// The cleanup leaves /sysroot mounted read-write; a reboot remounts it
	// read-only as on every later boot.
	if err := s.restart(ctx, arch, name, false); err != nil {
		return fmt.Errorf("restarting after removing the old OS: %w", err)
	}

	s.logf(arch, "resetting identity and powering off")
	// The reset kills the ssh session's user, which may tear down this shell
	// before it reports success. Only the power-off tells whether it ran.
	resetErr := s.vm.Shell(ctx, name, "sh", "-c",
		`exec sudo systemd-run --unit=`+resetUnit+` --no-block --collect bash -c "$1" reset "$(id -un)"`,
		"sh", resetScript)
	if err := s.waitStopped(ctx, name); err != nil {
		return fmt.Errorf("waiting for VM %s to power off: %w", name, errors.Join(resetErr, err))
	}
	if resetErr != nil {
		s.logf(arch, "warning: the reset session failed, but VM %s powered off: %v", name, resetErr)
	}

	disk, err := s.vm.DiskPath(ctx, name)
	if err != nil {
		return err
	}
	s.logf(arch, "converting %s to %s", disk, out)
	if err := s.img.ConvertQcow2(ctx, disk, out); err != nil {
		return fmt.Errorf("converting the disk of VM %s: %w", name, err)
	}
	return nil
}

// started accepts a failed `limactl start` when the VM is up anyway.
//
// Dirty workaround: limactl 2.3 start sometimes exits non-zero after failing
// to parse its own host agent's event stream ("failed to unmarshal ... as
// events.Event"), although the VM finished booting.
func (s *Scaffolder) started(ctx context.Context, arch artifact.Arch, name string, startErr error) error {
	if startErr == nil || ctx.Err() != nil {
		return startErr
	}
	status, err := s.vm.Status(ctx, name)
	if err != nil || status != statusRunning {
		return startErr
	}
	// A running host agent does not prove that ssh works.
	if err := s.vm.Shell(ctx, name, "true"); err != nil {
		return errors.Join(startErr, err)
	}
	s.logf(arch, "warning: limactl start failed, but VM %s is running and reachable: %v", name, startErr)
	return nil
}

// restart stops the VM gracefully and starts it again. forgetHostKeys drops
// the pinned SSH host keys in between.
func (s *Scaffolder) restart(ctx context.Context, arch artifact.Arch, name string, forgetHostKeys bool) error {
	s.logf(arch, "restarting VM %s", name)
	if err := s.vm.Stop(ctx, name); err != nil {
		return err
	}
	if forgetHostKeys {
		if err := s.vm.ForgetHostKeys(ctx, name); err != nil {
			return err
		}
	}
	return s.started(ctx, arch, name, s.vm.Start(ctx, name))
}

func (s *Scaffolder) logf(arch artifact.Arch, format string, args ...any) {
	_, _ = fmt.Fprintf(s.log, "bootstrap %s: %s\n", arch, fmt.Sprintf(format, args...))
}
