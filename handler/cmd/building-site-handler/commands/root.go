package commands

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/ngicks/go-common/contextkey"
	"github.com/spf13/cobra"

	"github.com/ngicks/building-site/handler/internal/zzscaffolding/loggerfactory"
)

func Execute(ctx context.Context) error {
	return rootCmd().ExecuteContext(ctx)
}

func rootCmd() *cobra.Command {
	var (
		logConfig        *loggerfactory.Config
		flagVersion      bool
		flagResourceDirs []string
	)

	cmd := &cobra.Command{
		Use:           "building-site-handler",
		Short:         "Install artifacts built by building-site",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			if err := loggerfactory.ReadEnv(logConfig, "building-site-handler", os.Environ()); err != nil {
				fmt.Fprintln(os.Stderr, "warning:", err)
			}
			logger := loggerfactory.BuildLogger(logConfig)
			slog.SetDefault(logger)
			cmd.SetContext(contextkey.WithSlogLogger(cmd.Context(), logger))
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if flagVersion {
				return runVersion(cmd, args)
			}
			return runRoot(cmd, args)
		},
	}

	logConfig = loggerfactory.RegisterFlags(cmd)
	cmd.Flags().BoolVar(&flagVersion, "version", false, "alias for the version subcommand")
	// StringArray instead of StringSlice: StringSlice splits values on commas,
	// which are legal in paths.
	cmd.PersistentFlags().StringArrayVar(
		&flagResourceDirs,
		"resource-dir",
		nil,
		"extra resource directory layered over the built-in kind definitions; repeatable, later wins",
	)

	versionCmd(cmd)
	installCmd(cmd, &flagResourceDirs)
	kindsCmd(cmd, &flagResourceDirs)

	// TODO: declare additional root flags inside the `var (...)` block above
	// and bind them with `cmd.PersistentFlags().<Type>Var(&flag, ...)`. Extend
	// the RunE closure to forward captured values into runRoot.

	// TODO: wire additional subcommands here, passing &flagResourceDirs to the
	// ones that read resources, e.g.:
	//   uninstallCmd(cmd, &flagResourceDirs)

	// TODO: you may add initialization logic for root internal service construct here.

	return cmd
}

func runRoot(cmd *cobra.Command, args []string) error {
	return cmd.Help()
}
