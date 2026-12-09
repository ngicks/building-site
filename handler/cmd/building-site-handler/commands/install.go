package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ngicks/building-site/handler/internal/install"
)

func installCmd(parent *cobra.Command, flagResourceDirs *[]string) {
	var flagKind string

	cmd := &cobra.Command{
		Use:   "install --kind <kind> <file>",
		Short: "Install an artifact by the steps of its kind definition",
		Long: `Install an artifact by the steps of its kind definition.

The file name must match the kind's source.name, whose named groups supply
the version and arch. The command prints the installed tree's path.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInstall(cmd, args, *flagResourceDirs, flagKind)
		},
	}

	cmd.Flags().StringVar(&flagKind, "kind", "", "artifact kind")
	_ = cmd.MarkFlagRequired("kind")
	_ = cmd.RegisterFlagCompletionFunc(
		"kind",
		func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			names, err := install.Kinds(*flagResourceDirs)
			if err != nil {
				return nil, cobra.ShellCompDirectiveError
			}
			return names, cobra.ShellCompDirectiveNoFileComp
		},
	)

	parent.AddCommand(cmd)
}

func runInstall(cmd *cobra.Command, args []string, resourceDirs []string, kind string) error {
	res, err := install.Install(cmd.Context(), install.Option{
		ResourceDirs: resourceDirs,
		Kind:         kind,
		File:         args[0],
	})
	if err != nil {
		return err
	}
	if res.Dest != "" {
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), res.Dest)
	}
	return nil
}
