package service

import (
	"context"
	"fmt"
	"io"
	"runtime"

	"github.com/ngicks/building-site/builder/internal/buildervm"
	"github.com/ngicks/building-site/builder/internal/cfg"
	"github.com/ngicks/building-site/builder/internal/commwrap/limactl"
)

type BuilderUpOption struct {
	// ResourceDirs are extra resource layers, lowest precedence first, on top
	// of the built-in resource tree.
	ResourceDirs []string
	// Archs are the target archs. Empty means the host arch.
	Archs []string
	// Log receives progress messages. Nil discards them.
	Log io.Writer
}

// BuilderUp brings the builder VM of each arch up. It first makes the arch's
// base disk current, which runs the bootstrap when the base disk is missing
// or stale.
//
// The archs run one after another, since a bootstrap takes up to half of the
// host's RAM.
func BuilderUp(ctx context.Context, opt BuilderUpOption) ([]buildervm.Result, error) {
	archs, err := targetArchs(opt.Archs)
	if err != nil {
		return nil, err
	}
	res, err := openResources(opt.ResourceDirs)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Close() }()
	machine, err := res.machines.Open(buildervm.MachineRef())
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
	bases, err := newBaseDisks(res, vm, cache, opt.Log)
	if err != nil {
		return nil, err
	}
	m := buildervm.New(vm, runtime.NumCPU(), limactl.HostSizedMemory, opt.Log)

	results := make([]buildervm.Result, 0, len(archs))
	for _, arch := range archs {
		base, err := bases.ensure(ctx, arch, false)
		if err != nil {
			return results, fmt.Errorf("builder up %s: %w", arch, err)
		}
		r, err := m.Up(ctx, buildervm.UpOption{
			Arch:     arch,
			Machine:  machine,
			Base:     base.Path,
			BaseHash: base.InputHash,
			Dir:      builderVmDir(cache, arch),
		})
		if err != nil {
			return results, fmt.Errorf("builder up %s: %w", arch, err)
		}
		results = append(results, r)
	}
	return results, nil
}

type BuilderDownOption struct {
	// Archs are the target archs. Empty means the host arch.
	Archs []string
	// Log receives progress messages. Nil discards them.
	Log io.Writer
}

// BuilderDown stops the builder VM of each arch gracefully. It keeps the
// instances and their data disks.
func BuilderDown(ctx context.Context, opt BuilderDownOption) ([]buildervm.Result, error) {
	archs, err := targetArchs(opt.Archs)
	if err != nil {
		return nil, err
	}
	vm, err := limactl.Find()
	if err != nil {
		return nil, err
	}
	// Down neither creates nor sizes a VM.
	m := buildervm.New(vm, 0, nil, opt.Log)

	results := make([]buildervm.Result, 0, len(archs))
	for _, arch := range archs {
		r, err := m.Down(ctx, arch)
		if err != nil {
			return results, fmt.Errorf("builder down %s: %w", arch, err)
		}
		results = append(results, r)
	}
	return results, nil
}
