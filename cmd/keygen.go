package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/orgmio/qcsh/internal/auth"
	"github.com/spf13/cobra"
)

var keygenCmd = &cobra.Command{
	Use: "keygen", Short: "Generate a QCSH Ed25519 key pair", Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		path := filepath.Join(home, ".qcsh", auth.IdentityName)
		if err := auth.GenerateIdentity(path); err != nil {
			return err
		}
		fmt.Printf("Private key: %s\nPublic key: %s.pub\n", path, path)
		return nil
	},
}
