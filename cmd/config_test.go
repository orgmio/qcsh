package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadServerConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg, err := loadServerConfig(path, true)
	if err != nil || cfg != (ServerConfig{"0.0.0.0", 2159, "/etc/qcsh"}) {
		t.Fatalf("defaults: %+v, %v", cfg, err)
	}
	for _, tc := range []struct {
		input string
		want  ServerConfig
	}{
		{"port=4321", ServerConfig{"0.0.0.0", 4321, "/etc/qcsh"}},
		{"listen='::1'\ndirectory='/tmp/test'", ServerConfig{"::1", 2159, "/tmp/test"}},
		{"port=65536", ServerConfig{}},
		{"port=", ServerConfig{}},
	} {
		if err := os.WriteFile(path, []byte("[server]\n"+tc.input), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := loadServerConfig(path, true)
		if got != tc.want || (err != nil) != (tc.want == ServerConfig{}) {
			t.Errorf("%q: %+v, %v", tc.input, got, err)
		}
	}
}
