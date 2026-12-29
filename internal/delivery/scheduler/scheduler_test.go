package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func start(t *testing.T, log *slog.Logger, run func(ctx context.Context) error) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- Worker(Job{
			Name:     "test",
			Interval: time.Hour,
			Timeout:  30 * time.Second,
			Run:      run,
		}, log)(ctx)
	}()
	return func() {
		cancel()
		err := <-done
		if err != nil {
			t.Errorf("worker returned %v, want nil", err)
		}
	}
}

func TestWorkerRunsAfterStartThenEveryInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var runs atomic.Int32
		stop := start(t, slog.New(slog.DiscardHandler), func(context.Context) error {
			runs.Add(1)
			return nil
		})
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if runs.Load() != 1 {
			t.Errorf("runs after start = %d, want 1", runs.Load())
		}
		time.Sleep(3*time.Hour + 5*time.Minute)
		synctest.Wait()
		if runs.Load() != 4 {
			t.Errorf("runs after three more hours = %d, want 4", runs.Load())
		}
		stop()
	})
}

func TestWorkerSurvivesFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var (
			logs strings.Builder
			runs int
		)
		stop := start(t, slog.New(slog.NewTextHandler(&logs, nil)), func(ctx context.Context) error {
			runs++
			switch runs {
			case 1:
				return errors.New("database down")
			case 2:
				panic("boom")
			case 3:
				<-ctx.Done() // macet sampai Timeout
				return ctx.Err()
			}
			return nil
		})
		time.Sleep(4 * time.Hour)
		synctest.Wait()
		stop()
		if runs != 4 {
			t.Errorf("runs = %d, want 4", runs)
		}
		for _, want := range []string{"database down", "panic: boom", "deadline exceeded"} {
			if !strings.Contains(logs.String(), want) {
				t.Errorf("logs do not mention %q", want)
			}
		}
	})
}

func TestWorkerStopsDuringARun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs strings.Builder
		running := make(chan struct{})
		stop := start(t, slog.New(slog.NewTextHandler(&logs, nil)), func(ctx context.Context) error {
			close(running)
			<-ctx.Done()
			return ctx.Err()
		})
		<-running
		stop()
		if logs.String() != "" {
			t.Errorf("shutdown was logged as a failure: %s", logs.String())
		}
	})
}
