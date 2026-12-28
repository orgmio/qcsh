package config

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"

	"github.com/pelletier/go-toml/v2"
)

//go:embed default.toml.example
var defaults []byte

type Config struct {
	Log       Log
	Server    Server
	Auth      Auth
	Session   Session
	Transport struct{ Compression bool }
}

type Log struct {
	Enabled bool
	Level   string
	Dir     string
}

type Server struct {
	Listen  string
	Port    int
	WorkDir string `toml:"work_dir"`
	// 旧配置中的指纹选项已停用，仅兼容读取。
	Fingerprint any     `toml:"fingerprint"`
	Directory   *string `toml:"directory"`
}

type Auth struct {
	Password    bool
	PublicKey   bool `toml:"public_key"`
	PermitRoot  bool `toml:"permit_root_login"`
	MaxAttempts int  `toml:"max_attempts"`
}

type Session struct {
	MaxConnections int      `toml:"max_connections"`
	MaxSessions    int      `toml:"max_sessions_per_user"`
	Idle           Duration `toml:"idle_timeout"`
	Grace          Duration `toml:"resume_timeout"`
	Buffer         Size     `toml:"resume_buffer"`
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if err = writeDefaults(path); err != nil {
			return Config{}, fmt.Errorf("create default config: %w", err)
		}
		data = nil
	} else if err != nil {
		return Config{}, err
	}
	cfg, err := parse(data)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

// 只创建新文件，避免覆盖其他进程刚写入的配置。
func writeDefaults(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(defaults)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

func parse(data []byte) (Config, error) {
	var c Config
	if err := toml.Unmarshal(defaults, &c); err != nil {
		return c, err
	}
	// 兼容旧版 directory，同时指定两个名字时拒绝启动。
	if err := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&c); err != nil {
		return c, err
	}
	if c.Server.Directory != nil {
		var keys struct {
			Server struct {
				WorkDir *string `toml:"work_dir"`
			}
		}
		if err := toml.Unmarshal(data, &keys); err != nil {
			return c, err
		}
		if keys.Server.WorkDir != nil {
			return c, fmt.Errorf("set only server.work_dir")
		}
		c.Server.WorkDir = *c.Server.Directory
	}
	return c, c.validate()
}
