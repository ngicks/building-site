package build

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// gitCheckout ensures dir holds url checked out at ref, which is anything
// `git checkout` accepts, such as tags/v1.2.3. An existing work tree
// is fetched and re-checked-out; otherwise url is cloned fresh.
func gitCheckout(ctx context.Context, dir, url, ref string) error {
	if _, err := exec.LookPath("git"); err != nil {
		return fmt.Errorf("git not found on PATH (required to fetch %s): %w", url, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		if err := git(ctx, dir, "fetch", "--tags", "--force", "origin"); err != nil {
			return fmt.Errorf("fetching %s: %w", url, err)
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			return err
		}
		if err := git(ctx, "", "clone", url, dir); err != nil {
			return fmt.Errorf("cloning %s: %w", url, err)
		}
	}
	if err := git(ctx, dir, "checkout", "-f", ref); err != nil {
		return fmt.Errorf("checking out %s: %w", ref, err)
	}
	return nil
}

// git sends git's stdout to stderr to keep the tool's own stdout clean while
// still surfacing git's progress.
func git(ctx context.Context, dir string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
