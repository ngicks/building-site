package scaffold

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"time"

	"github.com/ngicks/building-site/builder/pkg/resourcedir"
	"github.com/ngicks/building-site/builder/pkg/resourcedir/configjson"
)

// inputs is what the machine definitions contribute to a base disk.
type inputs struct {
	// machine is the resolved tree of the scaffold machine, and profile the
	// path of its Lima template in it.
	machine fs.FS
	profile string
	// rootfs is laid over the root of the scaffold VM.
	rootfs []tree
	// context is the build context of the builder VM image, and containerfile
	// the path of its image definition in it.
	context       []tree
	containerfile string
}

// tree is a file tree that takes the place dir, "" for the root, in a guest
// dir. A list of trees is laid out in order: a later file replaces an earlier
// one at the same path.
type tree struct {
	dir  string
	fsys fs.FS
}

// resolveInputs reads everything from the definitions that a base disk needs,
// so a broken definition fails before any slow VM work. machine boots the
// scaffold VM, and builder defines the image.
func resolveInputs(machine, builder resourcedir.MachineProfile) (inputs, error) {
	cfg, err := machine.ConfigJson()
	if err != nil {
		return inputs{}, err
	}
	if _, ok := cfg.Value().(configjson.LimaMachine); !ok {
		return inputs{}, fmt.Errorf("machine profile %s in layer %s: the scaffold VM needs a stock image, so type must be lima, not %T",
			machine.Ref(), machine.Layer(), cfg.Value())
	}
	for _, open := range []func() (resourcedir.RawFile, error){
		machine.LimaYamlRaw,
		builder.ContainerfileRaw,
		// Only the builder VM reads it, but fixing it later would make the new
		// base disk stale.
		builder.LimaYamlRaw,
	} {
		f, err := open()
		if err != nil {
			return inputs{}, err
		}
		if err := f.Close(); err != nil {
			return inputs{}, err
		}
	}

	in := inputs{machine: machine.Fs()}
	if in.profile, err = machine.LimaProfile(); err != nil {
		return inputs{}, err
	}
	if in.rootfs, err = rootfsTrees(machine); err != nil {
		return inputs{}, err
	}
	if in.containerfile, err = builder.Containerfile(); err != nil {
		return inputs{}, err
	}
	if in.context, err = buildContext(builder); err != nil {
		return inputs{}, err
	}
	return in, nil
}

// rootfsTrees returns what a lima machine lays over its root: its units in
// the listed order, then its own rootfs dir.
func rootfsTrees(m resourcedir.MachineProfile) ([]tree, error) {
	units, err := m.Units()
	if err != nil {
		return nil, err
	}
	var trees []tree
	for _, u := range units {
		trees = append(trees, tree{fsys: u.Fs()})
	}
	rootfs, ok, err := m.Rootfs()
	if err != nil {
		return nil, err
	}
	if ok {
		trees = append(trees, tree{fsys: rootfs})
	}
	return trees, nil
}

// buildContext returns the build context of a bootc machine's image: the
// machine's tree at the root and its units below
// resourcedir.MachineProfileContextUnitDir.
func buildContext(m resourcedir.MachineProfile) ([]tree, error) {
	units, err := m.Units()
	if err != nil {
		return nil, err
	}
	if _, err := fs.Lstat(m.Fs(), resourcedir.MachineProfileContextUnitDir); err == nil {
		return nil, fmt.Errorf("machine profile %s in layer %s: its own tree must not hold %s, where the build context has the units",
			m.Ref(), m.Layer(), resourcedir.MachineProfileContextUnitDir)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	trees := []tree{{fsys: m.Fs()}}
	for _, u := range units {
		trees = append(trees, tree{dir: path.Join(resourcedir.MachineProfileContextUnitDir, u.Ref().String()), fsys: u.Fs()})
	}
	return trees, nil
}

// hash covers everything a base disk is made from: in, the embedded scripts
// and sequenceVersion. in holds resolved trees, so an edit to a definition
// they inherit from changes the hash.
func (in inputs) hash() (string, error) {
	h := sha256.New()
	put := func(parts ...string) {
		for _, p := range parts {
			// A length prefix keeps distinct inputs from concatenating alike.
			_, _ = fmt.Fprintf(h, "%d:%s", len(p), p)
		}
	}
	put("sequence", sequenceVersion)
	put("script/copy-rootfs.sh", copyRootfsScript)
	put("script/install.sh", installScript)
	put("script/cleanup-oldroot.sh", cleanupScript)
	put("script/reset.sh", resetScript)
	put("profile", in.profile)
	put("containerfile", in.containerfile)
	for _, t := range []struct {
		name  string
		trees []tree
	}{
		{"machine", []tree{{fsys: in.machine}}},
		{"rootfs", in.rootfs},
		{"context", in.context},
	} {
		// The tar is what the guest gets, so the hash misses nothing of it.
		th := sha256.New()
		if err := writeTar(th, t.trees); err != nil {
			return "", fmt.Errorf("hashing the %s files: %w", t.name, err)
		}
		put(t.name, string(th.Sum(nil)))
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// writeTar writes trees to w as one tar. Every entry belongs to root and
// keeps its mode. The same trees always give the same bytes: fs.WalkDir visits
// entries in lexical order, and the modification times are dropped.
func writeTar(w io.Writer, trees []tree) error {
	tw := tar.NewWriter(w)
	for _, t := range trees {
		err := fs.WalkDir(t.fsys, ".", func(p string, _ fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := path.Join(t.dir, p)
			if name == "." {
				// The extraction dir itself keeps its mode.
				return nil
			}
			return writeEntry(tw, name, t.fsys, p)
		})
		if err != nil {
			return err
		}
	}
	return tw.Close()
}

func writeEntry(tw *tar.Writer, name string, fsys fs.FS, p string) error {
	// Lstat instead of the walk's DirEntry: only Lstat corrects the modes of
	// the built-in layer.
	info, err := fs.Lstat(fsys, p)
	if err != nil {
		return err
	}
	var link string
	switch {
	case info.IsDir():
		name += "/"
	case info.Mode()&fs.ModeSymlink != 0:
		if link, err = fs.ReadLink(fsys, p); err != nil {
			return err
		}
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s: unsupported file type %v", name, info.Mode().Type())
	}
	h, err := tar.FileInfoHeader(info, link)
	if err != nil {
		return err
	}
	h.Name = name
	h.Uid, h.Gid, h.Uname, h.Gname = 0, 0, "", ""
	h.ModTime, h.AccessTime, h.ChangeTime = time.Time{}, time.Time{}, time.Time{}
	if err := tw.WriteHeader(h); err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	f, err := fsys.Open(p)
	if err != nil {
		return err
	}
	_, err = io.Copy(tw, f)
	return errors.Join(err, f.Close())
}
