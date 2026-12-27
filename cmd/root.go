package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "qcsh [username@host]",
	Short: "Connect to a remote shell over QUIC",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return cmd.Help()
		}

		user, host, ok := strings.Cut(args[0], "@")
		if !ok || user == "" || host == "" || strings.Contains(host, "@") {
			return fmt.Errorf("expected a target in the form username@host")
		}

		cmd.Println("Client mode, target:", args[0])
		return nil
	},
}

var serverCmd = &cobra.Command{
	Use:   "server",
	Short: "Run qcsh in server mode",
	Args:  cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		cmd.Println("Running as server mode...")
	},
}

func Execute() {
	rootCmd.AddCommand(serverCmd, PrintVersion)
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
