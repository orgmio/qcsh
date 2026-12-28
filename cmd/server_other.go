//go:build !linux && !darwin

package cmd

import (
	"context"
	"errors"

	"github.com/orgmio/qcsh/internal/config"
)

func runServer(context.Context, config.Config) error {
	return errors.New("terminal server requires Linux or macOS")
}
