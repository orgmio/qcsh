//go:build !linux && !darwin

package cmd

import (
	"context"
	"errors"
)

func runServer(context.Context, ServerConfig) error {
	return errors.New("terminal server requires Linux or macOS")
}
