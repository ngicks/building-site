package limactl

import (
	"context"
	"errors"
)

// Instance statuses as Status reports them.
const (
	StatusRunning = "Running"
	StatusStopped = "Stopped"
)

// Prober is the subset of *Cli that Started uses.
type Prober interface {
	Status(ctx context.Context, name string) (string, error)
	Shell(ctx context.Context, name string, args ...string) error
}

// Started checks the result startErr of Create or Start of the instance name.
// It returns nil when startErr is nil. It also returns nil when the VM runs
// and answers over ssh, and then reports recovered so the caller can log
// startErr as a warning.
//
// Dirty workaround: limactl 2.3 start sometimes exits non-zero after failing
// to parse its own host agent's event stream ("failed to unmarshal ... as
// events.Event"), although the VM finished booting.
func Started(ctx context.Context, vm Prober, name string, startErr error) (recovered bool, err error) {
	if startErr == nil || ctx.Err() != nil {
		return false, startErr
	}
	status, err := vm.Status(ctx, name)
	if err != nil || status != StatusRunning {
		return false, startErr
	}
	// A running host agent does not prove that ssh works.
	if err := vm.Shell(ctx, name, "true"); err != nil {
		return false, errors.Join(startErr, err)
	}
	return true, nil
}

// Remover is the subset of *Cli that DeleteGracefully uses.
type Remover interface {
	Status(ctx context.Context, name string) (string, error)
	Stop(ctx context.Context, name string) error
	Delete(ctx context.Context, name string) error
}

// DeleteGracefully stops the instance name gracefully when it runs, then
// deletes it. It does nothing when the instance does not exist.
//
// A graceful stop comes first because a forced one can lose guest writes,
// also those to additional disks that outlive the instance. The delete is
// forced, so a failed stop still leaves no instance behind.
func DeleteGracefully(ctx context.Context, vm Remover, name string) error {
	status, err := vm.Status(ctx, name)
	if err != nil || status == "" {
		return err
	}
	var stopErr error
	if status == StatusRunning {
		stopErr = vm.Stop(ctx, name)
	}
	if err := vm.Delete(ctx, name); err != nil {
		return errors.Join(stopErr, err)
	}
	return nil
}
