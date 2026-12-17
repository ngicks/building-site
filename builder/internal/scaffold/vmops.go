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

	"github.com/ngicks/building-site/builder/internal/commwrap/limactl"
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
		case limactl.StatusStopped:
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
