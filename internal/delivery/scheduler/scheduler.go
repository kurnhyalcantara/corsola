// Package scheduler menjalankan pekerjaan berkala di dalam proses service.
package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"runtime/debug"
	"time"
)

type Job struct {
	Name     string
	Interval time.Duration
	Timeout  time.Duration // batas satu kali jalan
	Run      func(ctx context.Context) error
}

// Worker menjalankan job sekali setelah start, lalu setiap Interval, sampai ctx dibatalkan.
// Kegagalan job hanya dicatat, karena worker yang mengembalikan error menghentikan service.
func Worker(job Job, log *slog.Logger) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		delay := jitter(job.Interval)
		for sleep(ctx, delay) {
			err := runOnce(ctx, job)
			if err != nil && ctx.Err() == nil {
				log.ErrorContext(ctx, "scheduled job failed", "job", job.Name, "error", err)
			}
			delay = job.Interval + jitter(job.Interval)
		}
		return nil
	}
}

func runOnce(ctx context.Context, job Job) (err error) {
	ctx, cancel := context.WithTimeout(ctx, job.Timeout)
	defer cancel()
	defer func() {
		v := recover()
		if v != nil {
			err = fmt.Errorf("panic: %v\n%s", v, debug.Stack())
		}
	}()
	return job.Run(ctx)
}

// jitter mencegah semua instance menjalankan job pada saat yang sama.
func jitter(interval time.Duration) time.Duration {
	return rand.N(interval/60 + 1) //nolint:gosec // bukan untuk keamanan
}

// sleep mengembalikan false bila ctx dibatalkan.
func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
