package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/ngicks/building-site/builder/internal/commwrap/limactl"
	"github.com/ngicks/building-site/builder/internal/resourcedir/configjson"
	"github.com/ngicks/building-site/builder/internal/tmpl"
)

// guestWorkDir is where the per-arch host work dir is mounted inside the VM.
const guestWorkDir = "/mnt/building-site/work"

// vmDriver is the subset of *limactl.Cli that the lima runner uses.
type vmDriver interface {
	Status(ctx context.Context, name string) (string, error)
	MountLocation(ctx context.Context, name, mountPoint string) (string, error)
	Create(ctx context.Context, name string, profile fs.FS, profileName string, ov limactl.Overrides) error
	Start(ctx context.Context, name string) error
	Stop(ctx context.Context, name string) error
	Delete(ctx context.Context, name string) error
	Shell(ctx context.Context, name string, args ...string) error
}

// limaRunner builds each arch in its own persistent Lima instance with a
// native guest of that arch.
type limaRunner struct {
	vm       vmDriver
	cpus     int
	memory   func() (string, error)
	def      *Definition
	cfg      configjson.LimaRunner
	script   string
	recreate bool
	confirm  func(prompt string) (bool, error)
	log      io.Writer
}

func (r *limaRunner) prepare(ctx context.Context, j job) error {
	if err := os.MkdirAll(j.workDir, 0o755); err != nil {
		return fmt.Errorf("creating work dir: %w", err)
	}
	name := InstanceName(j.name, j.arch)
	if err := r.ensureVm(ctx, name, j); err != nil {
		return fmt.Errorf("provisioning VM %s: %w", name, err)
	}
	return nil
}

func (r *limaRunner) run(ctx context.Context, j job) error {
	data := j.data.
		With("GuestWorkDir", guestWorkDir).
		With("GuestSourceDir", path.Join(guestWorkDir, j.sourceDir))
	args := make([]string, 0, len(r.cfg.Args))
	for _, a := range r.cfg.Args {
		s, err := tmpl.Render("runner.args", a, data)
		if err != nil {
			return err
		}
		args = append(args, s)
	}
	// bash -c takes the script as an argument, so the build keeps the
	// terminal on stdin and the script needs no exec bit or guest-side copy.
	shellArgs := append([]string{"bash", "-c", r.script, path.Base(r.cfg.Script)}, args...)
	if err := r.vm.Shell(ctx, InstanceName(j.name, j.arch), shellArgs...); err != nil {
		return fmt.Errorf("building in VM: %w", err)
	}
	return nil
}

// finish stops the VM so its memory is free for the next arch's VM. The
// instance itself is kept for reuse.
func (r *limaRunner) finish(ctx context.Context, j job) {
	name := InstanceName(j.name, j.arch)
	if err := r.vm.Stop(ctx, name); err != nil {
		_, _ = fmt.Fprintf(r.log, "warning: stopping VM %s: %v\n", name, err)
	}
}

func (r *limaRunner) ensureVm(ctx context.Context, name string, j job) error {
	status, err := r.vm.Status(ctx, name)
	if err != nil {
		return err
	}

	// A persistent instance keeps the mount it was created with, and Lima
	// does not re-apply mounts on reuse. Building against a different work
	// dir would read a stale tree, so such an instance is recreated.
	recreate := r.recreate && status != ""
	if status != "" && !recreate {
		mount, err := r.vm.MountLocation(ctx, name, guestWorkDir)
		if err != nil {
			return err
		}
		if !sameDir(mount, j.workDir) {
			recreate = true
		}
	}

	if (status == "" || recreate) && r.confirm != nil {
		verb := "created"
		if recreate {
			verb = "recreated"
		}
		ok, err := r.confirm(fmt.Sprintf(
			"Lima VM %q (%s guest) must be %s. This is slow. Proceed?", name, j.arch.LimaArch(), verb))
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("aborted by user")
		}
	}

	if recreate {
		if err := r.vm.Delete(ctx, name); err != nil {
			return err
		}
		status = ""
	}
	switch status {
	case "":
		memory, err := r.memory()
		if err != nil {
			return err
		}
		return r.vm.Create(ctx, name, r.def.Dir, r.cfg.Profile, limactl.Overrides{
			// A native guest per arch, instead of qemu binfmt cross-building in
			// one VM: the calling host may be amd64 or arm64, so whichever arch
			// matches the host runs hardware-accelerated and the other falls
			// back to full-system emulation, with no binfmt setup in the guest.
			Arch:   j.arch.LimaArch(),
			Cpus:   r.cpus,
			Memory: memory,
			Mounts: []limactl.Mount{{
				Location:   j.workDir,
				MountPoint: guestWorkDir,
				Writable:   true,
			}},
		})
	case "Running":
		return nil
	default:
		return r.vm.Start(ctx, name)
	}
}

func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return a == b
	}
	return resolveDir(a) == resolveDir(b)
}

func resolveDir(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r
	}
	return abs
}
