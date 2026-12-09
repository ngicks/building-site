package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ngicks/building-site/handler/internal/install"
)

func kindsCmd(parent *cobra.Command, flagResourceDirs *[]string) {
	cmd := &cobra.Command{
		Use:               "kinds",
		Short:             "List the resolved artifact kinds",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runKinds(cmd, args, *flagResourceDirs)
		},
	}

	parent.AddCommand(cmd)
}

func runKinds(cmd *cobra.Command, _ []string, resourceDirs []string) error {
	names, err := install.Kinds(resourceDirs)
	if err != nil {
		return err
	}
	for _, n := range names {
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), n)
	}
	return nil
}
