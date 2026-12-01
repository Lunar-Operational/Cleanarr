package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const minInterval = time.Minute

// Load parses configuration from the process environment.
// Unlike LoadFrom, it distinguishes an unset variable from one set to the
// empty string (relevant for EXCLUDE_TAGS).
func Load() (Config, error) { return LoadFromLookup(os.LookupEnv) }

// LoadFrom parses configuration using getenv (testable). Applies defaults and
// validates. Since getenv cannot distinguish unset from empty, an empty
// EXCLUDE_TAGS is treated as unset and yields the default ["keep"]. Use
// LoadFromLookup (or Load) to be able to disable exclude tags with EXCLUDE_TAGS="".
func LoadFrom(getenv func(string) string) (Config, error) {
	return LoadFromLookup(func(k string) (string, bool) {
		v := getenv(k)
		return v, v != ""
	})
}

// LoadFromLookup is like LoadFrom but with a lookup function that reports
// whether a variable is set. EXCLUDE_TAGS set to an empty string means
// "no exclude tags".
func LoadFromLookup(lookup func(string) (string, bool)) (Config, error) {
	var errs []error
	get := func(k string) string {
		v, _ := lookup(k)
		return strings.TrimSpace(v)
	}
	bad := func(k string, err error) { errs = append(errs, fmt.Errorf("%s: %w", k, err)) }

	c := Config{
		Interval:           2 * time.Hour,
		RunOnStart:         true,
		DryRun:             true,
		GracePeriod:        24 * time.Hour,
		ExcludeTags:        []string{"keep"},
		StateFile:          "/data/state.json",
		MaxDeletionsPerRun: 50,
		LogLevel:           "info",
		LogFormat:          "text",
		HTTPTimeout:        30 * time.Second,
	}

	parseApp := func(urlKey, keyKey string) App {
		u, k := get(urlKey), get(keyKey)
		if u != "" {
			nu, err := normalizeURL(u)
			if err != nil {
				bad(urlKey, err)
			} else {
				u = nu
			}
		}
		return App{URL: u, APIKey: k}
	}
	c.Sonarr = parseApp("SONARR_URL", "SONARR_API_KEY")
	c.Radarr = parseApp("RADARR_URL", "RADARR_API_KEY")

	dur := func(k string, dst *time.Duration, ok func(time.Duration) error) {
		v := get(k)
		if v == "" {
			return
		}
		d, err := time.ParseDuration(v)
		if err == nil {
			err = ok(d)
		}
		if err != nil {
			bad(k, err)
			return
		}
		*dst = d
	}
	boolean := func(k string, dst *bool) {
		v := get(k)
		if v == "" {
			return
		}
		b, err := strconv.ParseBool(v)
		if err != nil {
			bad(k, fmt.Errorf("invalid boolean %q", v))
			return
		}
		*dst = b
	}

	dur("INTERVAL", &c.Interval, func(d time.Duration) error {
		if d < minInterval {
			return fmt.Errorf("must be at least %s, got %s", minInterval, d)
		}
		return nil
	})
	boolean("RUN_ON_START", &c.RunOnStart)
	boolean("DRY_RUN", &c.DryRun)
	dur("GRACE_PERIOD", &c.GracePeriod, func(d time.Duration) error {
		if d < 0 {
			return errors.New("must be >= 0")
		}
		return nil
	})
	boolean("REQUIRE_LIST_TAG", &c.RequireListTag)
	c.ListTags = splitLabels(get("LIST_TAGS"))
	if v, set := lookup("EXCLUDE_TAGS"); set {
		c.ExcludeTags = splitLabels(v)
	}
	if c.RequireListTag && len(c.ListTags) == 0 {
		bad("LIST_TAGS", errors.New("must be non-empty when REQUIRE_LIST_TAG=true"))
	}

	if v := get("STATE_FILE"); v != "" {
		c.StateFile = v
	}
	if v := get("HEARTBEAT_FILE"); v != "" {
		c.HeartbeatFile = v
	} else {
		c.HeartbeatFile = filepath.Join(filepath.Dir(c.StateFile), "heartbeat")
	}

	if v := get("MAX_DELETIONS_PER_RUN"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			bad("MAX_DELETIONS_PER_RUN", fmt.Errorf("must be an integer >= 0, got %q", v))
		} else {
			c.MaxDeletionsPerRun = n
		}
	}

	if v := strings.ToLower(get("LOG_LEVEL")); v != "" {
		switch v {
		case "debug", "info", "warn", "error":
			c.LogLevel = v
		default:
			bad("LOG_LEVEL", fmt.Errorf("must be debug, info, warn or error, got %q", v))
		}
	}
	if v := strings.ToLower(get("LOG_FORMAT")); v != "" {
		switch v {
		case "text", "json":
			c.LogFormat = v
		default:
			bad("LOG_FORMAT", fmt.Errorf("must be text or json, got %q", v))
		}
	}
	dur("HTTP_TIMEOUT", &c.HTTPTimeout, func(d time.Duration) error {
		if d <= 0 {
			return errors.New("must be > 0")
		}
		return nil
	})

	if !c.Sonarr.Enabled() && !c.Radarr.Enabled() {
		errs = append(errs, errors.New("at least one of Sonarr or Radarr must be configured (set SONARR_URL+SONARR_API_KEY and/or RADARR_URL+RADARR_API_KEY)"))
	}

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return c, nil
}

func normalizeURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid URL %q: %v", raw, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("must be an http(s) URL with a host, got %q", raw)
	}
	return strings.TrimRight(raw, "/"), nil
}

// splitLabels splits a comma-separated list, trimming, lower-casing,
// dropping empties and de-duplicating while preserving order.
func splitLabels(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range strings.Split(s, ",") {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func redactKey(k string) string {
	if k == "" {
		return ""
	}
	return "***"
}

// LogValue implements slog.LogValuer; API keys are never included.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("sonarr_url", c.Sonarr.URL),
		slog.String("sonarr_api_key", redactKey(c.Sonarr.APIKey)),
		slog.String("radarr_url", c.Radarr.URL),
		slog.String("radarr_api_key", redactKey(c.Radarr.APIKey)),
		slog.Duration("interval", c.Interval),
		slog.Bool("run_on_start", c.RunOnStart),
		slog.Bool("dry_run", c.DryRun),
		slog.Duration("grace_period", c.GracePeriod),
		slog.Bool("require_list_tag", c.RequireListTag),
		slog.Any("list_tags", c.ListTags),
		slog.Any("exclude_tags", c.ExcludeTags),
		slog.String("state_file", c.StateFile),
		slog.String("heartbeat_file", c.HeartbeatFile),
		slog.Int("max_deletions_per_run", c.MaxDeletionsPerRun),
		slog.String("log_level", c.LogLevel),
		slog.String("log_format", c.LogFormat),
		slog.Duration("http_timeout", c.HTTPTimeout),
	)
}

// Redacted returns a human-readable one-line rendering without API keys.
func (c Config) Redacted() string {
	return fmt.Sprintf("sonarr=%q radarr=%q interval=%s run_on_start=%t dry_run=%t grace_period=%s require_list_tag=%t list_tags=%v exclude_tags=%v state_file=%q heartbeat_file=%q max_deletions_per_run=%d log_level=%s log_format=%s http_timeout=%s",
		c.Sonarr.URL, c.Radarr.URL, c.Interval, c.RunOnStart, c.DryRun, c.GracePeriod, c.RequireListTag, c.ListTags, c.ExcludeTags, c.StateFile, c.HeartbeatFile, c.MaxDeletionsPerRun, c.LogLevel, c.LogFormat, c.HTTPTimeout)
}
