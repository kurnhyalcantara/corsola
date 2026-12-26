package main

import (
	"fmt"

	"github.com/spf13/cobra"
)

// Diisi lewat -ldflags saat build (lihat Makefile).
var (
	buildVersion = "dev"
	buildCommit  = "none"
	buildDate    = "unknown"
)

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the binary's version, commit, and build date",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "version: %s\ncommit:  %s\nbuilt:   %s\n",
				buildVersion, buildCommit, buildDate)
			return err
		},
	}
}
