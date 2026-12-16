// Package qemuimg drives disk image conversion through the qemu-img CLI.
package qemuimg

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
)

type Cli struct {
	path string
}

func Find() (*Cli, error) {
	path, err := exec.LookPath("qemu-img")
	if err != nil {
		return nil, errors.New("qemu-img not found: install QEMU, which Lima's qemu driver needs as well")
	}
	return &Cli{path: path}, nil
}

// ConvertQcow2 writes src as a standalone qcow2 image at dst. The output has
// no backing file and holds only allocated clusters, so it is also compacted.
func (c *Cli) ConvertQcow2(ctx context.Context, src, dst string) error {
	return c.run(ctx, "convert", "-O", "qcow2", src, dst)
}

func (c *Cli) run(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, c.path, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("qemu-img %s: %w", args[0], err)
	}
	return nil
}
