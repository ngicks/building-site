package service

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"slices"

	buildingsite "github.com/ngicks/building-site/builder"
	"github.com/ngicks/building-site/builder/internal/artifact"
	"github.com/ngicks/building-site/builder/internal/cfg"
	"github.com/ngicks/building-site/builder/internal/commwrap/limactl"
	"github.com/ngicks/building-site/builder/internal/commwrap/qemuimg"
	"github.com/ngicks/building-site/builder/internal/resourcedir"
	"github.com/ngicks/building-site/builder/internal/scaffold"
)

type BootstrapOption struct {
	// ResourceDirs are extra resource layers, lowest precedence first, on top
	// of the built-in resource tree.
	ResourceDirs []string
	// Archs are the target archs. Empty means the host arch.
	Archs []string
	// Recreate rebuilds base disks that are current.
	Recreate bool
	// Log receives progress messages. Nil discards them.
	Log io.Writer
}

// Bootstrap makes the builder VM's base disk of each arch current under
// <cache dir>/vm/builder-vm/<arch>/.
//
// The archs run one after another, since each scaffold VM takes up to half of
// the host's RAM.
func Bootstrap(ctx context.Context, opt BootstrapOption) ([]scaffold.Result, error) {
	archs, err := bootstrapArchs(opt.Archs)
	if err != nil {
		return nil, err
	}
	rd, err := resourcedir.Open(buildingsite.Resource(), opt.ResourceDirs)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rd.Close() }()

	machines, err := rd.Machine()
	if err != nil {
		return nil, err
	}
	defer func() { _ = machines.Close() }()
	machine, err := machines.Open(scaffold.MachineName)
	if err != nil {
		return nil, err
	}
	builders, err := rd.Builder()
	if err != nil {
		return nil, err
	}
	defer func() { _ = builders.Close() }()
	builder, err := builders.Open()
	if err != nil {
		return nil, err
	}

	cache, err := cfg.CacheDir()
	if err != nil {
		return nil, err
	}
	vm, err := limactl.Find()
	if err != nil {
		return nil, err
	}
	img, err := qemuimg.Find()
	if err != nil {
		return nil, err
	}
	s := scaffold.New(vm, img, runtime.NumCPU(), limactl.HostSizedMemory, opt.Log)

	results := make([]scaffold.Result, 0, len(archs))
	for _, arch := range archs {
		res, err := s.Ensure(ctx, scaffold.EnsureOption{
			Arch:     arch,
			Machine:  scaffold.Source{Fs: machine.Fs, Layer: machine.Layer},
			Builder:  scaffold.Source{Fs: builder.Fs, Layer: builder.Layer},
			Dir:      filepath.Join(cache, "vm", "builder-vm", arch.String()),
			Recreate: opt.Recreate,
		})
		if err != nil {
			return results, fmt.Errorf("bootstrap %s: %w", arch, err)
		}
		results = append(results, res)
	}
	return results, nil
}

func bootstrapArchs(names []string) ([]artifact.Arch, error) {
	if len(names) == 0 {
		names = []string{runtime.GOARCH}
	}
	var archs []artifact.Arch
	for _, n := range names {
		a, err := artifact.ParseArch(n)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(archs, a) {
			archs = append(archs, a)
		}
	}
	return archs, nil
}
