package worker

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGroupKeepsRunningAfterErrorsAndPanics(t *testing.T) {
	var runs atomic.Int32
	var errs atomic.Int32
	done := make(chan struct{})
	g := &Group{OnRun: func(_ string, _ time.Duration, err error) {
		if err != nil {
			errs.Add(1)
		}
	}}
	g.Add(Job{Name: "flaky", Interval: time.Millisecond, Run: func(context.Context) error {
		switch runs.Add(1) {
		case 1:
			return errors.New("temporary")
		case 2:
			panic("boom")
		case 3:
			close(done)
		}
		return nil
	}})
	ctx, cancel := context.WithCancel(context.Background())
	g.Start(ctx)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("job stopped after a failure")
	}
	cancel()
	g.Wait()
	if errs.Load() != 2 {
		t.Fatalf("observed %d failures, want 2", errs.Load())
	}
}

func TestShutdownLetsTheCurrentRunFinish(t *testing.T) {
	started, finished := make(chan struct{}), atomic.Bool{}
	g := &Group{}
	g.Add(Job{Name: "slow", Interval: time.Hour, Run: func(ctx context.Context) error {
		close(started)
		time.Sleep(50 * time.Millisecond)
		finished.Store(ctx.Err() == nil)
		return nil
	}})
	ctx, cancel := context.WithCancel(context.Background())
	g.Start(ctx)
	<-started
	cancel()
	g.Wait()
	if !finished.Load() {
		t.Fatal("the run was cut short by shutdown")
	}
}

func TestSafelyReportsPanics(t *testing.T) {
	err := safely(context.Background(), func(context.Context) error { panic("boom") })
	if err == nil || !strings.Contains(err.Error(), "panic: boom") {
		t.Fatalf("err = %v", err)
	}
}
