// Package arr contains small typed clients for the Sonarr and Radarr v3 APIs.
package arr

import "context"

// Tag is an *arr tag (GET /api/v3/tag).
type Tag struct {
	ID    int    `json:"id"`
	Label string `json:"label"`
}

// SeriesStatistics is the subset of Sonarr series statistics we use.
type SeriesStatistics struct {
	EpisodeFileCount int   `json:"episodeFileCount"`
	SizeOnDisk       int64 `json:"sizeOnDisk"`
}

// Series is the subset of a Sonarr series (GET /api/v3/series) we use.
type Series struct {
	ID         int              `json:"id"`
	Title      string           `json:"title"`
	Monitored  bool             `json:"monitored"`
	Tags       []int            `json:"tags"`
	Statistics SeriesStatistics `json:"statistics"`
}

// Movie is the subset of a Radarr movie (GET /api/v3/movie) we use.
type Movie struct {
	ID         int    `json:"id"`
	Title      string `json:"title"`
	Year       int    `json:"year"`
	TmdbID     int    `json:"tmdbId"`
	Monitored  bool   `json:"monitored"`
	HasFile    bool   `json:"hasFile"`
	Tags       []int  `json:"tags"`
	SizeOnDisk int64  `json:"sizeOnDisk"`
}

// EpisodeFile is the subset of a Sonarr episode file (GET /api/v3/episodefile) we use.
type EpisodeFile struct {
	ID           int    `json:"id"`
	SeriesID     int    `json:"seriesId"`
	RelativePath string `json:"relativePath"`
	Size         int64  `json:"size"`
}

// MovieFile is the subset of a Radarr movie file (GET /api/v3/moviefile) we use.
type MovieFile struct {
	ID           int    `json:"id"`
	MovieID      int    `json:"movieId"`
	RelativePath string `json:"relativePath"`
	Size         int64  `json:"size"`
}

// SonarrAPI is what the reaper needs from Sonarr.
type SonarrAPI interface {
	ListSeries(ctx context.Context) ([]Series, error)
	ListTags(ctx context.Context) ([]Tag, error)
	ListEpisodeFiles(ctx context.Context, seriesID int) ([]EpisodeFile, error)
	// DeleteEpisodeFiles calls DELETE /api/v3/episodefile/bulk {"episodeFileIds":[...]}.
	DeleteEpisodeFiles(ctx context.Context, ids []int) error
}

// RadarrAPI is what the reaper needs from Radarr.
type RadarrAPI interface {
	ListMovies(ctx context.Context) ([]Movie, error)
	ListTags(ctx context.Context) ([]Tag, error)
	ListMovieFiles(ctx context.Context, movieID int) ([]MovieFile, error)
	// DeleteMovieFiles calls DELETE /api/v3/moviefile/bulk {"movieFileIds":[...]}.
	DeleteMovieFiles(ctx context.Context, ids []int) error
}
