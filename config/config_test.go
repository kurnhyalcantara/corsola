package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil { //nolint:gosec // path dari t.TempDir
		t.Fatal(err)
	}
	return path
}

const required = "postgres: {host: db, user: u, database: d}\nredis: {addr: \"r:6379\"}\n" +
	"encryption: {active_key: k1, keys: {k1: " + testKey + "}}\n" +
	"authority: {addr: \"a:9090\"}\n"

const testKey = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="

func TestLoadExample(t *testing.T) {
	example, err := os.ReadFile("config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// Contoh sengaja tanpa kunci supaya tidak ada kunci bersama yang ikut tersalin.
	_, err = Load(write(t, string(example)))
	if err == nil || !strings.Contains(err.Error(), "encryption.keys.k1") {
		t.Fatalf("err = %v, want the example to ask for a key", err)
	}
	_, err = Load(write(t, strings.Replace(string(example), `k1: ""`, "k1: "+testKey, 1)))
	if err != nil {
		t.Fatalf("example config must be valid once a key is set: %v", err)
	}
}

func TestLoadYAMLOverridesDefaults(t *testing.T) {
	cfg, err := Load(write(t, required+"server:\n  shutdown_timeout: 3s\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.ShutdownTimeout != 3*time.Second {
		t.Errorf("shutdown_timeout = %s, want 3s", cfg.Server.ShutdownTimeout)
	}
	if len(cfg.Encryption.KeyBytes["k1"]) != aes256KeySize {
		t.Error("the encryption key was not decoded")
	}
	if cfg.Server.OpsPort != 9100 {
		t.Errorf("ops_port = %d, want default 9100", cfg.Server.OpsPort)
	}
}

func TestLoadIgnoresEnvironment(t *testing.T) {
	t.Setenv("CORSOLA_APP__NAME", "from-env")
	cfg, err := Load(write(t, required+"app:\n  name: from-yaml\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.App.Name != "from-yaml" {
		t.Errorf("app.name = %q, want from-yaml", cfg.App.Name)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := map[string]struct {
		yaml string
		want []string
	}{
		"unknown key":        {"server:\n  ops_prot: 1\n", []string{"ops_prot"}},
		"malformed yaml":     {"app: [", []string{"config: load"}},
		"unknown active key": {strings.Replace(required, "active_key: k1", "active_key: k2", 1), []string{"encryption.active_key"}},
		"short key":          {strings.Replace(required, testKey, "c2hvcnQ=", 1), []string{"encryption.keys.k1"}},
		"all problems reported": {
			"app:\n  env: production\nserver:\n  ops_port: 0\n",
			[]string{"app.env", "server.ops_port", "postgres.host", "redis.addr", "encryption.active_key", "authority.addr"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cfg, err := Load(write(t, tt.yaml))
			if err == nil {
				t.Fatal("expected an error")
			}
			if cfg != nil {
				t.Errorf("cfg = %+v, want nil on error", cfg)
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not mention %q", err, want)
				}
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "config.example.yaml") {
		t.Fatalf("error = %v, want ErrNotExist with a hint about config.example.yaml", err)
	}
}
