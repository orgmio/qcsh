package config

import (
	"testing"
	"time"
)

func TestConfig(t *testing.T) {
	c, err := parse(nil)
	if err != nil || c.Server.Port != 2159 || c.Session.MaxConnections != 256 || c.Session.MaxSessions != 10 || time.Duration(c.Session.Idle) != 3*time.Minute || time.Duration(c.Session.Grace) != 90*time.Second || c.Session.Buffer != 256<<10 || !c.Auth.Password || !c.Auth.PublicKey || !c.Auth.PermitRoot || !c.Log.Enabled || !c.Transport.Compression {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	c, err = parse([]byte(`[session]
max_connections=1024
max_sessions_per_user=100
idle_timeout="60m"
resume_timeout="120s"
resume_buffer="1MiB"
[auth]
password=false
[transport]
compression=false`))
	if err != nil || c.Session.Buffer != 1<<20 || c.Auth.Password || !c.Auth.PublicKey || c.Transport.Compression {
		t.Fatalf("overrides: %+v %v", c, err)
	}
	for _, bad := range []string{"server.port=65536", "server.port=", "session.max_connections=1025", "session.max_sessions_per_user=101", "session.idle_timeout='61m'", "session.resume_timeout='121s'", "session.resume_buffer='1025KiB'", "auth.max_attempts=0", "log.level='debug'", "auth.typo=true", "server.work_dir='a'\nserver.directory='b'"} {
		if _, err := parse([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
