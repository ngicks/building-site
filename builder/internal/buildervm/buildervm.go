// Package buildervm keeps the long-lived builder VM of each arch.
//
// The builder VM is a Lima instance created from the base disk that package
// scaffold makes. Lima copies the base disk into the instance at creation, and
// the instance is kept across Up calls and across stop and start. A Lima disk
// per arch holds the rootful podman storage. It outlives the instance, so a
// new base disk replaces only the instance.
//
// The machine definition [MachineRef] describes the VM. It is a bootc machine,
// whose image already holds its units and rootfs, so Up copies no files into
// the guest. The sequence is fixed here and is not configurable through
// resources.
package buildervm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/ngicks/building-site/builder/internal/artifact"
	"github.com/ngicks/building-site/builder/internal/commwrap/limactl"
	"github.com/ngicks/building-site/builder/internal/resourcedir"
)

// The machine definition the builder VM boots from is
// machine/profile/<MachineName>/<MachineVariant>.
const (
	MachineName    = "builder"
	MachineVariant = "default"
)

// MachineRef returns the ref of the machine definition the builder VM boots
// from.
func MachineRef() resourcedir.Ref {
	return resourcedir.Ref{Name: MachineName, Variant: MachineVariant}
}

const (
	// dataMountPoint is rootful podman's default storage dir, so podman needs
	// no configuration to keep its storage on the data disk.
	dataMountPoint = "/var/lib/containers"
	dataFsType     = "ext4"
	// dataDiskSize is a virtual size. The qcow2 file grows with use.
	dataDiskSize = "100GiB"
)

// State is what Up or Down did to an instance or found it in.
type State string

const (
	StateCreated State = "created"
	StateStarted State = "started"
	StateRunning State = "running"
	StateStopped State = "stopped"
	StateAbsent  State = "absent"
)

// Result reports one instance.
type Result struct {
	Arch     artifact.Arch
	Instance string
	State    State
}

// Vm is the subset of *limactl.Cli the builder VM drives.
type Vm interface {
	Status(ctx context.Context, name string) (string, error)
	Create(ctx context.Context, name string, profile fs.FS, profileName string, ov limactl.Overrides) error
	Start(ctx context.Context, name string) error
	Stop(ctx context.Context, name string) error
	Delete(ctx context.Context, name string) error
	Shell(ctx context.Context, name string, args ...string) error
	DiskExists(ctx context.Context, name string) (bool, error)
	DiskCreate(ctx context.Context, name, size string) error
}

type Machine struct {
	vm     Vm
	cpus   int
	memory func() (string, error)
	log    io.Writer
}

// New returns a Machine. memory returns the Lima memory size of the VM.
// log receives progress messages; nil discards them.
func New(vm Vm, cpus int, memory func() (string, error), log io.Writer) *Machine {
	if log == nil {
		log = io.Discard
	}
	return &Machine{vm: vm, cpus: cpus, memory: memory, log: log}
}

// instanceName returns the builder VM's Lima instance name for arch. It leaves
// out MachineVariant: one builder VM per arch exists, whichever variant it
// boots, and its data disk keeps the name across variants.
func instanceName(arch artifact.Arch) string {
	return "building-site-" + MachineName + "-" + arch.String()
}

type UpOption struct {
	Arch    artifact.Arch
	Machine resourcedir.MachineProfile
	// Base is the base disk, and BaseHash the input hash it was made from.
	Base     string
	BaseHash string
	// Dir receives recordFile. It must outlive the instance.
	Dir string
}

// Up brings the builder VM of opt.Arch up and returns its instance.
//
// An instance created from another base than opt.BaseHash is deleted and
// created again from opt.Base. The data disk is kept.
func (m *Machine) Up(ctx context.Context, opt UpOption) (Result, error) {
	name := instanceName(opt.Arch)
	res := Result{Arch: opt.Arch, Instance: name}
	status, err := m.vm.Status(ctx, name)
	if err != nil {
		return res, err
	}
	if status != "" {
		if reason := m.stale(opt, status); reason != "" {
			m.logf(opt.Arch, "recreating VM %s: %s", name, reason)
			// The record goes first, so a failure below leaves the instance
			// stale for the next run.
			if err := removeIfExists(filepath.Join(opt.Dir, recordFile)); err != nil {
				return res, err
			}
			if err := limactl.DeleteGracefully(ctx, m.vm, name); err != nil {
				return res, fmt.Errorf("deleting stale VM %s: %w", name, err)
			}
			status = ""
		}
	}

	switch status {
	case "":
		if err := m.create(ctx, opt); err != nil {
			return res, err
		}
		res.State = StateCreated
	case limactl.StatusRunning:
		m.logf(opt.Arch, "VM %s is running", name)
		res.State = StateRunning
	default:
		m.logf(opt.Arch, "starting VM %s", name)
		if err := m.started(ctx, opt.Arch, name, m.vm.Start(ctx, name)); err != nil {
			return res, fmt.Errorf("starting VM %s: %w", name, err)
		}
		res.State = StateStarted
	}

	// Without the data disk, podman would silently fill the root disk.
	if err := m.vm.Shell(ctx, name, "mountpoint", "-q", dataMountPoint); err != nil {
		return res, fmt.Errorf("VM %s has no data disk at %s: %w", name, dataMountPoint, err)
	}
	return res, nil
}

// Down stops the builder VM of arch gracefully. It keeps the instance and the
// data disk.
func (m *Machine) Down(ctx context.Context, arch artifact.Arch) (Result, error) {
	name := instanceName(arch)
	res := Result{Arch: arch, Instance: name}
	status, err := m.vm.Status(ctx, name)
	if err != nil {
		return res, err
	}
	switch status {
	case "":
		res.State = StateAbsent
	case limactl.StatusStopped:
		res.State = StateStopped
	default:
		m.logf(arch, "stopping VM %s", name)
		// limactl stop is graceful. A forced stop can lose writes to the
		// data disk.
		if err := m.vm.Stop(ctx, name); err != nil {
			return res, fmt.Errorf("stopping VM %s: %w", name, err)
		}
		res.State = StateStopped
	}
	return res, nil
}

// stale returns why the existing instance must be recreated, or "".
func (m *Machine) stale(opt UpOption, status string) string {
	if status != limactl.StatusRunning && status != limactl.StatusStopped {
		return "its status is " + status
	}
	rec, err := readRecord(opt.Dir)
	switch {
	case err != nil:
		// The record is written only after a successful create, so a missing
		// one means an interrupted create or an unknown base.
		return "no usable record of its base: " + err.Error()
	case rec.Arch != opt.Arch:
		return fmt.Sprintf("its record is for arch %s", rec.Arch)
	case rec.BaseInputHash != opt.BaseHash:
		return "the base disk changed"
	}
	return ""
}

func (m *Machine) create(ctx context.Context, opt UpOption) error {
	name := instanceName(opt.Arch)
	if err := removeIfExists(filepath.Join(opt.Dir, recordFile)); err != nil {
		return err
	}
	if err := m.ensureDataDisk(ctx, opt.Arch); err != nil {
		return err
	}
	profile, err := opt.Machine.LimaProfile()
	if err != nil {
		return err
	}
	memory, err := m.memory()
	if err != nil {
		return err
	}
	m.logf(opt.Arch, "creating VM %s from %s", name, opt.Base)
	err = m.vm.Create(ctx, name, opt.Machine.Fs(), profile, limactl.Overrides{
		// A native guest per arch: the guest that matches the host runs
		// accelerated and the other one is emulated.
		Arch:   opt.Arch.LimaArch(),
		Cpus:   m.cpus,
		Memory: memory,
		Images: []limactl.Image{{Location: opt.Base, Arch: opt.Arch.LimaArch()}},
		AdditionalDisks: []limactl.AdditionalDisk{{
			Name:       dataDiskName(opt.Arch),
			Format:     true,
			FsType:     dataFsType,
			MountPoint: dataMountPoint,
		}},
	})
	if err := m.started(ctx, opt.Arch, name, err); err != nil {
		return fmt.Errorf("creating VM %s from machine %s in layer %s: %w", name, opt.Machine.Ref(), opt.Machine.Layer(), err)
	}
	return writeRecord(opt.Dir, record{Arch: opt.Arch, BaseInputHash: opt.BaseHash, CreatedAt: time.Now().UTC()})
}

func (m *Machine) ensureDataDisk(ctx context.Context, arch artifact.Arch) error {
	name := dataDiskName(arch)
	ok, err := m.vm.DiskExists(ctx, name)
	if err != nil || ok {
		return err
	}
	m.logf(arch, "creating data disk %s", name)
	if err := m.vm.DiskCreate(ctx, name, dataDiskSize); err != nil {
		return fmt.Errorf("creating data disk %s: %w", name, err)
	}
	return nil
}

// dataDiskName returns the Lima disk name of the data disk for arch.
func dataDiskName(arch artifact.Arch) string {
	return instanceName(arch) + "-data"
}

func (m *Machine) started(ctx context.Context, arch artifact.Arch, name string, startErr error) error {
	recovered, err := limactl.Started(ctx, m.vm, name, startErr)
	if recovered {
		m.logf(arch, "warning: limactl start failed, but VM %s is running and reachable: %v", name, startErr)
	}
	return err
}

func (m *Machine) logf(arch artifact.Arch, format string, args ...any) {
	_, _ = fmt.Fprintf(m.log, "builder %s: %s\n", arch, fmt.Sprintf(format, args...))
}

func removeIfExists(p string) error {
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
