package commands

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/ngicks/building-site/builder/internal/cli"
	"github.com/ngicks/building-site/builder/internal/service"
)

func bootstrapCmd(parent *cobra.Command, flagResourceDirs *[]string) {
	var (
		flagArch     []string
		flagRecreate bool
	)

	cmd := &cobra.Command{
		Use:   "bootstrap",
		Short: "Create the builder VM's base disk",
		Long: `Create the builder VM's base disk.

A temporary Lima VM boots the lima machine "scaffold/default", builds the image
of the bootc machine "builder/default" inside itself, installs it over its own
root and is turned into the base disk. One VM runs per target arch, each with a
native guest of that arch.

The units and the rootfs dir of "scaffold/default" are copied into the VM once,
right after it is created. Those of "builder/default" are in the build context
of its Containerfile.

The base disk of each arch is written to
${XDG_CACHE_HOME:-$HOME/.cache}/ngicks/building-site/vm/builder-vm/<arch>/base.qcow2
and its path is printed. A base disk made from the current machine and unit
definitions is left alone unless --recreate is given.`,
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBootstrap(cmd, args, *flagResourceDirs, flagArch, flagRecreate)
		},
	}

	cmd.Flags().StringSliceVar(&flagArch, "arch", nil, "target architectures (default: the host's)")
	cmd.Flags().BoolVar(&flagRecreate, "recreate", false, "recreate the base disks even when current")
	_ = cmd.RegisterFlagCompletionFunc(
		"arch",
		cobra.FixedCompletions([]string{"amd64", "arm64"}, cobra.ShellCompDirectiveNoFileComp),
	)

	parent.AddCommand(cmd)
}

func runBootstrap(cmd *cobra.Command, _ []string, resourceDirs, arch []string, recreate bool) error {
	results, err := service.Bootstrap(cmd.Context(), service.BootstrapOption{
		ResourceDirs: resourceDirs,
		Archs:        arch,
		Recreate:     recreate,
		Log:          cmd.ErrOrStderr(),
	})
	return errors.Join(err, cli.PrintBaseDisks(cmd.OutOrStdout(), results))
}
