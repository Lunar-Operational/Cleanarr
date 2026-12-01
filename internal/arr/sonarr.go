package arr

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"
)

// Sonarr is a Sonarr v3 API client.
type Sonarr struct{ c *client }

// NewSonarr builds a client. A trailing slash on baseURL is tolerated.
func NewSonarr(baseURL, apiKey string, timeout time.Duration, log *slog.Logger) *Sonarr {
	return &Sonarr{c: newClient(baseURL, apiKey, timeout, log)}
}

func (s *Sonarr) ListSeries(ctx context.Context) ([]Series, error) {
	var out []Series
	err := s.c.do(ctx, "GET", "/api/v3/series", nil, &out)
	return out, err
}

func (s *Sonarr) ListTags(ctx context.Context) ([]Tag, error) {
	var out []Tag
	err := s.c.do(ctx, "GET", "/api/v3/tag", nil, &out)
	return out, err
}

func (s *Sonarr) ListEpisodeFiles(ctx context.Context, seriesID int) ([]EpisodeFile, error) {
	var out []EpisodeFile
	err := s.c.do(ctx, "GET", fmt.Sprintf("/api/v3/episodefile?seriesId=%d", seriesID), nil, &out)
	return out, err
}

// DeleteEpisodeFiles deletes episode files in bulk. An empty ids slice is a no-op.
func (s *Sonarr) DeleteEpisodeFiles(ctx context.Context, ids []int) error {
	if len(ids) == 0 {
		return nil
	}
	body, err := json.Marshal(struct {
		EpisodeFileIDs []int `json:"episodeFileIds"`
	}{ids})
	if err != nil {
		return err
	}
	return s.c.do(ctx, "DELETE", "/api/v3/episodefile/bulk", body, nil)
}

var _ SonarrAPI = (*Sonarr)(nil)
