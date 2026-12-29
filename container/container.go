// Package container merangkai seluruh dependensi service.
package container

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	goredis "github.com/redis/go-redis/v9"
	"google.golang.org/grpc"

	"github.com/kurnhyalcantara/kingler/pkg/errcatalog"
	"github.com/kurnhyalcantara/kingler/pkg/httpapi"
	"github.com/kurnhyalcantara/kingler/pkg/platform/grpcclient"
	"github.com/kurnhyalcantara/kingler/pkg/platform/grpcserver"
	"github.com/kurnhyalcantara/kingler/pkg/platform/kafka"
	"github.com/kurnhyalcantara/kingler/pkg/platform/logger"
	"github.com/kurnhyalcantara/kingler/pkg/platform/outbox"
	"github.com/kurnhyalcantara/kingler/pkg/platform/postgres"
	"github.com/kurnhyalcantara/kingler/pkg/platform/redis"
	"github.com/kurnhyalcantara/kingler/pkg/platform/telemetry"

	"github.com/kurnhyalcantara/corsola/config"
	_httphandler "github.com/kurnhyalcantara/corsola/internal/delivery/http"
	_scheduler "github.com/kurnhyalcantara/corsola/internal/delivery/scheduler"
	_repocrypto "github.com/kurnhyalcantara/corsola/internal/repository/crypto"
	_grpcclient "github.com/kurnhyalcantara/corsola/internal/repository/grpcclient"
	_repostore "github.com/kurnhyalcantara/corsola/internal/repository/postgres"
	"github.com/kurnhyalcantara/corsola/internal/usecase"
)

type (
	Container struct {
		Log     *slog.Logger
		HTTP    http.Handler
		GRPC    *grpc.Server // nil bila server.grpc_enabled false
		Ready   func(ctx context.Context) error
		Workers []func(ctx context.Context) error // Workers berjalan sampai ctx dibatalkan.
		closers []func(ctx context.Context) error
	}

	infra struct {
		pool *pgxpool.Pool
		rds  *goredis.Client
	}
)

func Build(ctx context.Context, cfg *config.Config, version string) (c *Container, err error) {
	c = &Container{}
	defer func() {
		if err != nil {
			err = errors.Join(err, c.Close(context.WithoutCancel(ctx)))
			c = nil
		}
	}()

	in, err := c.openInfra(ctx, cfg, version)
	if err != nil {
		return
	}

	var (
		db       = stdlib.OpenDBFromPool(in.pool)
		catalog  = errcatalog.New(db, in.rds, cfg.App.Name, errcatalog.Config{}, c.Log)
		renderer = httpapi.NewRenderer(catalog, cfg.App.ErrorTypeURL, c.Log)
	)

	router := httpapi.NewRouter(renderer, c.Log)
	c.HTTP = router
	c.Ready = in.pool.Ping

	c.onClose(func(context.Context) error { return db.Close() })

	// Feature drafts
	err = c.registerDrafts(router, renderer, in.pool, cfg)
	if err != nil {
		return
	}

	if cfg.Server.GRPCEnabled {
		c.GRPC, err = grpcserver.New(grpcserver.Config{}, c.Log)
		if err != nil {
			return
		}
	}

	if !cfg.Kafka.Enabled {
		c.Log.Warn("kafka disabled: events stay in the outbox")
		return
	}

	err = c.openRelay(in.pool, kafka.Config{Brokers: cfg.Kafka.Brokers, ClientID: cfg.App.Name})
	return
}

func (c *Container) registerDrafts(router chi.Router, rd *httpapi.Renderer, pool *pgxpool.Pool, cfg *config.Config) error {
	cipher, err := _repocrypto.NewAESGCM(cfg.Encryption.ActiveKey, cfg.Encryption.KeyBytes)
	if err != nil {
		return err
	}
	// Koneksi baru dibuka saat RPC pertama, jadi service tetap start tanpa Authority.
	conn, err := grpcclient.New(cfg.Authority.Addr)
	if err != nil {
		return err
	}
	c.onClose(func(context.Context) error { return conn.Close() })

	drafts := usecase.NewDraftUsecase(usecase.DraftDeps{
		Drafts:    _repostore.NewDraftRepository(pool, cipher),
		Authority: _grpcclient.NewAuthority(conn, cfg.Authority.Timeout),
		Log:       c.Log,
	})
	_httphandler.NewDraftHandler(drafts).Register(router, rd)
	c.Workers = append(c.Workers, _scheduler.Worker(_scheduler.Job{
		Name:     "delete-expired-drafts",
		Interval: time.Hour,
		Timeout:  30 * time.Second,
		Run:      drafts.DeleteExpired,
	}, c.Log))
	return nil
}

// openRelay hanya mengirim isi outbox; consumer dirangkai bersama handler event pertamanya.
func (c *Container) openRelay(pool *pgxpool.Pool, cfg kafka.Config) error {
	producer, err := kafka.NewProducer(cfg)
	if err != nil {
		return err
	}
	c.onClose(func(context.Context) error {
		producer.Close()
		return nil
	})

	relay := outbox.NewRelay(pool, producer, outbox.RelayConfig{}, c.Log)
	c.Workers = append(c.Workers, relay.Run)
	return nil
}

func (c *Container) Close(ctx context.Context) error {
	var errs []error
	for _, closer := range slices.Backward(c.closers) {
		errs = append(errs, closer(ctx))
	}
	c.closers = nil
	return errors.Join(errs...)
}

func (c *Container) onClose(closer func(ctx context.Context) error) {
	c.closers = append(c.closers, closer)
}

func (c *Container) openInfra(ctx context.Context, cfg *config.Config, version string) (in infra, err error) {
	c.Log, err = logger.NewLogger(os.Stdout, logger.Config{
		Level:   cfg.Log.Level,
		Format:  cfg.Log.Format,
		Service: cfg.App.Name,
		Env:     cfg.App.Env,
		Version: version,
	})
	if err != nil {
		return
	}

	shutdownTelemetry, err := telemetry.Setup(ctx, telemetry.Config{
		Service:     cfg.App.Name,
		Env:         cfg.App.Env,
		Version:     version,
		Endpoint:    cfg.Telemetry.Endpoint,
		SampleRatio: cfg.Telemetry.SampleRatio,
	})
	if err != nil {
		return
	}
	c.onClose(shutdownTelemetry)

	in.pool, err = postgres.NewPool(ctx, postgres.Config{
		Host:            cfg.Postgres.Host,
		Port:            cfg.Postgres.Port,
		User:            cfg.Postgres.User,
		Password:        cfg.Postgres.Password,
		Database:        cfg.Postgres.Database,
		SSLMode:         cfg.Postgres.SSLMode,
		MaxConns:        cfg.Postgres.MaxConns,
		MinConns:        cfg.Postgres.MinConns,
		MaxConnLifetime: cfg.Postgres.MaxConnLifetime,
	})
	if err != nil {
		return
	}
	c.onClose(func(context.Context) error {
		in.pool.Close()
		return nil
	})

	in.rds, err = redis.NewClient(ctx, redis.Config{
		Addr:     cfg.Redis.Addr,
		Password: cfg.Redis.Password,
		DB:       cfg.Redis.DB,
	})
	if err != nil {
		return
	}
	c.onClose(func(context.Context) error { return in.rds.Close() })
	return
}
