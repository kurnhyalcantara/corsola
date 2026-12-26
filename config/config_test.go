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
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const required = "postgres: {host: db, user: u, database: d}\nredis: {addr: \"r:6379\"}\n"

func TestLoadExample(t *testing.T) {
	if _, err := Load("config.example.yaml"); err != nil {
		t.Fatalf("example config must be valid: %v", err)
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
		"unknown key":    {"server:\n  ops_prot: 1\n", []string{"ops_prot"}},
		"malformed yaml": {"app: [", []string{"config: load"}},
		"all problems reported": {
			"app:\n  env: production\nserver:\n  ops_port: 0\n",
			[]string{"app.env", "server.ops_port", "postgres.host", "redis.addr"},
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
