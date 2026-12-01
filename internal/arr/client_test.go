package arr

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testTimeout = 5 * time.Second

func newTestSonarr(url string) *Sonarr {
	s := NewSonarr(url+"/", "secret-key", testTimeout, nil)
	s.c.backoff = time.Millisecond
	return s
}

func newTestRadarr(url string) *Radarr {
	r := NewRadarr(url, "secret-key", testTimeout, nil)
	r.c.backoff = time.Millisecond
	return r
}

func TestSonarrListSeriesAndHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v3/series" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Api-Key") != "secret-key" {
			t.Errorf("missing api key")
		}
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("missing accept")
		}
		w.Write([]byte(`[{"id":1,"title":"A","monitored":false,"tags":[2,3],"statistics":{"episodeFileCount":4,"sizeOnDisk":99}}]`))
	}))
	defer srv.Close()
	got, err := newTestSonarr(srv.URL).ListSeries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Statistics.EpisodeFileCount != 4 || got[0].Statistics.SizeOnDisk != 99 || len(got[0].Tags) != 2 {
		t.Fatalf("bad decode: %+v", got)
	}
}

func TestRadarrListMoviesAndTags(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/movie":
			w.Write([]byte(`[{"id":7,"title":"M","year":2000,"tmdbId":5,"monitored":false,"hasFile":true,"tags":[1],"sizeOnDisk":10}]`))
		case "/api/v3/tag":
			w.Write([]byte(`[{"id":1,"label":"keep"}]`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	rd := newTestRadarr(srv.URL)
	m, err := rd.ListMovies(context.Background())
	if err != nil || len(m) != 1 || !m[0].HasFile || m[0].TmdbID != 5 || m[0].SizeOnDisk != 10 {
		t.Fatalf("movies: %+v %v", m, err)
	}
	tags, err := rd.ListTags(context.Background())
	if err != nil || len(tags) != 1 || tags[0].Label != "keep" {
		t.Fatalf("tags: %+v %v", tags, err)
	}
}

func TestListFilesQueryParams(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/episodefile":
			if r.URL.Query().Get("seriesId") != "12" {
				t.Errorf("seriesId: %s", r.URL.RawQuery)
			}
			w.Write([]byte(`[{"id":1,"seriesId":12,"relativePath":"a.mkv","size":5}]`))
		case "/api/v3/moviefile":
			if r.URL.Query().Get("movieId") != "34" {
				t.Errorf("movieId: %s", r.URL.RawQuery)
			}
			w.Write([]byte(`[{"id":2,"movieId":34,"relativePath":"b.mkv","size":6}]`))
		}
	}))
	defer srv.Close()
	ef, err := newTestSonarr(srv.URL).ListEpisodeFiles(context.Background(), 12)
	if err != nil || len(ef) != 1 || ef[0].SeriesID != 12 {
		t.Fatalf("%+v %v", ef, err)
	}
	mf, err := newTestRadarr(srv.URL).ListMovieFiles(context.Background(), 34)
	if err != nil || len(mf) != 1 || mf[0].MovieID != 34 {
		t.Fatalf("%+v %v", mf, err)
	}
}

func TestBulkDelete(t *testing.T) {
	type rec struct{ method, path, body, ct, key string }
	var got rec
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = rec{r.Method, r.URL.Path, string(b), r.Header.Get("Content-Type"), r.Header.Get("X-Api-Key")}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	if err := newTestSonarr(srv.URL).DeleteEpisodeFiles(context.Background(), []int{1, 2}); err != nil {
		t.Fatal(err)
	}
	want := rec{"DELETE", "/api/v3/episodefile/bulk", `{"episodeFileIds":[1,2]}`, "application/json", "secret-key"}
	if got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}
	if err := newTestRadarr(srv.URL).DeleteMovieFiles(context.Background(), []int{3}); err != nil {
		t.Fatal(err)
	}
	want = rec{"DELETE", "/api/v3/moviefile/bulk", `{"movieFileIds":[3]}`, "application/json", "secret-key"}
	if got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestEmptyDeleteIsNoop(t *testing.T) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { atomic.AddInt32(&n, 1) }))
	defer srv.Close()
	if err := newTestSonarr(srv.URL).DeleteEpisodeFiles(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if err := newTestRadarr(srv.URL).DeleteMovieFiles(context.Background(), []int{}); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("expected no requests, got %d", n)
	}
}

func TestRetryOn500ThenSuccess(t *testing.T) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&n, 1) < 3 {
			http.Error(w, "boom", 500)
			return
		}
		w.Write([]byte(`[{"id":1,"label":"x"}]`))
	}))
	defer srv.Close()
	tags, err := newTestSonarr(srv.URL).ListTags(context.Background())
	if err != nil || len(tags) != 1 || n != 3 {
		t.Fatalf("tags=%+v err=%v attempts=%d", tags, err, n)
	}
}

func TestGivesUpAfterThreeAttempts(t *testing.T) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&n, 1)
		http.Error(w, "still broken", 503)
	}))
	defer srv.Close()
	_, err := newTestRadarr(srv.URL).ListTags(context.Background())
	if err == nil || n != 3 {
		t.Fatalf("err=%v attempts=%d", err, n)
	}
	for _, s := range []string{"GET", "/api/v3/tag", "503", "still broken"} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q missing %q", err, s)
		}
	}
	if strings.Contains(err.Error(), "secret-key") {
		t.Errorf("error leaks api key")
	}
}

func TestNoRetryOn4xx(t *testing.T) {
	for _, code := range []int{400, 404} {
		var n int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&n, 1)
			http.Error(w, "nope", code)
		}))
		_, err := newTestSonarr(srv.URL).ListSeries(context.Background())
		srv.Close()
		if err == nil || n != 1 {
			t.Fatalf("code %d: err=%v attempts=%d", code, err, n)
		}
	}
}

func TestRetryOnNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close() // connection refused
	if _, err := newTestSonarr(url).ListTags(context.Background()); err == nil {
		t.Fatal("expected error")
	}
}

func TestContextCancelStopsRetries(t *testing.T) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&n, 1)
		http.Error(w, "boom", 500)
	}))
	defer srv.Close()
	s := newTestSonarr(srv.URL)
	s.c.backoff = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err := s.ListSeries(ctx)
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("err=%v elapsed=%v", err, time.Since(start))
	}
	if n != 1 {
		t.Fatalf("attempts=%d", n)
	}
	// Already-cancelled context: no request at all.
	n = 0
	if _, err := s.ListSeries(ctx); err == nil || n != 0 {
		t.Fatalf("err=%v attempts=%d", err, n)
	}
}
