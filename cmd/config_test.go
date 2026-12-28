package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testConfigDir(t *testing.T) string {
	t.Helper()
	if err := os.MkdirAll("../config", 0700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("../config", "config-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func TestLoadServerConfig(t *testing.T) {
	dir := testConfigDir(t)
	path := filepath.Join(dir, "config.toml")
	if _, err := loadServerConfig(filepath.Join(dir, "absent", "config.toml")); err == nil {
		t.Fatal("expected creation error")
	}
	_, err := loadServerConfig(path)
	if err != nil && !strings.Contains(err.Error(), "work_dir") {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "[session]") {
		t.Fatalf("missing defaults: %v", err)
	}
	for _, key := range []string{"directory", "work_dir"} {
		text := "[server]\n" + key + "='" + dir + "'\nport=4321"
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := loadServerConfig(path)
		if err != nil || cfg.Server.WorkDir != dir || cfg.Server.Port != 4321 {
			t.Fatalf("load %s: %v", key, err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != text {
			t.Fatal("changed existing config")
		}
	}
	if err := os.WriteFile(path, []byte("[server]\nwork_dir='"+filepath.Join(dir, "missing")+"'"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadServerConfig(path); err == nil {
		t.Fatal("accepted missing work directory")
	}
}

func TestLog(t *testing.T) {
	dir := testConfigDir(t)
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[server]\nwork_dir='"+dir+"'\n[log]\nlevel='warn'"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadServerConfig(path)
	if err != nil {
		t.Fatal(err)
	}

	var console strings.Builder
	log, closeLog, err := openLog(cfg.Log, &console)
	if err != nil {
		t.Fatal(err)
	}
	log.Info("hidden")
	log.Warn("visible")
	closeLog()
	if !strings.Contains(console.String(), "visible") || strings.Contains(console.String(), "hidden") {
		t.Fatalf("console: %s", console.String())
	}
	console.Reset()
	cfg.Log.Dir = filepath.Join(dir, "log.log")
	log, closeLog, err = openLog(cfg.Log, &console)
	if err != nil {
		t.Fatal(err)
	}
	log.Info("hidden")
	log.Warn("visible")
	closeLog()
	data, err := os.ReadFile(cfg.Log.Dir)
	if err != nil || console.Len() != 0 || strings.Contains(string(data), "hidden") || !strings.Contains(string(data), "visible") {
		t.Fatalf("log: %s %v", data, err)
	}
	cfg.Log.Enabled = false
	cfg.Log.Dir = dir
	console.Reset()
	log, closeLog, err = openLog(cfg.Log, &console)
	if err != nil {
		t.Fatal(err)
	}
	log.Error("disabled")
	closeLog()
	if console.Len() != 0 {
		t.Fatal("disabled logger wrote to terminal")
	}
}
