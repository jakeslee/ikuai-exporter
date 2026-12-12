/*
Copyright © 2026 Jakes Lee
*/
package cmd

import (
	"github.com/spf13/cobra"
	"os"
)

var rootCmd = newRootCommand()

func newRootCommand() *cobra.Command {
	root := &cobra.Command{Use: "ikuai-exporter", Short: "A Prometheus exporter for iKuai OS", SilenceUsage: true, SilenceErrors: true}
	// Retain the original root-only flag for CLI compatibility.
	root.Flags().BoolP("toggle", "t", false, "Help message for toggle")
	root.AddCommand(newServerCommand())
	return root
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		// Configuration errors deliberately contain field names, never credential values.
		rootCmd.PrintErrln(err)
		os.Exit(1)
	}
}
