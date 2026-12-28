package cmd

import (
	"io"
	"log/slog"
	"os"

	"github.com/orgmio/qcsh/internal/config"
)

func openLog(cfg config.Log, console io.Writer) (*slog.Logger, func(), error) {
	if !cfg.Enabled {
		return slog.New(slog.DiscardHandler), func() {}, nil
	}
	level := map[string]slog.Level{"info": slog.LevelInfo, "warn": slog.LevelWarn, "error": slog.LevelError}[cfg.Level]
	opts := &slog.HandlerOptions{Level: level}
	if cfg.Dir == "" {
		return slog.New(slog.NewTextHandler(console, opts)), func() {}, nil
	}
	file, err := os.OpenFile(cfg.Dir, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, nil, err
	}
	return slog.New(slog.NewTextHandler(file, opts)), func() { file.Close() }, nil
}
