package config

import (
	"fmt"
	"strings"
	"time"
)

func (c Config) validate() error {
	s := c.Session
	switch {
	case c.Server.Port < 1 || c.Server.Port > 65535:
		return fmt.Errorf("server.port must be between 1 and 65535")
	case strings.TrimSpace(c.Server.WorkDir) == "":
		return fmt.Errorf("server.work_dir is required")
	case c.Log.Dir != "" && strings.TrimSpace(c.Log.Dir) == "":
		return fmt.Errorf("log.dir cannot contain only whitespace")
	case c.Log.Level != "info" && c.Log.Level != "warn" && c.Log.Level != "error":
		return fmt.Errorf("log.level must be info, warn or error")
	case c.Auth.MaxAttempts < 1:
		return fmt.Errorf("auth.max_attempts must be positive")
	case s.MaxConnections < 1 || s.MaxConnections > 1024:
		return fmt.Errorf("session.max_connections must be between 1 and 1024")
	case s.MaxSessions < 1 || s.MaxSessions > 100:
		return fmt.Errorf("session.max_sessions_per_user must be between 1 and 100")
	case s.Idle <= 0 || time.Duration(s.Idle) > time.Hour:
		return fmt.Errorf("session.idle_timeout must be positive and at most 60m")
	case s.Grace <= 0 || time.Duration(s.Grace) > 120*time.Second:
		return fmt.Errorf("session.resume_timeout must be positive and at most 120s")
	case s.Buffer < 1 || s.Buffer > 1<<20:
		return fmt.Errorf("session.resume_buffer must be positive and at most 1MiB")
	}
	return nil
}
