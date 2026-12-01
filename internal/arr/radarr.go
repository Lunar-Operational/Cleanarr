package arr

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"
)

// Radarr is a Radarr v3 API client.
type Radarr struct{ c *client }

// NewRadarr builds a client. A trailing slash on baseURL is tolerated.
func NewRadarr(baseURL, apiKey string, timeout time.Duration, log *slog.Logger) *Radarr {
	return &Radarr{c: newClient(baseURL, apiKey, timeout, log)}
}

func (r *Radarr) ListMovies(ctx context.Context) ([]Movie, error) {
	var out []Movie
	err := r.c.do(ctx, "GET", "/api/v3/movie", nil, &out)
	return out, err
}

func (r *Radarr) ListTags(ctx context.Context) ([]Tag, error) {
	var out []Tag
	err := r.c.do(ctx, "GET", "/api/v3/tag", nil, &out)
	return out, err
}

func (r *Radarr) ListMovieFiles(ctx context.Context, movieID int) ([]MovieFile, error) {
	var out []MovieFile
	err := r.c.do(ctx, "GET", fmt.Sprintf("/api/v3/moviefile?movieId=%d", movieID), nil, &out)
	return out, err
}

// DeleteMovieFiles deletes movie files in bulk. An empty ids slice is a no-op.
func (r *Radarr) DeleteMovieFiles(ctx context.Context, ids []int) error {
	if len(ids) == 0 {
		return nil
	}
	body, err := json.Marshal(struct {
		MovieFileIDs []int `json:"movieFileIds"`
	}{ids})
	if err != nil {
		return err
	}
	return r.c.do(ctx, "DELETE", "/api/v3/moviefile/bulk", body, nil)
}

var _ RadarrAPI = (*Radarr)(nil)
