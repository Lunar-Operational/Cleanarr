// Command arr-reaper periodically deletes the media files of unmonitored
// Sonarr series and Radarr movies through the *arr APIs.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/lovelyylayna/arr-reaper/internal/arr"
	"github.com/lovelyylayna/arr-reaper/internal/config"
	"github.com/lovelyylayna/arr-reaper/internal/reaper"
	"github.com/lovelyylayna/arr-reaper/internal/state"
)

// version is set at build time via -ldflags "-X main.version=...".
var version = "dev"

// shutdownGrace is how long an in-flight cycle may keep running after a
// termination signal before its context is cancelled.
var shutdownGrace = 30 * time.Second

// writeHeartbeat is a variable so tests can substitute it.
var writeHeartbeat = state.WriteHeartbeat

type runner interface {
	RunOnce(ctx context.Context, now time.Time) (reaper.Summary, error)
}

func main() { os.Exit(realMain()) }

func realMain() int {
	once := flag.Bool("once", false, "run a single cycle and exit (0 on success, 1 on error)")
	health := flag.Bool("healthcheck", false, "exit 0 if the heartbeat is fresh, 1 otherwise")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return 0
	}
	if *health {
		// Deliberately independent of config.Load: must work without API keys.
		interval, hb, err := healthEnv(os.Getenv)
		if err == nil {
			err = checkHealth(hb, interval, time.Now())
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "unhealthy:", err)
			return 1
		}
		return 0
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config error:", err)
		return 1
	}
	logger := newLogger(cfg)
	logStartup(logger, cfg)

	opts := reaper.Options{
		Config: cfg,
		Store:  state.NewFileStore(cfg.StateFile),
		Logger: logger,
	}
	// Assign only when enabled: a typed-nil pointer in the interface would
	// defeat the reaper's nil check.
	if cfg.Sonarr.Enabled() {
		opts.Sonarr = arr.NewSonarr(cfg.Sonarr.URL, cfg.Sonarr.APIKey, cfg.HTTPTimeout, logger)
	}
	if cfg.Radarr.Enabled() {
		opts.Radarr = arr.NewRadarr(cfg.Radarr.URL, cfg.Radarr.APIKey, cfg.HTTPTimeout, logger)
	}
	r := reaper.New(opts)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *once {
		if err := runCycle(ctx, cfg, r, logger); err != nil {
			return 1
		}
		return 0
	}
	if err := run(ctx, cfg, r, logger); err != nil {
		logger.Error("fatal", "err", err)
		return 1
	}
	return 0
}

func newLogger(cfg config.Config) *slog.Logger {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(cfg.LogLevel)); err != nil {
		lvl = slog.LevelInfo
	}
	ho := &slog.HandlerOptions{Level: lvl}
	if strings.EqualFold(cfg.LogFormat, "json") {
		return slog.New(slog.NewJSONHandler(os.Stdout, ho))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, ho))
}

// logStartup logs the effective configuration. API keys are never logged.
func logStartup(l *slog.Logger, cfg config.Config) {
	l.Info("arr-reaper starting",
		"version", version,
		"dry_run", cfg.DryRun,
		"sonarr_enabled", cfg.Sonarr.Enabled(),
		"sonarr_url", cfg.Sonarr.URL,
		"radarr_enabled", cfg.Radarr.Enabled(),
		"radarr_url", cfg.Radarr.URL,
		"interval", cfg.Interval,
		"run_on_start", cfg.RunOnStart,
		"grace_period", cfg.GracePeriod,
		"require_list_tag", cfg.RequireListTag,
		"list_tags", cfg.ListTags,
		"exclude_tags", cfg.ExcludeTags,
		"max_deletions_per_run", cfg.MaxDeletionsPerRun,
		"state_file", cfg.StateFile,
		"heartbeat_file", cfg.HeartbeatFile,
		"http_timeout", cfg.HTTPTimeout,
	)
	if cfg.DryRun {
		l.Info("DRY RUN: nothing will be deleted, set DRY_RUN=false to go live")
	} else {
		l.Warn("LIVE MODE: media files will be deleted")
	}
}

var running atomic.Bool

// runCycle runs one cycle. It never overlaps with another cycle, recovers
// panics, and writes the heartbeat only when the cycle succeeded.
//
// Shutdown choice: the cycle context is derived with context.WithoutCancel, so
// a SIGINT/SIGTERM does not abort in-flight HTTP calls (which could leave a
// bulk delete half-reported). Only if the cycle is still running shutdownGrace
// after the signal is its context cancelled.
func runCycle(parent context.Context, cfg config.Config, r runner, logger *slog.Logger) (err error) {
	if !running.CompareAndSwap(false, true) {
		logger.Warn("previous cycle still running, skipping")
		return errors.New("cycle already running")
	}
	defer running.Store(false)

	ctx, cancel := context.WithCancel(context.WithoutCancel(parent))
	defer cancel()
	var timer atomic.Pointer[time.Timer]
	stopAfter := context.AfterFunc(parent, func() {
		logger.Info("shutdown requested, letting in-flight cycle finish", "grace", shutdownGrace)
		timer.Store(time.AfterFunc(shutdownGrace, cancel))
	})
	defer func() {
		stopAfter()
		if t := timer.Load(); t != nil {
			t.Stop()
		}
	}()

	defer func() {
		if p := recover(); p != nil {
			logger.Error("cycle panicked", "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", p)
		}
	}()

	// The reaper itself logs the per-cycle summary line.
	start := time.Now()
	sum, err := r.RunOnce(ctx, start)
	if err != nil {
		logger.Error("cycle failed", "err", err, "aborted", sum.Aborted, "duration", time.Since(start))
		return err
	}
	if cfg.HeartbeatFile != "" {
		if herr := writeHeartbeat(cfg.HeartbeatFile, time.Now()); herr != nil {
			logger.Error("writing heartbeat failed", "err", herr)
		}
	}
	return nil
}

// run is the scheduler loop. Cycles run synchronously, so they never overlap;
// ticks arriving during a long cycle are dropped by the ticker.
func run(ctx context.Context, cfg config.Config, r runner, logger *slog.Logger) error {
	if cfg.Interval <= 0 {
		return fmt.Errorf("invalid interval %s", cfg.Interval)
	}
	if cfg.RunOnStart && ctx.Err() == nil {
		_ = runCycle(ctx, cfg, r, logger)
	} else if cfg.HeartbeatFile != "" {
		// No cycle yet: seed the heartbeat so the container is not reported
		// unhealthy before the first tick. A real failure still shows up once
		// 2×INTERVAL passes without a successful cycle.
		if err := writeHeartbeat(cfg.HeartbeatFile, time.Now()); err != nil {
			logger.Error("writing heartbeat failed", "err", err)
		}
	}
	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			logger.Info("shutting down")
			return nil
		case <-ticker.C:
			if ctx.Err() != nil {
				continue
			}
			_ = runCycle(ctx, cfg, r, logger)
		}
	}
}

// healthEnv reads only INTERVAL and the heartbeat location from the
// environment, so -healthcheck works without Sonarr/Radarr configuration.
func healthEnv(getenv func(string) string) (time.Duration, string, error) {
	interval := 2 * time.Hour
	if v := strings.TrimSpace(getenv("INTERVAL")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return 0, "", fmt.Errorf("invalid INTERVAL %q", v)
		}
		interval = d
	}
	hb := strings.TrimSpace(getenv("HEARTBEAT_FILE"))
	if hb == "" {
		sf := strings.TrimSpace(getenv("STATE_FILE"))
		if sf == "" {
			sf = "/data/state.json"
		}
		hb = filepath.Join(filepath.Dir(sf), "heartbeat")
	}
	return interval, hb, nil
}

// checkHealth returns nil iff the heartbeat file exists and its timestamp is
// within 2*interval of now.
func checkHealth(heartbeatPath string, interval time.Duration, now time.Time) error {
	t, err := state.ReadHeartbeat(heartbeatPath)
	if err != nil {
		return fmt.Errorf("heartbeat: %w", err)
	}
	if age := now.Sub(t); age > 2*interval {
		return fmt.Errorf("heartbeat is stale: last success %s ago (limit %s)", age.Round(time.Second), 2*interval)
	}
	return nil
}
