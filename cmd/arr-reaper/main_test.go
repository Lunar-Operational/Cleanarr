package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lovelyylayna/arr-reaper/internal/config"
	"github.com/lovelyylayna/arr-reaper/internal/reaper"
)

type fakeRunner struct {
	calls   atomic.Int32
	active  atomic.Int32
	maxSeen atomic.Int32
	delay   time.Duration
	fn      func(n int32) error
}

func (f *fakeRunner) RunOnce(ctx context.Context, now time.Time) (reaper.Summary, error) {
	n := f.calls.Add(1)
	a := f.active.Add(1)
	defer f.active.Add(-1)
	for {
		m := f.maxSeen.Load()
		if a <= m || f.maxSeen.CompareAndSwap(m, a) {
			break
		}
	}
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	if f.fn != nil {
		return reaper.Summary{}, f.fn(n)
	}
	return reaper.Summary{}, nil
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// fakeHeartbeat replaces state.WriteHeartbeat (a stub in parallel development).
func fakeHeartbeat(t *testing.T) {
	t.Helper()
	old := writeHeartbeat
	writeHeartbeat = func(p string, tm time.Time) error {
		return os.WriteFile(p, []byte(tm.Format(time.RFC3339Nano)), 0o644)
	}
	t.Cleanup(func() { writeHeartbeat = old })
}

func TestRunCycleOnceWritesHeartbeat(t *testing.T) {
	fakeHeartbeat(t)
	hb := filepath.Join(t.TempDir(), "heartbeat")
	r := &fakeRunner{}
	if err := runCycle(context.Background(), config.Config{HeartbeatFile: hb}, r, quiet()); err != nil {
		t.Fatal(err)
	}
	if r.calls.Load() != 1 {
		t.Fatalf("calls=%d", r.calls.Load())
	}
	if err := checkHealth(hb, time.Hour, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestFailedCycleNoHeartbeat(t *testing.T) {
	fakeHeartbeat(t)
	hb := filepath.Join(t.TempDir(), "heartbeat")
	r := &fakeRunner{fn: func(int32) error { return errors.New("cap exceeded") }}
	if err := runCycle(context.Background(), config.Config{HeartbeatFile: hb}, r, quiet()); err == nil {
		t.Fatal("expected error")
	}
	if _, err := os.Stat(hb); !os.IsNotExist(err) {
		t.Fatalf("heartbeat should not exist: %v", err)
	}
}

func TestPanicRecovered(t *testing.T) {
	r := &fakeRunner{fn: func(int32) error { panic("boom") }}
	if err := runCycle(context.Background(), config.Config{}, r, quiet()); err == nil {
		t.Fatal("expected error from panic")
	}
	if running.Load() {
		t.Fatal("running flag not cleared")
	}
}

func TestRunLoopSurvivesPanicAndNeverOverlaps(t *testing.T) {
	fakeHeartbeat(t)
	r := &fakeRunner{
		delay: 25 * time.Millisecond, // longer than the tick: ticks get dropped
		fn: func(n int32) error {
			if n == 1 {
				panic("first cycle panics")
			}
			return nil
		},
	}
	cfg := config.Config{Interval: 5 * time.Millisecond, RunOnStart: true, HeartbeatFile: filepath.Join(t.TempDir(), "hb")}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := run(ctx, cfg, r, quiet()); err != nil {
		t.Fatal(err)
	}
	if r.calls.Load() < 2 {
		t.Fatalf("loop did not survive panic, calls=%d", r.calls.Load())
	}
	if r.maxSeen.Load() != 1 {
		t.Fatalf("concurrent cycles observed: %d", r.maxSeen.Load())
	}
}

func TestRunWithoutRunOnStartWaitsForTick(t *testing.T) {
	r := &fakeRunner{}
	cfg := config.Config{Interval: time.Hour, RunOnStart: false}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := run(ctx, cfg, r, quiet()); err != nil {
		t.Fatal(err)
	}
	if r.calls.Load() != 0 {
		t.Fatalf("calls=%d", r.calls.Load())
	}
}

func TestInFlightCycleSurvivesSignalWithinGrace(t *testing.T) {
	old := shutdownGrace
	shutdownGrace = 2 * time.Second
	defer func() { shutdownGrace = old }()

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	var sawCancel atomic.Bool
	fr := ctxRunner{f: func(c context.Context) {
		cancel() // signal arrives mid-cycle
		time.Sleep(50 * time.Millisecond)
		if c.Err() != nil {
			sawCancel.Store(true)
		}
	}}
	wg.Add(1)
	go func() { defer wg.Done(); _ = runCycle(ctx, config.Config{}, fr, quiet()) }()
	wg.Wait()
	if sawCancel.Load() {
		t.Fatal("cycle context cancelled before grace elapsed")
	}
}

func TestCycleCancelledAfterGrace(t *testing.T) {
	old := shutdownGrace
	shutdownGrace = 30 * time.Millisecond
	defer func() { shutdownGrace = old }()

	ctx, cancel := context.WithCancel(context.Background())
	var cancelled atomic.Bool
	fr := ctxRunner{f: func(c context.Context) {
		cancel()
		select {
		case <-c.Done():
			cancelled.Store(true)
		case <-time.After(2 * time.Second):
		}
	}}
	_ = runCycle(ctx, config.Config{}, fr, quiet())
	if !cancelled.Load() {
		t.Fatal("cycle context not cancelled after grace")
	}
}

type ctxRunner struct{ f func(context.Context) }

func (c ctxRunner) RunOnce(ctx context.Context, _ time.Time) (reaper.Summary, error) {
	c.f(ctx)
	return reaper.Summary{}, nil
}

func TestCheckHealth(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	write := func(name string, tm time.Time) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(tm.Format(time.RFC3339)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if err := checkHealth(write("fresh", now.Add(-3*time.Hour)), 2*time.Hour, now); err != nil {
		t.Errorf("fresh: %v", err)
	}
	if err := checkHealth(write("stale", now.Add(-5*time.Hour)), 2*time.Hour, now); err == nil {
		t.Error("stale: expected error")
	}
	if err := checkHealth(filepath.Join(dir, "missing"), 2*time.Hour, now); err == nil {
		t.Error("missing: expected error")
	}
	bad := filepath.Join(dir, "bad")
	_ = os.WriteFile(bad, []byte("garbage"), 0o644)
	if err := checkHealth(bad, 2*time.Hour, now); err == nil {
		t.Error("malformed: expected error")
	}
}

func TestHealthEnv(t *testing.T) {
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	iv, hb, err := healthEnv(get)
	if err != nil || iv != 2*time.Hour || hb != filepath.Join("/data", "heartbeat") {
		t.Fatalf("defaults: %v %v %v", iv, hb, err)
	}
	env["INTERVAL"] = "30m"
	env["STATE_FILE"] = "/x/y/state.json"
	iv, hb, _ = healthEnv(get)
	if iv != 30*time.Minute || hb != filepath.Join("/x/y", "heartbeat") {
		t.Fatalf("got %v %v", iv, hb)
	}
	env["HEARTBEAT_FILE"] = "/hb"
	if _, hb, _ = healthEnv(get); hb != "/hb" {
		t.Fatalf("got %v", hb)
	}
	env["INTERVAL"] = "nope"
	if _, _, err = healthEnv(get); err == nil {
		t.Fatal("expected error")
	}
}
