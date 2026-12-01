package config

import (
	"bytes"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func base(extra map[string]string) map[string]string {
	m := map[string]string{"SONARR_URL": "http://sonarr:8989", "SONARR_API_KEY": "secretkey1"}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestDefaults(t *testing.T) {
	c, err := LoadFrom(env(base(nil)))
	if err != nil {
		t.Fatal(err)
	}
	if c.Interval != 2*time.Hour || !c.RunOnStart || !c.DryRun || c.GracePeriod != 24*time.Hour ||
		c.RequireListTag || len(c.ListTags) != 0 || !reflect.DeepEqual(c.ExcludeTags, []string{"keep"}) ||
		c.StateFile != "/data/state.json" || c.MaxDeletionsPerRun != 50 ||
		c.LogLevel != "info" || c.LogFormat != "text" || c.HTTPTimeout != 30*time.Second {
		t.Fatalf("bad defaults: %+v", c)
	}
	if want := filepath.Join(filepath.Dir("/data/state.json"), "heartbeat"); c.HeartbeatFile != want {
		t.Fatalf("heartbeat %q want %q", c.HeartbeatFile, want)
	}
	if !c.Sonarr.Enabled() || c.Radarr.Enabled() {
		t.Fatal("enabled flags wrong")
	}
}

func TestOverrides(t *testing.T) {
	c, err := LoadFrom(env(base(map[string]string{
		"RADARR_URL": "https://radarr.example/", "RADARR_API_KEY": "k2",
		"INTERVAL": "30m", "RUN_ON_START": "false", "DRY_RUN": "false", "GRACE_PERIOD": "0s",
		"REQUIRE_LIST_TAG": "true", "LIST_TAGS": " Reap, reap ,,Other",
		"EXCLUDE_TAGS": "Keep, Pin", "STATE_FILE": "/x/s.json", "MAX_DELETIONS_PER_RUN": "0",
		"LOG_LEVEL": "DEBUG", "LOG_FORMAT": "JSON", "HTTP_TIMEOUT": "5s",
	})))
	if err != nil {
		t.Fatal(err)
	}
	if c.Radarr.URL != "https://radarr.example" || c.Interval != 30*time.Minute || c.RunOnStart || c.DryRun ||
		c.GracePeriod != 0 || !c.RequireListTag || !reflect.DeepEqual(c.ListTags, []string{"reap", "other"}) ||
		!reflect.DeepEqual(c.ExcludeTags, []string{"keep", "pin"}) || c.MaxDeletionsPerRun != 0 ||
		c.LogLevel != "debug" || c.LogFormat != "json" || c.HTTPTimeout != 5*time.Second {
		t.Fatalf("bad: %+v", c)
	}
	if c.HeartbeatFile != filepath.Join("/x", "heartbeat") {
		t.Fatalf("heartbeat %q", c.HeartbeatFile)
	}
	c, err = LoadFrom(env(base(map[string]string{"HEARTBEAT_FILE": "/hb"})))
	if err != nil || c.HeartbeatFile != "/hb" {
		t.Fatalf("%v %q", err, c.HeartbeatFile)
	}
}

func TestInvalid(t *testing.T) {
	cases := map[string]map[string]string{
		"INTERVAL":              {"INTERVAL": "abc"},
		"INTERVAL ":             {"INTERVAL": "0s"},
		"INTERVAL  ":            {"INTERVAL": "10s"},
		"RUN_ON_START":          {"RUN_ON_START": "maybe"},
		"DRY_RUN":               {"DRY_RUN": "x"},
		"GRACE_PERIOD":          {"GRACE_PERIOD": "-1h"},
		"REQUIRE_LIST_TAG":      {"REQUIRE_LIST_TAG": "zzz"},
		"LIST_TAGS":             {"REQUIRE_LIST_TAG": "true"},
		"MAX_DELETIONS_PER_RUN": {"MAX_DELETIONS_PER_RUN": "-1"},
		"LOG_LEVEL":             {"LOG_LEVEL": "loud"},
		"LOG_FORMAT":            {"LOG_FORMAT": "xml"},
		"HTTP_TIMEOUT":          {"HTTP_TIMEOUT": "0s"},
		"SONARR_URL":            {"SONARR_URL": "ftp://x"},
		"RADARR_URL":            {"RADARR_URL": "radarr:7878"},
	}
	for name, extra := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := LoadFrom(env(base(extra)))
			if err == nil {
				t.Fatal("expected error")
			}
			if v := strings.TrimSpace(name); !strings.Contains(err.Error(), v) {
				t.Fatalf("error %q does not name %s", err, v)
			}
		})
	}
	t.Run("MAX_DELETIONS_PER_RUN nan", func(t *testing.T) {
		if _, err := LoadFrom(env(base(map[string]string{"MAX_DELETIONS_PER_RUN": "x"}))); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestJoinsAllErrors(t *testing.T) {
	_, err := LoadFrom(env(base(map[string]string{"INTERVAL": "x", "LOG_LEVEL": "y"})))
	if err == nil || !strings.Contains(err.Error(), "INTERVAL") || !strings.Contains(err.Error(), "LOG_LEVEL") {
		t.Fatalf("got %v", err)
	}
}

func TestNoApps(t *testing.T) {
	for _, m := range []map[string]string{{}, {"SONARR_URL": "http://x"}, {"RADARR_API_KEY": "k"}} {
		_, err := LoadFrom(env(m))
		if err == nil || !strings.Contains(err.Error(), "at least one of Sonarr or Radarr") {
			t.Fatalf("got %v", err)
		}
	}
}

func TestURLTrailingSlashAndWhitespace(t *testing.T) {
	c, err := LoadFrom(env(map[string]string{"SONARR_URL": " http://s:8989/ ", "SONARR_API_KEY": " k "}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Sonarr.URL != "http://s:8989" || c.Sonarr.APIKey != "k" {
		t.Fatalf("%+v", c.Sonarr)
	}
}

func TestExcludeTagsEmptySemantics(t *testing.T) {
	// LoadFrom: empty is indistinguishable from unset -> default.
	c, err := LoadFrom(env(base(map[string]string{"EXCLUDE_TAGS": ""})))
	if err != nil || !reflect.DeepEqual(c.ExcludeTags, []string{"keep"}) {
		t.Fatalf("%v %v", err, c.ExcludeTags)
	}
	look := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	c, err = LoadFromLookup(look(base(map[string]string{"EXCLUDE_TAGS": ""})))
	if err != nil || len(c.ExcludeTags) != 0 {
		t.Fatalf("%v %v", err, c.ExcludeTags)
	}
	c, err = LoadFromLookup(look(base(nil)))
	if err != nil || !reflect.DeepEqual(c.ExcludeTags, []string{"keep"}) {
		t.Fatalf("%v %v", err, c.ExcludeTags)
	}
}

func TestRedactedHidesKeys(t *testing.T) {
	c, err := LoadFrom(env(base(map[string]string{"RADARR_URL": "http://r", "RADARR_API_KEY": "radarrsecret"})))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	slog.New(slog.NewTextHandler(&buf, nil)).Info("cfg", "config", c)
	for _, s := range []string{c.Redacted(), buf.String()} {
		if strings.Contains(s, "secretkey1") || strings.Contains(s, "radarrsecret") {
			t.Fatalf("leaked key: %s", s)
		}
	}
	if !strings.Contains(buf.String(), "sonarr_url=http://sonarr:8989") {
		t.Fatalf("log: %s", buf.String())
	}
}
