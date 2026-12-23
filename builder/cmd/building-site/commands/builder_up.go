package commands

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/ngicks/building-site/builder/internal/cli"
	"github.com/ngicks/building-site/builder/internal/service"
)

func builderUpCmd(parent *cobra.Command, flagResourceDirs *[]string) {
	var flagArch []string

	cmd := &cobra.Command{
		Use:   "up",
		Short: "Create or start the builder VMs",
		Long: `Create or start the builder VMs.

One Lima instance runs per target arch, each with a native guest of that arch,
booted from the image of the bootc machine "builder/default". The base disk of
each arch is made current first, as the bootstrap command does.

An instance is kept across calls. An instance created from an older base disk
is deleted and created again. A Lima disk per arch holds podman's storage at
/var/lib/containers and survives the recreation.

Each instance name is printed with what happened to it: created, started, or
running when it already ran.`,
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBuilderUp(cmd, args, *flagResourceDirs, flagArch)
		},
	}

	cmd.Flags().StringSliceVar(&flagArch, "arch", nil, "target architectures (default: the host's)")
	_ = cmd.RegisterFlagCompletionFunc(
		"arch",
		cobra.FixedCompletions([]string{"amd64", "arm64"}, cobra.ShellCompDirectiveNoFileComp),
	)

	parent.AddCommand(cmd)
}

func runBuilderUp(cmd *cobra.Command, _ []string, resourceDirs, arch []string) error {
	results, err := service.BuilderUp(cmd.Context(), service.BuilderUpOption{
		ResourceDirs: resourceDirs,
		Archs:        arch,
		Log:          cmd.ErrOrStderr(),
	})
	return errors.Join(err, cli.PrintBuilderVms(cmd.OutOrStdout(), results))
}
