package cmd

import (
	"fmt"
	"os"

	"github.com/orgmio/qcsh/internal/config"
)

const configPath = "/etc/qcsh/config.toml"

func loadServerConfig(path string) (config.Config, error) {
	cfg, err := config.Load(path)
	if err != nil {
		return cfg, err
	}
	info, err := os.Stat(cfg.Server.WorkDir)
	if err != nil {
		return cfg, fmt.Errorf("server.work_dir: %w", err)
	}
	if !info.IsDir() {
		return cfg, fmt.Errorf("server.work_dir is not a directory: %s", cfg.Server.WorkDir)
	}
	return cfg, nil
}
