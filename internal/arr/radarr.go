package arr

import (
	"context"
	"log/slog"
	"time"
)

// Radarr is a Radarr v3 API client. STUB — owned by subagent 1.
type Radarr struct{}

// NewRadarr builds a client.
func NewRadarr(baseURL, apiKey string, timeout time.Duration, log *slog.Logger) *Radarr {
	return &Radarr{}
}

func (r *Radarr) ListMovies(ctx context.Context) ([]Movie, error)                      { panic("TODO") }
func (r *Radarr) ListTags(ctx context.Context) ([]Tag, error)                          { panic("TODO") }
func (r *Radarr) ListMovieFiles(ctx context.Context, movieID int) ([]MovieFile, error) { panic("TODO") }
func (r *Radarr) DeleteMovieFiles(ctx context.Context, ids []int) error                { panic("TODO") }

var _ RadarrAPI = (*Radarr)(nil)
