// Package worker runs the periodic background jobs of an API process. Jobs
// claim their work in PostgreSQL (FOR UPDATE SKIP LOCKED), so every replica
// can run every job.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"temu.in/backend/internal/telemetry"
)

// Job is one periodic task. Run must be safe to call from several processes at
// once and should return promptly when ctx is cancelled.
type Job struct {
	Name     string
	Interval time.Duration
	// Timeout bounds one run; zero means one minute.
	Timeout time.Duration
	Run     func(ctx context.Context) error
}

// Service is work that never ends by itself. Run returns nil only when ctx ends;
// after an error it is started again.
type Service struct {
	Name string
	Run  func(ctx context.Context) error
}

// restartDelay keeps a service that cannot start from spinning.
const restartDelay = 2 * time.Second

// Group runs jobs and services until its context is cancelled.
type Group struct {
	jobs     []Job
	services []Service
	wg       sync.WaitGroup
	// OnRun observes every finished run (metrics); may be nil.
	OnRun func(job string, elapsed time.Duration, err error)
}

func (g *Group) Add(jobs ...Job) { g.jobs = append(g.jobs, jobs...) }

func (g *Group) AddServices(services ...Service) { g.services = append(g.services, services...) }

// Start launches everything. Wait blocks until all of it has returned.
func (g *Group) Start(ctx context.Context) {
	for _, service := range g.services {
		g.wg.Go(func() { g.keepRunning(ctx, service) })
	}
	for _, job := range g.jobs {
		g.wg.Go(func() { g.loop(ctx, job) })
	}
}

func (g *Group) Wait() { g.wg.Wait() }

func (g *Group) loop(ctx context.Context, job Job) {
	ticker := time.NewTicker(job.Interval)
	defer ticker.Stop()
	for {
		g.runOnce(ctx, job)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (g *Group) keepRunning(ctx context.Context, service Service) {
	for ctx.Err() == nil {
		if err := safely(ctx, service.Run); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "background service failed, starting again", "service", service.Name, "error", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(restartDelay):
		}
	}
}

func (g *Group) runOnce(ctx context.Context, job Job) {
	if ctx.Err() != nil {
		return
	}
	timeout := job.Timeout
	if timeout <= 0 {
		timeout = time.Minute
	}
	// A run that has started may finish during shutdown: it is not cancelled
	// with ctx, only bounded by its own timeout.
	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	start := time.Now()
	err := telemetry.Span(runCtx, "job "+job.Name, func(ctx context.Context) error { return safely(ctx, job.Run) })
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.ErrorContext(ctx, "background job failed", "job", job.Name, "error", err)
	}
	if g.OnRun != nil {
		g.OnRun(job.Name, time.Since(start), err)
	}
}

func safely(ctx context.Context, run func(context.Context) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v\n%s", r, debug.Stack())
		}
	}()
	return run(ctx)
}
