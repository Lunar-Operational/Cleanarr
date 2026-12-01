// Package reaper contains the decision logic and the cycle runner.
package reaper

import (
	"context"
	"time"
)

// Summary is what one cycle reports.
type Summary struct {
	Scanned      int   // items looked at across both apps
	Qualifying   int   // items that passed every rule and would be / were reaped
	FilesDeleted int   // files deleted (0 in dry-run)
	BytesFreed   int64 // bytes freed (0 in dry-run)
	Errors       int   // non-fatal errors encountered
	Aborted      bool  // true when MAX_DELETIONS_PER_RUN was exceeded
	DryRun       bool
}

// Runner runs one reaping cycle. Constructed in package reaper; used by main.
type Runner interface {
	// RunOnce runs one full cycle. It returns an error only when the cycle as a
	// whole failed (e.g. cap exceeded, state could not be saved). Per-app and
	// per-item failures are counted in Summary.Errors and logged.
	RunOnce(ctx context.Context, now time.Time) (Summary, error)
}
