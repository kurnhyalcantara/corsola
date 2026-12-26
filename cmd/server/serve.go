package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"

	"github.com/kurnhyalcantara/corsola/config"
	"github.com/kurnhyalcantara/corsola/container"
)

func newServeCmd(configPath *string) *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Run the service",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(*configPath)
			if err != nil {
				return err
			}
			return serve(cmd.Context(), cfg)
		},
	}
}

func serve(ctx context.Context, cfg *config.Config) (err error) {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	app, err := container.Build(ctx, cfg, buildVersion)
	if err != nil {
		return
	}

	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.Server.ShutdownTimeout)
		defer cancel()
		err = errors.Join(err, app.Close(closeCtx))
	}()

	slog.SetDefault(app.Log)
	err = run(ctx, cfg.Server, app)
	return
}

func run(ctx context.Context, cfg config.Server, app *container.Container) (err error) {
	var (
		lc        net.ListenConfig
		listeners = map[string]net.Listener{}
		ports     = map[string]int{
			"http": cfg.HTTPPort,
			"ops":  cfg.OpsPort,
		}
	)

	if app.GRPC != nil {
		ports["grpc"] = cfg.GRPCPort
	}

	for name, port := range ports {
		listeners[name], err = lc.Listen(ctx, "tcp", fmt.Sprintf(":%d", port))
		if err != nil {
			delete(listeners, name)
			for _, ln := range listeners {
				_ = ln.Close()
			}
			err = fmt.Errorf("listen %s: %w", name, err)
			return
		}
	}

	group, ctx := errgroup.WithContext(ctx)
	serveHTTP(ctx, group, listeners["http"], app.HTTP, cfg.ShutdownTimeout)
	serveHTTP(ctx, group, listeners["ops"], opsHandler(app.Ready), cfg.ShutdownTimeout)

	if app.GRPC != nil {
		serveGRPC(ctx, group, listeners["grpc"], app.GRPC, cfg.ShutdownTimeout)
	}

	for _, worker := range app.Workers {
		group.Go(func() error { return worker(ctx) })
	}

	app.Log.Info("service started")

	for name, ln := range listeners {
		app.Log.Info("listening", "server", name, "addr", ln.Addr().String())
	}

	err = group.Wait()
	app.Log.Info("service stopped")
	return
}

func serveHTTP(ctx context.Context, group *errgroup.Group, ln net.Listener, handler http.Handler, timeout time.Duration) {
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	group.Go(func() error {
		err := server.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	})

	group.Go(func() error {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		err := server.Shutdown(shutdownCtx)
		if err != nil {
			return errors.Join(fmt.Errorf("shutdown %s: %w", ln.Addr(), err), server.Close())
		}
		return nil
	})
}

func serveGRPC(ctx context.Context, group *errgroup.Group, ln net.Listener, server *grpc.Server, timeout time.Duration) {
	group.Go(func() error { return server.Serve(ln) })
	group.Go(func() error {
		<-ctx.Done()
		// GracefulStop menunggu semua stream selesai, jadi perlu dibatasi waktunya.
		timer := time.AfterFunc(timeout, server.Stop)
		defer timer.Stop()
		server.GracefulStop()
		return nil
	})
}

func opsHandler(ready func(ctx context.Context) error) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		err := ready(ctx)
		if err != nil {
			slog.WarnContext(ctx, "service not ready", "error", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	return mux
}
