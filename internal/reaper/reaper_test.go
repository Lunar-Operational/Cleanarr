package reaper

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/lovelyylayna/arr-reaper/internal/arr"
	"github.com/lovelyylayna/arr-reaper/internal/config"
	"github.com/lovelyylayna/arr-reaper/internal/state"
)

var t0 = time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

func TestDecide(t *testing.T) {
	tg := tagIDs{List: map[int]bool{1: true}, Exclude: map[int]bool{2: true}}
	grace := 24 * time.Hour
	base := item{Monitored: false, HasFiles: true}
	with := func(f func(*item)) item { i := base; f(&i); return i }

	tests := []struct {
		name      string
		it        item
		cfg       config.Config
		seen      time.Time
		ok        bool
		wantQ     bool
		reason    Reason
		wantSet   bool
		wantClear bool
	}{
		{"monitored clears state", with(func(i *item) { i.Monitored = true }), config.Config{GracePeriod: grace}, t0.Add(-48 * time.Hour), true, false, ReasonMonitored, false, true},
		{"excluded tag", with(func(i *item) { i.Tags = []int{2, 1} }), config.Config{GracePeriod: grace}, t0.Add(-48 * time.Hour), true, false, ReasonExcludedTag, false, false},
		{"missing list tag", base, config.Config{GracePeriod: grace, RequireListTag: true}, t0.Add(-48 * time.Hour), true, false, ReasonMissingListTag, false, false},
		{"list tag present", with(func(i *item) { i.Tags = []int{1} }), config.Config{GracePeriod: grace, RequireListTag: true}, t0.Add(-48 * time.Hour), true, true, ReasonGracePeriodOver, false, false},
		{"require off ignores list tags", base, config.Config{GracePeriod: grace}, t0.Add(-48 * time.Hour), true, true, ReasonGracePeriodOver, false, false},
		{"no files", with(func(i *item) { i.HasFiles = false }), config.Config{GracePeriod: grace}, t0.Add(-48 * time.Hour), true, false, ReasonNoFiles, false, false},
		{"first seen records", base, config.Config{GracePeriod: grace}, time.Time{}, false, false, ReasonFirstSeen, true, false},
		{"inside grace", base, config.Config{GracePeriod: grace}, t0.Add(-grace + time.Second), true, false, ReasonInGracePeriod, false, false},
		{"exactly grace", base, config.Config{GracePeriod: grace}, t0.Add(-grace), true, true, ReasonGracePeriodOver, false, false},
		{"past grace", base, config.Config{GracePeriod: grace}, t0.Add(-grace - time.Hour), true, true, ReasonGracePeriodOver, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := decide(tc.it, tg, tc.seen, tc.ok, t0, tc.cfg)
			if d.Qualifies != tc.wantQ || d.Reason != tc.reason || d.RecordState != tc.wantSet || d.ClearState != tc.wantClear {
				t.Fatalf("got %+v", d)
			}
		})
	}
}

func TestHumanSize(t *testing.T) {
	cases := map[int64]string{0: "0 B", 1023: "1023 B", 1024: "1.0 KiB", 4509715661: "4.2 GiB"}
	for in, want := range cases {
		if got := humanSize(in); got != want {
			t.Errorf("humanSize(%d)=%q want %q", in, got, want)
		}
	}
}

// ---- fakes ----

type memStore struct {
	m     map[string]time.Time
	saved int
	err   error
}

func newMemStore() *memStore    { return &memStore{m: map[string]time.Time{}} }
func (s *memStore) Load() error { return nil }
func (s *memStore) Get(k string) (time.Time, bool) {
	t, ok := s.m[k]
	return t, ok
}
func (s *memStore) Set(k string, t time.Time) { s.m[k] = t }
func (s *memStore) Delete(k string)           { delete(s.m, k) }
func (s *memStore) Keys() []string {
	var ks []string
	for k := range s.m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
func (s *memStore) Save() error { s.saved++; return s.err }

type fakeSonarr struct {
	series    []arr.Series
	tags      []arr.Tag
	files     map[int][]arr.EpisodeFile
	listErr   error
	panicOn   int
	deleted   [][]int
	deleteErr error
}

func (f *fakeSonarr) ListSeries(context.Context) ([]arr.Series, error) { return f.series, f.listErr }
func (f *fakeSonarr) ListTags(context.Context) ([]arr.Tag, error)      { return f.tags, nil }
func (f *fakeSonarr) ListEpisodeFiles(_ context.Context, id int) ([]arr.EpisodeFile, error) {
	if f.panicOn == id {
		panic("boom")
	}
	return f.files[id], nil
}
func (f *fakeSonarr) DeleteEpisodeFiles(_ context.Context, ids []int) error {
	f.deleted = append(f.deleted, ids)
	return f.deleteErr
}

type fakeRadarr struct {
	movies  []arr.Movie
	tags    []arr.Tag
	files   map[int][]arr.MovieFile
	listErr error
	deleted [][]int
}

func (f *fakeRadarr) ListMovies(context.Context) ([]arr.Movie, error) { return f.movies, f.listErr }
func (f *fakeRadarr) ListTags(context.Context) ([]arr.Tag, error)     { return f.tags, nil }
func (f *fakeRadarr) ListMovieFiles(_ context.Context, id int) ([]arr.MovieFile, error) {
	return f.files[id], nil
}
func (f *fakeRadarr) DeleteMovieFiles(_ context.Context, ids []int) error {
	f.deleted = append(f.deleted, ids)
	return nil
}

func series(id int, monitored bool, eps int, tags ...int) arr.Series {
	return arr.Series{ID: id, Title: "S", Monitored: monitored, Tags: tags, Statistics: arr.SeriesStatistics{EpisodeFileCount: eps}}
}

// seeded returns a store where every given key was first seen long ago.
func seeded(keys ...string) *memStore {
	s := newMemStore()
	for _, k := range keys {
		s.m[k] = t0.Add(-100 * time.Hour)
	}
	return s
}

func cfg(dry bool) config.Config {
	return config.Config{DryRun: dry, GracePeriod: time.Hour, MaxDeletionsPerRun: 10, ExcludeTags: []string{"keep"}}
}

func TestRunOnceDryRun(t *testing.T) {
	sn := &fakeSonarr{series: []arr.Series{series(1, false, 3)}, files: map[int][]arr.EpisodeFile{1: {{ID: 10, Size: 5}, {ID: 11, Size: 6}}}}
	rd := &fakeRadarr{movies: []arr.Movie{{ID: 2, Title: "M", Year: 2000, HasFile: true}}, files: map[int][]arr.MovieFile{2: {{ID: 20, Size: 7}}}}
	st := seeded("sonarr:1", "radarr:2")
	sum, err := New(Options{Config: cfg(true), Sonarr: sn, Radarr: rd, Store: st}).RunOnce(context.Background(), t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(sn.deleted)+len(rd.deleted) != 0 || sum.FilesDeleted != 0 || sum.BytesFreed != 0 {
		t.Fatalf("dry run deleted: %+v %+v %+v", sn.deleted, rd.deleted, sum)
	}
	if sum.Qualifying != 2 || sum.Scanned != 2 || !sum.DryRun || st.saved != 1 {
		t.Fatalf("summary %+v saved=%d", sum, st.saved)
	}
}

func TestRunOnceLive(t *testing.T) {
	sn := &fakeSonarr{
		tags:   []arr.Tag{{ID: 5, Label: "Keep"}},
		series: []arr.Series{series(1, false, 3), series(2, false, 1, 5), series(3, true, 1)},
		files:  map[int][]arr.EpisodeFile{1: {{ID: 10, Size: 5}, {ID: 11, Size: 6}}},
	}
	rd := &fakeRadarr{movies: []arr.Movie{{ID: 2, Title: "M", Year: 2000, HasFile: true}}, files: map[int][]arr.MovieFile{2: {{ID: 20, Size: 7}}}}
	st := seeded("sonarr:1", "radarr:2", "sonarr:3")
	sum, err := New(Options{Config: cfg(false), Sonarr: sn, Radarr: rd, Store: st}).RunOnce(context.Background(), t0)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sn.deleted, [][]int{{10, 11}}) || !reflect.DeepEqual(rd.deleted, [][]int{{20}}) {
		t.Fatalf("deleted: %v %v", sn.deleted, rd.deleted)
	}
	if sum.FilesDeleted != 3 || sum.BytesFreed != 18 || sum.Qualifying != 2 {
		t.Fatalf("summary %+v", sum)
	}
	if _, ok := st.m["sonarr:1"]; ok {
		t.Error("state for deleted item should be removed")
	}
	if _, ok := st.m["sonarr:3"]; ok {
		t.Error("state for monitored item should be removed")
	}
}

func TestRunOnceCap(t *testing.T) {
	c := cfg(false)
	c.MaxDeletionsPerRun = 1
	sn := &fakeSonarr{series: []arr.Series{series(1, false, 1), series(2, false, 1)},
		files: map[int][]arr.EpisodeFile{1: {{ID: 1}}, 2: {{ID: 2}}}}
	st := seeded("sonarr:1", "sonarr:2")
	sum, err := New(Options{Config: c, Sonarr: sn, Store: st}).RunOnce(context.Background(), t0)
	if err == nil || !errors.Is(err, ErrCapExceeded) || !sum.Aborted || len(sn.deleted) != 0 || st.saved != 1 {
		t.Fatalf("err=%v sum=%+v deleted=%v saved=%d", err, sum, sn.deleted, st.saved)
	}
}

func TestRunOnceOneAppFails(t *testing.T) {
	sn := &fakeSonarr{listErr: errors.New("down")}
	rd := &fakeRadarr{movies: []arr.Movie{{ID: 2, HasFile: true}}, files: map[int][]arr.MovieFile{2: {{ID: 20}}}}
	st := seeded("radarr:2", "sonarr:9")
	sum, err := New(Options{Config: cfg(false), Sonarr: sn, Radarr: rd, Store: st}).RunOnce(context.Background(), t0)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Errors != 1 || len(rd.deleted) != 1 {
		t.Fatalf("%+v %v", sum, rd.deleted)
	}
	if _, ok := st.m["sonarr:9"]; !ok {
		t.Error("sonarr state must not be pruned when its list failed")
	}
}

func TestRunOncePanicIsolated(t *testing.T) {
	sn := &fakeSonarr{panicOn: 1, series: []arr.Series{series(1, false, 1), series(2, false, 1)},
		files: map[int][]arr.EpisodeFile{2: {{ID: 22}}}}
	st := seeded("sonarr:1", "sonarr:2")
	sum, err := New(Options{Config: cfg(false), Sonarr: sn, Store: st}).RunOnce(context.Background(), t0)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Errors != 1 || !reflect.DeepEqual(sn.deleted, [][]int{{22}}) {
		t.Fatalf("%+v %v", sum, sn.deleted)
	}
}

func TestRunOnceFirstSeenAndNilApps(t *testing.T) {
	rd := &fakeRadarr{movies: []arr.Movie{{ID: 2, HasFile: true}}}
	st := newMemStore()
	sum, err := New(Options{Config: cfg(false), Radarr: rd, Store: st}).RunOnce(context.Background(), t0)
	if err != nil || sum.Qualifying != 0 || len(rd.deleted) != 0 {
		t.Fatalf("%v %+v", err, sum)
	}
	if got, ok := st.m[state.RadarrKey(2)]; !ok || !got.Equal(t0) {
		t.Fatalf("state not recorded: %v", st.m)
	}
	// both nil
	if _, err := New(Options{Config: cfg(false), Store: newMemStore()}).RunOnce(context.Background(), t0); err != nil {
		t.Fatal(err)
	}
}

func TestRunOnceRequireListTagUnresolved(t *testing.T) {
	c := cfg(false)
	c.RequireListTag = true
	c.ListTags = []string{"reap"}
	sn := &fakeSonarr{series: []arr.Series{series(1, false, 1)}, files: map[int][]arr.EpisodeFile{1: {{ID: 1}}}}
	sum, err := New(Options{Config: c, Sonarr: sn, Store: seeded("sonarr:1")}).RunOnce(context.Background(), t0)
	if err != nil || sum.Qualifying != 0 || len(sn.deleted) != 0 {
		t.Fatalf("%v %+v", err, sum)
	}
}
