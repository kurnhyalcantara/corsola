package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/kurnhyalcantara/corsola/config"
	"github.com/kurnhyalcantara/corsola/container"
)

func TestVersion(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCmd()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"version"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{buildVersion, buildCommit, buildDate} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output %q does not contain %q", out.String(), want)
		}
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().(*net.TCPAddr).Port
}

func testApp(ready error) *container.Container {
	return &container.Container{
		Log:   slog.New(slog.DiscardHandler),
		HTTP:  http.NotFoundHandler(),
		GRPC:  grpc.NewServer(),
		Ready: func(context.Context) error { return ready },
	}
}

func testServer(t *testing.T) config.Server {
	t.Helper()
	return config.Server{
		HTTPPort: freePort(t), GRPCPort: freePort(t), OpsPort: freePort(t), ShutdownTimeout: time.Second,
	}
}

func get(ctx context.Context, port int, path string) (status int, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), nil)
	if err != nil {
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return
	}
	status, err = resp.StatusCode, resp.Body.Close()
	return
}

func TestRunServesUntilCancelled(t *testing.T) {
	tests := map[string]struct {
		ready error
		want  int
	}{
		"ready":     {nil, http.StatusOK},
		"not ready": {errors.New("database is down"), http.StatusServiceUnavailable},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			cfg := testServer(t)
			done := make(chan error, 1)
			go func() { done <- run(ctx, cfg, testApp(tt.ready)) }()

			deadline := time.Now().Add(5 * time.Second)
			status, err := get(ctx, cfg.OpsPort, "/healthz")
			for err != nil {
				if time.Now().After(deadline) {
					t.Fatalf("service did not become healthy: %v", err)
				}
				time.Sleep(10 * time.Millisecond)
				status, err = get(ctx, cfg.OpsPort, "/healthz")
			}
			if status != http.StatusOK {
				t.Errorf("/healthz = %d, want 200", status)
			}
			status, err = get(ctx, cfg.OpsPort, "/readyz")
			if err != nil || status != tt.want {
				t.Errorf("/readyz = %d, %v; want %d", status, err, tt.want)
			}
			status, err = get(ctx, cfg.HTTPPort, "/")
			if err != nil || status != http.StatusNotFound {
				t.Errorf("REST port = %d, %v; want the app handler", status, err)
			}

			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("run returned %v, want nil", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("run did not stop after cancellation")
			}
		})
	}
}

func TestRunPortInUse(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	cfg := testServer(t)
	cfg.HTTPPort = ln.Addr().(*net.TCPAddr).Port
	err = run(t.Context(), cfg, testApp(nil))
	if err == nil || !strings.Contains(err.Error(), "listen http") {
		t.Fatalf("run returned %v, want a listen http error", err)
	}
}
