// Package config holds the runtime configuration for arr-reaper.
package config

import "time"

// App holds the connection details for one *arr instance.
// An App is considered enabled only when both URL and APIKey are non-empty.
type App struct {
	URL    string // base URL without trailing slash, e.g. http://sonarr:8989
	APIKey string
}

// Enabled reports whether both URL and API key are set.
func (a App) Enabled() bool { return a.URL != "" && a.APIKey != "" }

// Config is the fully parsed and validated configuration.
type Config struct {
	Sonarr App // SONARR_URL, SONARR_API_KEY
	Radarr App // RADARR_URL, RADARR_API_KEY

	Interval    time.Duration // INTERVAL, default 2h
	RunOnStart  bool          // RUN_ON_START, default true
	DryRun      bool          // DRY_RUN, default true
	GracePeriod time.Duration // GRACE_PERIOD, default 24h

	RequireListTag bool     // REQUIRE_LIST_TAG, default false
	ListTags       []string // LIST_TAGS, comma-separated labels, lower-cased and trimmed
	ExcludeTags    []string // EXCLUDE_TAGS, default ["keep"], lower-cased and trimmed

	StateFile          string // STATE_FILE, default /data/state.json
	HeartbeatFile      string // HEARTBEAT_FILE, default: "heartbeat" in the same dir as StateFile
	MaxDeletionsPerRun int    // MAX_DELETIONS_PER_RUN, default 50

	LogLevel  string // LOG_LEVEL: debug|info|warn|error, default info
	LogFormat string // LOG_FORMAT: text|json, default text

	HTTPTimeout time.Duration // HTTP_TIMEOUT, default 30s
}
