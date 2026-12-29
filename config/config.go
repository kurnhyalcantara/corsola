// Package config memuat konfigurasi service dari file YAML.
package config

import (
	"encoding/base64"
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

const (
	DefaultPath = "config/config.yaml"

	aes256KeySize  = 32
	maxKeyIDLength = 32
)

type (
	Config struct {
		App        App        `koanf:"app"`
		Server     Server     `koanf:"server"`
		Log        Log        `koanf:"log"`
		Telemetry  Telemetry  `koanf:"telemetry"`
		Postgres   Postgres   `koanf:"postgres"`
		Redis      Redis      `koanf:"redis"`
		Kafka      Kafka      `koanf:"kafka"`
		Encryption Encryption `koanf:"encryption"`
		Authority  Authority  `koanf:"authority"`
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

	Encryption struct {
		ActiveKey string            `koanf:"active_key"`
		Keys      map[string]string `koanf:"keys"`
		// KeyBytes adalah Keys yang sudah di-decode, diisi oleh validate.
		KeyBytes map[string][]byte `koanf:"-"`
	}

	Authority struct {
		Addr    string        `koanf:"addr"`
		Timeout time.Duration `koanf:"timeout"`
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
		"authority.timeout":       "2s",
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

// DecodedKeys tidak menyertakan isi kunci di pesan error.
func (e Encryption) DecodedKeys() (keys map[string][]byte, err error) {
	var errs []error
	keys = make(map[string][]byte, len(e.Keys))
	for id, encoded := range e.Keys {
		key, decodeErr := base64.StdEncoding.DecodeString(encoded)
		if decodeErr != nil || len(key) != aes256KeySize || id == "" || len(id) > maxKeyIDLength {
			errs = append(errs, fmt.Errorf("encryption.keys.%s must be a base64 encoded %d-byte key with an id of at most %d characters", id, aes256KeySize, maxKeyIDLength))
			continue
		}
		keys[id] = key
	}
	err = errors.Join(errs...)
	if err != nil {
		keys = nil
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
		{"authority.addr", c.Authority.Addr},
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
	if c.Authority.Timeout <= 0 {
		errs = append(errs, errors.New("authority.timeout must be greater than 0"))
	}
	if c.Telemetry.SampleRatio < 0 || c.Telemetry.SampleRatio > 1 {
		errs = append(errs, fmt.Errorf("telemetry.sample_ratio must be between 0 and 1, got %v", c.Telemetry.SampleRatio))
	}
	if _, ok := c.Encryption.Keys[c.Encryption.ActiveKey]; !ok {
		errs = append(errs, errors.New("encryption.active_key must name one of encryption.keys"))
	}
	keyBytes, err := c.Encryption.DecodedKeys()
	c.Encryption.KeyBytes = keyBytes
	if err != nil {
		errs = append(errs, err)
	}
	if c.Kafka.Enabled && len(c.Kafka.Brokers) == 0 {
		errs = append(errs, errors.New("kafka.brokers is required when kafka.enabled is true"))
	}
	return errors.Join(errs...)
}
