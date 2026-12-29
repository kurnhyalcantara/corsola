package main

import (
	"log"

	"github.com/spf13/cobra"

	"github.com/kurnhyalcantara/corsola/config"
)

func execute() {
	if err := newRootCmd().Execute(); err != nil {
		log.Fatalf("failed to execute root command: %v", err)
	}
}

func newRootCmd() *cobra.Command {
	var configPath string
	root := &cobra.Command{
		Use:           "corsola",
		Short:         "Corporate management service for the cash management platform",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().StringVar(&configPath, "config", config.DefaultPath, "path to the YAML config file")
	root.AddCommand(newServeCmd(&configPath), newVersionCmd())
	return root
}
