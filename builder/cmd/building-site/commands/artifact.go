package commands

import (
	"github.com/spf13/cobra"

	"github.com/ngicks/building-site/builder/internal/service"
)

func artifactCmd(parent *cobra.Command, flagResourceDirs *[]string) {
	cmd := &cobra.Command{
		Use:   "artifact",
		Short: "Build artifacts declared under resource/artifact/<name>/<variant>",
	}

	artifactBuildCmd(cmd, flagResourceDirs)
	artifactListCmd(cmd, flagResourceDirs)

	parent.AddCommand(cmd)
}

// completeArtifactNames completes the first positional argument with the
// artifacts' <name>/<variant>.
func completeArtifactNames(
	flagResourceDirs *[]string,
) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		refs, err := service.ListArtifacts(*flagResourceDirs)
		if err != nil {
			return nil, cobra.ShellCompDirectiveError
		}
		names := make([]string, len(refs))
		for i, r := range refs {
			names[i] = r.String()
		}
		return names, cobra.ShellCompDirectiveNoFileComp
	}
}
