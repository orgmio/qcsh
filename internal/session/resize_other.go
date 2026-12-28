//go:build !linux && !darwin

package session

import (
	"context"
	"os"
)

func watchSize(ctx context.Context, f *frames, tty *os.File, echo *predictor) {}
