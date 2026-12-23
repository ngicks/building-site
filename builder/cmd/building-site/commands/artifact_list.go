package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ngicks/building-site/builder/internal/service"
)

func artifactListCmd(parent *cobra.Command, flagResourceDirs *[]string) {
	cmd := &cobra.Command{
		Use:               "list",
		Short:             "List the artifacts as <name>/<variant>",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runArtifactList(cmd, args, *flagResourceDirs)
		},
	}

	parent.AddCommand(cmd)
}

func runArtifactList(cmd *cobra.Command, _ []string, resourceDirs []string) error {
	refs, err := service.ListArtifacts(resourceDirs)
	if err != nil {
		return err
	}
	for _, r := range refs {
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), r)
	}
	return nil
}
