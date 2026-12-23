// Package limactl drives Lima instances through the limactl CLI.
//
// It requires Lima 2.0+ for the `base:` template inheritance used by Create.
package limactl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/ngicks/go-fsys-helper/fsutil"
	"github.com/ngicks/go-fsys-helper/vroot/osfs"
	"go.yaml.in/yaml/v4"
)

// startTimeout replaces limactl's 10 minute default. A guest of a foreign
// architecture runs under full-system emulation, and its first boot installs
// docker, which can take far longer than 10 minutes.
const startTimeout = "--timeout=60m"

type Cli struct {
	path string
}

func Find() (*Cli, error) {
	path, err := exec.LookPath("limactl")
	if err != nil {
		return nil, errors.New("limactl not found: install Lima 2.0+ (https://lima-vm.io), " +
			"e.g. `brew install lima`, `nix profile install nixpkgs#lima`, or `mise use -g lima`")
	}
	return &Cli{path: path}, nil
}

// Status returns the instance status ("Running", "Stopped", ...) or "" when
// the instance does not exist.
func (l *Cli) Status(ctx context.Context, name string) (string, error) {
	rec, ok, err := l.lookup(ctx, name)
	if err != nil || !ok {
		return "", err
	}
	return rec.Status, nil
}

// MountLocation returns the host directory the instance mounts at mountPoint,
// or "" when the instance does not exist or has no such mount.
func (l *Cli) MountLocation(ctx context.Context, name, mountPoint string) (string, error) {
	rec, ok, err := l.lookup(ctx, name)
	if err != nil || !ok {
		return "", err
	}
	// `limactl list --json` omits mounts, so read the instance's rendered config.
	b, err := os.ReadFile(filepath.Join(rec.Dir, "lima.yaml"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	var cfg instanceMounts
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return "", fmt.Errorf("parsing lima.yaml of instance %s: %w", name, err)
	}
	for _, m := range cfg.Mounts {
		if m.MountPoint == mountPoint {
			return m.Location, nil
		}
	}
	return "", nil
}

// Create creates and starts a new instance from profile with ov layered on top.
//
// profile is a directory tree whose profileName file is a plain Lima YAML. The
// tree is materialized into a temporary directory so that relative `base:` and
// script file references inside the profile keep working. Create then writes a
// wrapper YAML next to it:
//
//	base: [<abs path to the materialized profile>]
//	arch: ...
//	cpus: ...
//	memory: ...
//	mounts: [...]
//	images: [...]
//	additionalDisks: [...]
//
// and runs `limactl start --tty=false --name=<name> <wrapper>`. Lima merges a
// base under the local template: local scalars win and the wrapper's lists
// such as mounts, images and additionalDisks come before the profile's, so the
// injected values override the profile without editing it. Lima embeds every base into the instance at creation, so the temporary
// files are not needed after start returns.
//
// Passing the values as `limactl start --set` yq expressions was not chosen:
// host paths would have to be quoted inside the expressions, and the profile
// would have to be a single file with no relative references.
func (l *Cli) Create(
	ctx context.Context,
	name string,
	profile fs.FS,
	profileName string,
	ov Overrides,
) error {
	tmp, err := os.MkdirTemp("", "building-site-lima-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	// limactl would report a missing profile only after a confusing template
	// resolution error.
	if _, err := fs.Stat(profile, profileName); err != nil {
		return fmt.Errorf("lima profile: %w", err)
	}
	profileDir := filepath.Join(tmp, "profile")
	if err := materialize(profileDir, profile); err != nil {
		return fmt.Errorf("materializing lima profile: %w", err)
	}
	body, err := wrapperYaml(filepath.Join(profileDir, filepath.FromSlash(profileName)), ov)
	if err != nil {
		return err
	}
	wrapper := filepath.Join(tmp, "instance.yaml")
	if err := os.WriteFile(wrapper, body, 0o644); err != nil {
		return err
	}
	return l.run(ctx, "start", "--tty=false", startTimeout, "--name="+name, wrapper)
}

// materialize copies src into the new directory dir.
//
// Every copied dir and file gets owner write permission. A source such as
// embed.FS reports its dirs as 0555, and copying that mode verbatim would
// keep the copy from creating the dir's children and the caller from
// removing the copy as a non-root user. os.CopyFS has no hook to change the
// mode, so the copy goes through fsutil.
func materialize(dir string, src fs.FS) error {
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	dst, err := osfs.NewRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = dst.Close() }()
	opt := fsutil.CopyFsOption[*osfs.Root, *osfs.File]{
		MaskChmodMode: func(mode fs.FileMode) fs.FileMode {
			perm := fsutil.MaskChmodMode(mode) | 0o600
			if mode.IsDir() {
				perm |= 0o100
			}
			return perm
		},
	}
	return opt.CopyAll(dst, src, ".")
}

func (l *Cli) Start(ctx context.Context, name string) error {
	return l.run(ctx, "start", "--tty=false", startTimeout, name)
}

func (l *Cli) Stop(ctx context.Context, name string) error {
	return l.run(ctx, "stop", name)
}

func (l *Cli) Delete(ctx context.Context, name string) error {
	return l.run(ctx, "delete", "--force", name)
}

// Shell runs args inside the instance with stdio forwarded. The guest working
// directory is /, because the host's current directory usually does not exist
// in the guest.
func (l *Cli) Shell(ctx context.Context, name string, args ...string) error {
	return l.run(ctx, append([]string{"shell", "--workdir=/", name, "--"}, args...)...)
}

// ShellInput is Shell with stdin read from in instead of the terminal.
func (l *Cli) ShellInput(ctx context.Context, name string, in io.Reader, args ...string) error {
	cmd := exec.CommandContext(ctx, l.path, append([]string{"shell", "--workdir=/", name, "--"}, args...)...)
	cmd.Stdin = in
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("limactl shell: %w", err)
	}
	return nil
}

// DiskPath returns the path of the instance's primary disk image.
//
// Dirty workaround: limactl has no command that reports the disk, so this
// relies on Lima 2.x keeping it as the file "disk" in the instance dir. Lima
// 2.3 keeps it there as one standalone qcow2.
func (l *Cli) DiskPath(ctx context.Context, name string) (string, error) {
	rec, ok, err := l.lookup(ctx, name)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("instance %s does not exist", name)
	}
	p := filepath.Join(rec.Dir, "disk")
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("disk of instance %s: %w", name, err)
	}
	return p, nil
}

// ForgetHostKeys drops the SSH host keys Lima pinned for the instance, so the
// next start accepts the guest's new keys. Call it on a stopped instance
// whose guest OS was replaced.
//
// Dirty workaround: limactl has no command for this. Lima 2.x pins the keys in
// the file ssh.known_hosts in the instance dir and refuses a changed key until
// that file is removed.
func (l *Cli) ForgetHostKeys(ctx context.Context, name string) error {
	rec, ok, err := l.lookup(ctx, name)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("instance %s does not exist", name)
	}
	if err := os.Remove(filepath.Join(rec.Dir, "ssh.known_hosts")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

type instanceRecord struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Dir    string `json:"dir"`
}

func (r instanceRecord) name() string { return r.Name }

type instanceMounts struct {
	Mounts []Mount `yaml:"mounts"`
}

func (l *Cli) lookup(ctx context.Context, name string) (instanceRecord, bool, error) {
	out, err := l.output(ctx, "list", "--json")
	if err != nil {
		return instanceRecord{}, false, err
	}
	return findInstance(out, name)
}

// findInstance scans `limactl list --json` output.
func findInstance(out []byte, name string) (instanceRecord, bool, error) {
	return findRecord[instanceRecord](out, name, "limactl list")
}

// findRecord scans list output, which is one JSON object per line.
func findRecord[T interface{ name() string }](out []byte, name, what string) (T, bool, error) {
	var zero T
	for line := range bytes.Lines(out) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var rec T
		if err := json.Unmarshal(line, &rec); err != nil {
			return zero, false, fmt.Errorf("parsing %s output: %w", what, err)
		}
		if rec.name() == name {
			return rec, true, nil
		}
	}
	return zero, false, nil
}

func (l *Cli) output(ctx context.Context, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, l.path, args...).Output()
	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok && len(exitErr.Stderr) > 0 {
			return nil, fmt.Errorf("limactl %s: %w: %s", args[0], err, bytes.TrimSpace(exitErr.Stderr))
		}
		return nil, fmt.Errorf("limactl %s: %w", args[0], err)
	}
	return out, nil
}

func (l *Cli) run(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, l.path, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("limactl %s: %w", args[0], err)
	}
	return nil
}
