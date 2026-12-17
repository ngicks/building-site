package commands

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/ngicks/building-site/builder/internal/cli"
	"github.com/ngicks/building-site/builder/internal/service"
)

func builderDownCmd(parent *cobra.Command) {
	var flagArch []string

	cmd := &cobra.Command{
		Use:   "down",
		Short: "Stop the builder VMs gracefully",
		Long: `Stop the builder VMs gracefully.

The instances and their data disks are kept, and "builder up" starts them
again. Each instance name is printed with its state: stopped, or absent when
it does not exist.`,
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBuilderDown(cmd, args, flagArch)
		},
	}

	cmd.Flags().StringSliceVar(&flagArch, "arch", nil, "target architectures (default: the host's)")
	_ = cmd.RegisterFlagCompletionFunc(
		"arch",
		cobra.FixedCompletions([]string{"amd64", "arm64"}, cobra.ShellCompDirectiveNoFileComp),
	)

	parent.AddCommand(cmd)
}

func runBuilderDown(cmd *cobra.Command, _ []string, arch []string) error {
	results, err := service.BuilderDown(cmd.Context(), service.BuilderDownOption{
		Archs: arch,
		Log:   cmd.ErrOrStderr(),
	})
	return errors.Join(err, cli.PrintBuilderVms(cmd.OutOrStdout(), results))
}
