package commands

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/ngicks/building-site/builder/internal/cli"
	"github.com/ngicks/building-site/builder/internal/service"
)

func artifactBuildCmd(parent *cobra.Command, flagResourceDirs *[]string) {
	var (
		flagArch     []string
		flagVersion  string
		flagRecreate bool
		flagYes      bool
	)

	cmd := &cobra.Command{
		Use:   "build <name>/<variant>",
		Short: "Build an artifact as its config.json declares",
		Long: `Build an artifact as its config.json declares.

<name>/<variant> addresses the artifact dir resource/artifact/<name>/<variant>.
A file named "from" in that dir makes it inherit the files of another variant.
Only artifacts of type oci-artifact can be built. The packed outputs are
written to
${XDG_CACHE_HOME:-$HOME/.cache}/ngicks/building-site/<name>/<variant>/out/
and their paths are printed.`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeArtifactNames(flagResourceDirs),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runArtifactBuild(
				cmd, args, *flagResourceDirs, flagArch, flagVersion, flagRecreate, flagYes,
			)
		},
	}

	cmd.Flags().StringSliceVar(&flagArch, "arch", nil, "target architectures (default: the artifact's archs)")
	cmd.Flags().StringVar(&flagVersion, "version", "", "version to build (default: the artifact's version)")
	cmd.Flags().BoolVar(&flagRecreate, "recreate", false, "recreate the build VMs before building")
	cmd.Flags().BoolVar(&flagYes, "yes", false, "do not prompt before creating or recreating a VM")
	_ = cmd.RegisterFlagCompletionFunc(
		"arch",
		cobra.FixedCompletions([]string{"amd64", "arm64"}, cobra.ShellCompDirectiveNoFileComp),
	)

	parent.AddCommand(cmd)
}

func runArtifactBuild(
	cmd *cobra.Command, args []string, resourceDirs []string,
	arch []string, version string, recreate, yes bool,
) error {
	var confirm func(string) (bool, error)
	if !yes {
		confirm = cli.NewPrompter(os.Stdin, cmd.ErrOrStderr()).Confirm
	}
	outputs, err := service.BuildArtifact(cmd.Context(), service.BuildArtifactOption{
		ResourceDirs: resourceDirs,
		Name:         args[0],
		Archs:        arch,
		Version:      version,
		Recreate:     recreate,
		Confirm:      confirm,
		Log:          cmd.ErrOrStderr(),
	})
	for _, o := range outputs {
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), o)
	}
	return err
}
