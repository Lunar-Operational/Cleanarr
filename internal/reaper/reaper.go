package reaper

import (
	"context"
	"log/slog"
	"time"

	"github.com/lovelyylayna/arr-reaper/internal/arr"
	"github.com/lovelyylayna/arr-reaper/internal/config"
	"github.com/lovelyylayna/arr-reaper/internal/state"
)

// Options wires a Reaper. Sonarr/Radarr are nil (untyped nil) when disabled.
type Options struct {
	Config config.Config
	Sonarr arr.SonarrAPI
	Radarr arr.RadarrAPI
	Store  state.Store
	Logger *slog.Logger
}

// Reaper implements Runner. STUB — owned by subagent 2.
type Reaper struct{}

// New builds a Reaper.
func New(opts Options) *Reaper { return &Reaper{} }

func (r *Reaper) RunOnce(ctx context.Context, now time.Time) (Summary, error) { panic("TODO") }

var _ Runner = (*Reaper)(nil)
