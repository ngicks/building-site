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
	archs, err := targetArchs(opt.Archs)
	if err != nil {
		return nil, err
	}
	res, err := openResources(opt.ResourceDirs)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Close() }()
	cache, err := cfg.CacheDir()
	if err != nil {
		return nil, err
	}
	vm, err := limactl.Find()
	if err != nil {
		return nil, err
	}
	bases, err := newBaseDisks(res, vm, cache, opt.Log)
	if err != nil {
		return nil, err
	}

	results := make([]scaffold.Result, 0, len(archs))
	for _, arch := range archs {
		r, err := bases.ensure(ctx, arch, opt.Recreate)
		if err != nil {
			return results, fmt.Errorf("bootstrap %s: %w", arch, err)
		}
		results = append(results, r)
	}
	return results, nil
}

// resources keeps the category dirs the builder VM commands read open.
type resources struct {
	rd       *resourcedir.ResourceDir
	machines resourcedir.MachineDir
	builders resourcedir.BuilderDir
}

func openResources(dirs []string) (_ *resources, err error) {
	rd, err := resourcedir.Open(buildingsite.Resource(), dirs)
	if err != nil {
		return nil, err
	}
	r := &resources{rd: rd}
	defer func() {
		if err != nil {
			_ = r.Close()
		}
	}()
	if r.machines, err = rd.Machine(); err != nil {
		return nil, err
	}
	if r.builders, err = rd.Builder(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *resources) Close() error {
	// The zero dirs of a failed open close as no-ops.
	_ = r.builders.Close()
	_ = r.machines.Close()
	return r.rd.Close()
}

// baseDisks makes the base disks current with the definitions it resolved.
type baseDisks struct {
	scaffolder *scaffold.Scaffolder
	machine    resourcedir.Machine
	builder    resourcedir.Builder
	cache      string
}

func newBaseDisks(res *resources, vm *limactl.Cli, cache string, log io.Writer) (*baseDisks, error) {
	machine, err := res.machines.Open(scaffold.MachineName)
	if err != nil {
		return nil, err
	}
	builder, err := res.builders.Open()
	if err != nil {
		return nil, err
	}
	img, err := qemuimg.Find()
	if err != nil {
		return nil, err
	}
	return &baseDisks{
		scaffolder: scaffold.New(vm, img, runtime.NumCPU(), limactl.HostSizedMemory, log),
		machine:    machine,
		builder:    builder,
		cache:      cache,
	}, nil
}

func (b *baseDisks) ensure(ctx context.Context, arch artifact.Arch, recreate bool) (scaffold.Result, error) {
	return b.scaffolder.Ensure(ctx, scaffold.EnsureOption{
		Arch:     arch,
		Machine:  b.machine,
		Builder:  b.builder,
		Dir:      builderVmDir(b.cache, arch),
		Recreate: recreate,
	})
}

// builderVmDir holds the base disk of arch and the record of the builder VM
// created from it.
func builderVmDir(cache string, arch artifact.Arch) string {
	return filepath.Join(cache, "vm", "builder-vm", arch.String())
}

func targetArchs(names []string) ([]artifact.Arch, error) {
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
