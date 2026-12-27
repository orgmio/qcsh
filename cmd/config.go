package cmd

import (
	"fmt"
	"os"

	"github.com/pelletier/go-toml/v2"
)

const configPath = "/etc/qcsh/config.toml"

type ServerConfig struct {
	Listen    string `toml:"listen"`
	Port      int    `toml:"port"`
	Directory string `toml:"directory"`
}

func loadServerConfig(path string, allowMissing bool) (ServerConfig, error) {
	var cfg struct {
		Server ServerConfig `toml:"server"`
	}
	cfg.Server = ServerConfig{
		Listen:    "0.0.0.0",
		Port:      2159,
		Directory: "/etc/qcsh",
	}

	data, err := os.ReadFile(path)
	if allowMissing && os.IsNotExist(err) {
		return cfg.Server, nil
	}
	if err != nil {
		return ServerConfig{}, err
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return ServerConfig{}, fmt.Errorf("%s: %w", path, err)
	}
	if cfg.Server.Port < 1 || cfg.Server.Port > 65535 {
		return ServerConfig{}, fmt.Errorf("%s: server.port must be between 1 and 65535", path)
	}
	return cfg.Server, nil
}
