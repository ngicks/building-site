package commands

import (
	"github.com/spf13/cobra"

	"github.com/ngicks/building-site/builder/internal/service"
)

func artifactCmd(parent *cobra.Command, flagResourceDirs *[]string) {
	cmd := &cobra.Command{
		Use:   "artifact",
		Short: "Build artifacts declared under resource/artifact",
	}

	artifactBuildCmd(cmd, flagResourceDirs)
	artifactListCmd(cmd, flagResourceDirs)

	parent.AddCommand(cmd)
}

// completeArtifactNames completes the first positional argument with the
// resolved artifact names.
func completeArtifactNames(
	flagResourceDirs *[]string,
) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		names, err := service.ListArtifacts(*flagResourceDirs)
		if err != nil {
			return nil, cobra.ShellCompDirectiveError
		}
		return names, cobra.ShellCompDirectiveNoFileComp
	}
}
