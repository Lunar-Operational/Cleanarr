package arr

import (
	"context"
	"log/slog"
	"time"
)

// Sonarr is a Sonarr v3 API client. STUB — owned by subagent 1.
type Sonarr struct{}

// NewSonarr builds a client. baseURL has no trailing slash requirement.
func NewSonarr(baseURL, apiKey string, timeout time.Duration, log *slog.Logger) *Sonarr {
	return &Sonarr{}
}

func (s *Sonarr) ListSeries(ctx context.Context) ([]Series, error) { panic("TODO") }
func (s *Sonarr) ListTags(ctx context.Context) ([]Tag, error)      { panic("TODO") }
func (s *Sonarr) ListEpisodeFiles(ctx context.Context, seriesID int) ([]EpisodeFile, error) {
	panic("TODO")
}
func (s *Sonarr) DeleteEpisodeFiles(ctx context.Context, ids []int) error { panic("TODO") }

var _ SonarrAPI = (*Sonarr)(nil)
