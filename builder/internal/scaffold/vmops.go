package scaffold

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"time"

	"golang.org/x/sync/errgroup"
)

// copyContext streams the builder definition into guestContextDir as a tar.
// Streaming avoids limactl copy, whose directory semantics differ between its
// rsync and scp backends.
func (s *Scaffolder) copyContext(ctx context.Context, name string, builder fs.FS) error {
	pr, pw := io.Pipe()
	var g errgroup.Group
	g.Go(func() error {
		tw := tar.NewWriter(pw)
		err := tw.AddFS(builder)
		if err == nil {
			err = tw.Close()
		}
		_ = pw.CloseWithError(err)
		return err
	})
	g.Go(func() error {
		err := s.vm.ShellInput(ctx, name, pr, "sudo", "sh", "-c",
			`rm -rf "$1" && mkdir -p "$1" && tar -x -C "$1" -f -`, "sh", guestContextDir)
		// Unblocks the writer when the guest side ends early.
		_ = pr.CloseWithError(errors.Join(err, io.ErrClosedPipe))
		return err
	})
	return g.Wait()
}

// waitStopped waits for the guest to power itself off.
func (s *Scaffolder) waitStopped(ctx context.Context, name string) error {
	ctx, cancel := context.WithTimeout(ctx, s.powerOffTimeout)
	defer cancel()
	t := time.NewTicker(s.pollInterval)
	defer t.Stop()
	for {
		status, err := s.vm.Status(ctx, name)
		if err != nil {
			return err
		}
		switch status {
		case statusStopped:
			return nil
		case "":
			return fmt.Errorf("VM %s disappeared", name)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("VM %s is still %s: %w", name, status, context.Cause(ctx))
		case <-t.C:
		}
	}
}

// deleteVm stops the VM gracefully when it runs, then deletes it. A graceful
// stop comes first because a forced one can lose guest writes. The delete
// is forced, so a failed stop still leaves no VM behind.
func (s *Scaffolder) deleteVm(ctx context.Context, name string) error {
	status, err := s.vm.Status(ctx, name)
	if err != nil || status == "" {
		return err
	}
	var stopErr error
	if status == statusRunning {
		stopErr = s.vm.Stop(ctx, name)
	}
	if err := s.vm.Delete(ctx, name); err != nil {
		return errors.Join(stopErr, err)
	}
	return nil
}
