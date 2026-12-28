package cmd

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/orgmio/qcsh/internal/session"
	"github.com/spf13/cobra"
)

var identityPath string
var passwordOnly, compress, predict bool
var clientPort uint16
var serverConfigPath string

var rootCmd = &cobra.Command{
	Use:           "qcsh [username@host] [command ...]",
	Short:         "Connect to a remote shell over QUIC",
	Args:          cobra.ArbitraryArgs,
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return cmd.Help()
		}

		user, host, ok := strings.Cut(args[0], "@")
		if !ok || user == "" || host == "" || strings.Contains(host, "@") {
			return fmt.Errorf("expected a target in the form username@host")
		}

		return runClient(cmd.Context(), user, serverAddress(host), clientPort, args[1:])
	},
}

var serverCmd = &cobra.Command{
	Use:   "server",
	Short: "Run QUICShell in server mode",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if runtime.GOOS == "windows" {
			return errors.New("Server is unavaliable on your paltform")
		}
		cfg, err := loadServerConfig(serverConfigPath)
		if err != nil {
			return err
		}
		return runServer(cmd.Context(), cfg)
	},
}

func Execute() {
	rootCmd.Flags().StringVarP(&identityPath, "identity", "i", "", "QCSH private key path (default ~/.qcsh/id_ed25519.key)")

	rootCmd.Flags().BoolVar(&predict, "predict", true, "predict terminal echo on slow connections")
	rootCmd.Flags().BoolVarP(&compress, "compress", "C", false, "enable Brotli compression when supported")
	rootCmd.Flags().BoolVar(&passwordOnly, "password", false, "use system password instead of a key")
	rootCmd.MarkFlagsMutuallyExclusive("identity", "password")
	rootCmd.Flags().SetInterspersed(false)
	rootCmd.Flags().Uint16VarP(&clientPort, "port", "p", 2159, "server UDP port")
	serverCmd.Flags().StringVarP(&serverConfigPath, "config", "c", configPath, "server configuration file")
	rootCmd.AddCommand(serverCmd, PrintVersion, keygenCmd)
	if err := rootCmd.Execute(); err != nil {
		var exit session.ExitStatus
		if errors.As(err, &exit) && int(exit) > 0 {
			os.Exit(int(exit))
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
