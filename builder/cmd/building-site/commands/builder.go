package commands

import (
	"github.com/spf13/cobra"
)

func builderCmd(parent *cobra.Command, flagResourceDirs *[]string) {
	cmd := &cobra.Command{
		Use:   "builder",
		Short: "Manage the long-lived builder VMs",
	}

	builderUpCmd(cmd, flagResourceDirs)
	builderDownCmd(cmd)

	parent.AddCommand(cmd)
}
