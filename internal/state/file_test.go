package state

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestMissingFile(t *testing.T) {
	s := NewFileStore(filepath.Join(t.TempDir(), "s.json"))
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	if len(s.Keys()) != 0 {
		t.Fatal("expected empty")
	}
}

func TestRoundtripAndDelete(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.json")
	s := NewFileStore(p)
	t1 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s.Set(SonarrKey(12), t1)
	s.Set(RadarrKey(3), t1.Add(time.Hour))
	s.Set("sonarr:1", t1)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	s2 := NewFileStore(p)
	s2.Set("junk", t1) // Load must replace
	if err := s2.Load(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"radarr:3", "sonarr:1", "sonarr:12"}; !reflect.DeepEqual(s2.Keys(), want) {
		t.Fatalf("keys %v", s2.Keys())
	}
	if got, ok := s2.Get("sonarr:12"); !ok || !got.Equal(t1) {
		t.Fatalf("get %v %v", got, ok)
	}
	s2.Delete("sonarr:12")
	if _, ok := s2.Get("sonarr:12"); ok {
		t.Fatal("not deleted")
	}
	if err := s2.Save(); err != nil {
		t.Fatal(err)
	}
	s3 := NewFileStore(p)
	if err := s3.Load(); err != nil || len(s3.Keys()) != 2 {
		t.Fatalf("%v %v", err, s3.Keys())
	}
	b, _ := os.ReadFile(p)
	if !contains(string(b), `"version": 1`) || !contains(string(b), "2026-01-02T03:04:05Z") {
		t.Fatalf("format: %s", b)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestCorrupt(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.json")
	if err := os.WriteFile(p, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := NewFileStore(p).Load(); err == nil {
		t.Fatal("expected error")
	}
}

func TestNoStrayTempFilesAndCreatesDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	s := NewFileStore(filepath.Join(dir, "s.json"))
	s.Set("x", time.Now())
	for i := 0; i < 3; i++ {
		if err := s.Save(); err != nil {
			t.Fatal(err)
		}
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 1 || ents[0].Name() != "s.json" {
		t.Fatalf("unexpected files: %v", ents)
	}
}

func TestHeartbeat(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "heartbeat")
	now := time.Now()
	if err := WriteHeartbeat(p, now); err != nil {
		t.Fatal(err)
	}
	got, err := ReadHeartbeat(p)
	if err != nil || !got.Equal(now) {
		t.Fatalf("%v %v %v", got, now, err)
	}
	if _, err := ReadHeartbeat(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected error")
	}
}
