package scaffold

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/ngicks/building-site/builder/internal/artifact"
	"github.com/ngicks/building-site/builder/internal/resourcedir"
)

const (
	// BaseFile is the base disk's file name in the base dir.
	BaseFile = "base.qcow2"
	// MetaFile records what the base disk was made from.
	MetaFile = "base.json"

	// sequenceVersion enters the input hash. Bump it when a change to the
	// phase sequence in Go should invalidate existing base disks.
	sequenceVersion = "1"
)

type EnsureOption struct {
	Arch    artifact.Arch
	Machine resourcedir.Machine
	Builder resourcedir.Builder
	// Dir is the base dir of Arch. It receives BaseFile and MetaFile.
	Dir string
	// Recreate scaffolds even when the base disk is current.
	Recreate bool
}

type Result struct {
	// Path is the base disk.
	Path string
	// InputHash is the base disk's Meta.InputHash.
	InputHash string
	// Skipped reports that the base disk was current and left alone.
	Skipped bool
}

// Meta is the content of MetaFile.
type Meta struct {
	Arch artifact.Arch `json:"arch"`
	// InputHash covers the machine and builder definitions and the scaffold's
	// own scripts.
	InputHash string    `json:"inputHash"`
	CreatedAt time.Time `json:"createdAt"`

	Unknown map[string]any `json:",embed"`
}

func (m Meta) Validate() error {
	if len(m.Unknown) > 0 {
		slog.Warn("scaffold: unknown fields in "+MetaFile, slog.Any("keys", slices.Sorted(maps.Keys(m.Unknown))))
	}
	return nil
}

// Ensure makes the base disk in opt.Dir current. It skips the work when
// MetaFile records the current inputs for an existing base disk, unless
// opt.Recreate is set.
func (s *Scaffolder) Ensure(ctx context.Context, opt EnsureOption) (Result, error) {
	if err := checkSources(opt.Machine, opt.Builder); err != nil {
		return Result{}, err
	}
	hash, err := InputHash(opt.Machine.Fs(), opt.Builder.Fs())
	if err != nil {
		return Result{}, err
	}
	base := filepath.Join(opt.Dir, BaseFile)
	res := Result{Path: base, InputHash: hash}
	reason := "recreation requested"
	if !opt.Recreate {
		if reason = s.staleReason(opt.Dir, opt.Arch, hash); reason == "" {
			s.logf(opt.Arch, "%s is current", base)
			res.Skipped = true
			return res, nil
		}
	}
	s.logf(opt.Arch, "scaffolding %s: %s", base, reason)

	if err := os.MkdirAll(opt.Dir, 0o755); err != nil {
		return Result{}, err
	}
	// The old base stays until the new one replaces it, but without its meta
	// it no longer counts as current, also when this run fails.
	if err := removeIfExists(filepath.Join(opt.Dir, MetaFile)); err != nil {
		return Result{}, err
	}
	// The temp file sits next to base so that the rename stays on one file
	// system. A fixed name lets the next run remove what a killed run left.
	tmp := base + ".tmp"
	if err := removeIfExists(tmp); err != nil {
		return Result{}, err
	}
	if err := s.Run(ctx, opt.Arch, opt.Machine.Fs(), opt.Builder.Fs(), tmp); err != nil {
		return Result{}, errors.Join(err, removeIfExists(tmp))
	}
	if err := os.Rename(tmp, base); err != nil {
		return Result{}, errors.Join(err, removeIfExists(tmp))
	}
	meta := Meta{Arch: opt.Arch, InputHash: hash, CreatedAt: time.Now().UTC()}
	if err := writeMeta(opt.Dir, meta); err != nil {
		return Result{}, err
	}
	s.logf(opt.Arch, "wrote %s", base)
	return res, nil
}

// staleReason returns why the base disk in dir must be scaffolded, or "" when
// it is current.
func (s *Scaffolder) staleReason(dir string, arch artifact.Arch, hash string) string {
	if _, err := os.Stat(filepath.Join(dir, BaseFile)); err != nil {
		return "no base disk: " + err.Error()
	}
	b, err := os.ReadFile(filepath.Join(dir, MetaFile))
	if err != nil {
		return "no " + MetaFile + ": " + err.Error()
	}
	var m Meta
	if err := json.Unmarshal(b, &m); err != nil {
		return "unreadable " + MetaFile + ": " + err.Error()
	}
	_ = m.Validate()
	switch {
	case m.Arch != arch:
		return fmt.Sprintf("%s is for arch %s", MetaFile, m.Arch)
	case m.InputHash != hash:
		return "the machine or builder definition changed"
	}
	return ""
}

// checkSources fails before any slow VM work when a definition lacks its
// notable file.
func checkSources(machine resourcedir.Machine, builder resourcedir.Builder) error {
	for _, open := range []func() (resourcedir.RawFile, error){machine.LimaYamlRaw, builder.ContainerfileRaw} {
		f, err := open()
		if err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	return nil
}

// InputHash returns the hash of everything a base disk is made from: the
// machine and builder definitions, the embedded scripts and sequenceVersion.
func InputHash(machine, builder fs.FS) (string, error) {
	h := sha256.New()
	put := func(parts ...string) {
		for _, p := range parts {
			// A length prefix keeps distinct inputs from concatenating alike.
			_, _ = fmt.Fprintf(h, "%d:%s", len(p), p)
		}
	}
	put("sequence", sequenceVersion)
	put("script/install.sh", installScript)
	put("script/cleanup-oldroot.sh", cleanupScript)
	put("script/reset.sh", resetScript)
	for _, t := range []struct {
		prefix string
		fsys   fs.FS
	}{{"machine", machine}, {"builder", builder}} {
		// fs.WalkDir visits entries in lexical order, so the hash does not
		// depend on directory listing order.
		err := fs.WalkDir(t.fsys, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := t.prefix + "/" + p
			switch {
			case d.IsDir():
				put("dir", name)
			case d.Type().IsRegular():
				b, err := fs.ReadFile(t.fsys, p)
				if err != nil {
					return err
				}
				put("file", name, string(b))
			case d.Type()&fs.ModeSymlink != 0:
				target, err := fs.ReadLink(t.fsys, p)
				if err != nil {
					return err
				}
				put("symlink", name, target)
			default:
				return fmt.Errorf("%s: unsupported file type %v", name, d.Type())
			}
			return nil
		})
		if err != nil {
			return "", fmt.Errorf("hashing the %s definition: %w", t.prefix, err)
		}
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

func writeMeta(dir string, m Meta) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	p := filepath.Join(dir, MetaFile)
	if err := os.WriteFile(p+".tmp", append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

func removeIfExists(p string) error {
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
