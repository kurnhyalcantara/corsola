// Package config memuat konfigurasi service dari file YAML.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/go-viper/mapstructure/v2"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/confmap"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
)

const DefaultPath = "config/config.yaml"

type (
	Config struct {
		App       App       `koanf:"app"`
		Server    Server    `koanf:"server"`
		Log       Log       `koanf:"log"`
		Telemetry Telemetry `koanf:"telemetry"`
		Postgres  Postgres  `koanf:"postgres"`
		Redis     Redis     `koanf:"redis"`
		Kafka     Kafka     `koanf:"kafka"`
	}

	App struct {
		Name         string `koanf:"name"`
		Env          string `koanf:"env"`
		ErrorTypeURL string `koanf:"error_type_url"`
	}

	Server struct {
		HTTPPort        int           `koanf:"http_port"`
		GRPCEnabled     bool          `koanf:"grpc_enabled"`
		GRPCPort        int           `koanf:"grpc_port"`
		OpsPort         int           `koanf:"ops_port"`
		ShutdownTimeout time.Duration `koanf:"shutdown_timeout"`
	}

	Log struct {
		Level  string `koanf:"level"`
		Format string `koanf:"format"`
	}

	Telemetry struct {
		Endpoint    string  `koanf:"endpoint"`
		SampleRatio float64 `koanf:"sample_ratio"`
	}

	Postgres struct {
		Host            string        `koanf:"host"`
		Port            int           `koanf:"port"`
		User            string        `koanf:"user"`
		Password        string        `koanf:"password"`
		Database        string        `koanf:"database"`
		SSLMode         string        `koanf:"ssl_mode"`
		MaxConns        int32         `koanf:"max_conns"`
		MinConns        int32         `koanf:"min_conns"`
		MaxConnLifetime time.Duration `koanf:"max_conn_lifetime"`
	}

	Redis struct {
		Addr     string `koanf:"addr"`
		Password string `koanf:"password"`
		DB       int    `koanf:"db"`
	}

	Kafka struct {
		Enabled bool     `koanf:"enabled"`
		Brokers []string `koanf:"brokers"`
	}
)

func defaults() map[string]any {
	return map[string]any{
		"app.name":                "corsola",
		"app.env":                 "dev",
		"server.http_port":        8080,
		"server.grpc_port":        9090,
		"server.ops_port":         9100,
		"server.shutdown_timeout": "15s",
		"telemetry.sample_ratio":  1.0,
	}
}

func Load(path string) (cfg *Config, err error) {
	k := koanf.New(".")

	err = k.Load(confmap.Provider(defaults(), "."), nil)
	if err != nil {
		err = fmt.Errorf("config: load defaults: %w", err)
		return
	}

	err = k.Load(file.Provider(path), yaml.Parser())
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = fmt.Errorf("config: %w (copy config/config.example.yaml to create it)", err)
			return
		}
		err = fmt.Errorf("config: load %s: %w", path, err)
		return
	}

	err = k.UnmarshalWithConf("", &cfg, koanf.UnmarshalConf{
		DecoderConfig: &mapstructure.DecoderConfig{
			DecodeHook:       mapstructure.StringToTimeDurationHookFunc(),
			ErrorUnused:      true,
			WeaklyTypedInput: true,
			TagName:          "koanf",
		},
	})
	if err != nil {
		err = fmt.Errorf("config: parse %s: %w", path, err)
		return
	}

	err = cfg.validate()
	if err != nil {
		cfg, err = nil, fmt.Errorf("config: invalid %s: %w", path, err)
		return
	}
	return
}

func (c *Config) validate() error {
	var errs []error
	switch c.App.Env {
	case "dev", "stag", "prod":
	default:
		errs = append(errs, fmt.Errorf("app.env must be dev, stag, or prod, got %q", c.App.Env))
	}
	for _, required := range []struct{ key, value string }{
		{"app.name", c.App.Name},
		{"postgres.host", c.Postgres.Host},
		{"postgres.user", c.Postgres.User},
		{"postgres.database", c.Postgres.Database},
		{"redis.addr", c.Redis.Addr},
	} {
		if required.value == "" {
			errs = append(errs, fmt.Errorf("%s is required", required.key))
		}
	}
	for _, port := range []struct {
		key   string
		value int
	}{
		{"server.http_port", c.Server.HTTPPort},
		{"server.grpc_port", c.Server.GRPCPort},
		{"server.ops_port", c.Server.OpsPort},
	} {
		if port.value < 1 || port.value > 65535 {
			errs = append(errs, fmt.Errorf("%s must be between 1 and 65535, got %d", port.key, port.value))
		}
	}
	if c.Server.ShutdownTimeout <= 0 {
		errs = append(errs, errors.New("server.shutdown_timeout must be greater than 0"))
	}
	if c.Telemetry.SampleRatio < 0 || c.Telemetry.SampleRatio > 1 {
		errs = append(errs, fmt.Errorf("telemetry.sample_ratio must be between 0 and 1, got %v", c.Telemetry.SampleRatio))
	}
	if c.Kafka.Enabled && len(c.Kafka.Brokers) == 0 {
		errs = append(errs, errors.New("kafka.brokers is required when kafka.enabled is true"))
	}
	return errors.Join(errs...)
}
