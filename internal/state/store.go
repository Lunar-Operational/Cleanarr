// Package state persists when each item was first seen unmonitored.
package state

import "time"

// Key formats: "sonarr:<seriesId>" and "radarr:<movieId>".
func SonarrKey(seriesID int) string { return "sonarr:" + itoa(seriesID) }
func RadarrKey(movieID int) string  { return "radarr:" + itoa(movieID) }

// Store maps item keys to the time they were first seen unmonitored.
// Implementations are not required to be safe for concurrent use; the
// scheduler never runs two cycles at once.
type Store interface {
	// Load reads state from disk. A missing file is not an error (empty state).
	Load() error
	// Get returns the first-seen-unmonitored time for key.
	Get(key string) (time.Time, bool)
	// Set records t for key.
	Set(key string, t time.Time)
	// Delete removes key.
	Delete(key string)
	// Keys returns all keys currently stored.
	Keys() []string
	// Save writes state atomically (temp file in same dir + rename).
	Save() error
}
