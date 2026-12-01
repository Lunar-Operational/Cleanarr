package reaper

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/lovelyylayna/arr-reaper/internal/arr"
	"github.com/lovelyylayna/arr-reaper/internal/config"
	"github.com/lovelyylayna/arr-reaper/internal/state"
)

// Options wires a Reaper. Sonarr/Radarr are nil (untyped nil) when disabled.
type Options struct {
	Config config.Config
	Sonarr arr.SonarrAPI
	Radarr arr.RadarrAPI
	Store  state.Store
	Logger *slog.Logger
}

// Reaper implements Runner.
type Reaper struct {
	cfg    config.Config
	sonarr arr.SonarrAPI
	radarr arr.RadarrAPI
	store  state.Store
	log    *slog.Logger
}

// New builds a Reaper.
func New(opts Options) *Reaper {
	l := opts.Logger
	if l == nil {
		l = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Reaper{cfg: opts.Config, sonarr: opts.Sonarr, radarr: opts.Radarr, store: opts.Store, log: l}
}

// candidate is an item that qualified for deletion this cycle.
type candidate struct {
	app   string // "sonarr" or "radarr"
	id    int
	title string
	key   string
}

// ErrCapExceeded is returned (wrapped) when MAX_DELETIONS_PER_RUN is exceeded.
var ErrCapExceeded = errors.New("max deletions per run exceeded")

// RunOnce runs one full cycle.
func (r *Reaper) RunOnce(ctx context.Context, now time.Time) (Summary, error) {
	start := time.Now()
	sum := Summary{DryRun: r.cfg.DryRun}
	if err := r.store.Load(); err != nil {
		return sum, fmt.Errorf("load state: %w", err)
	}

	// Phase 1: evaluate.
	var cands []candidate
	if r.sonarr != nil {
		cands = append(cands, r.evalSonarr(ctx, now, &sum)...)
	}
	if r.radarr != nil {
		cands = append(cands, r.evalRadarr(ctx, now, &sum)...)
	}
	sum.Qualifying = len(cands)

	var cycleErr error
	// Phase 2: cap.
	if max := r.cfg.MaxDeletionsPerRun; max > 0 && len(cands) > max {
		sum.Aborted = true
		r.log.Error("qualifying items exceed MAX_DELETIONS_PER_RUN; aborting, nothing deleted",
			"qualifying", len(cands), "max_deletions_per_run", max)
		cycleErr = fmt.Errorf("%w: %d qualifying > cap %d", ErrCapExceeded, len(cands), max)
	} else {
		// Phase 3: act.
		for _, c := range cands {
			if ctx.Err() != nil {
				r.log.Warn("context cancelled; stopping before remaining items", "err", ctx.Err())
				break
			}
			r.act(ctx, c, &sum)
		}
	}

	if err := r.store.Save(); err != nil {
		if cycleErr == nil {
			cycleErr = fmt.Errorf("save state: %w", err)
		} else {
			cycleErr = errors.Join(cycleErr, fmt.Errorf("save state: %w", err))
		}
	}

	r.log.Info("cycle complete",
		"scanned", sum.Scanned, "qualifying", sum.Qualifying,
		"files_deleted", sum.FilesDeleted, "bytes_freed", sum.BytesFreed,
		"errors", sum.Errors, "dry_run", sum.DryRun, "aborted", sum.Aborted,
		"duration", time.Since(start))
	return sum, cycleErr
}

// resolveTags maps configured labels to IDs for one app.
func (r *Reaper) resolveTags(app string, tags []arr.Tag) tagIDs {
	byLabel := make(map[string]int, len(tags))
	for _, t := range tags {
		byLabel[strings.ToLower(strings.TrimSpace(t.Label))] = t.ID
	}
	resolve := func(kind string, labels []string) map[int]bool {
		out := map[int]bool{}
		for _, l := range labels {
			if id, ok := byLabel[strings.ToLower(strings.TrimSpace(l))]; ok {
				out[id] = true
			} else {
				r.log.Warn("configured tag not found in app", "app", app, "kind", kind, "tag", l)
			}
		}
		return out
	}
	tg := tagIDs{List: resolve("list", r.cfg.ListTags), Exclude: resolve("exclude", r.cfg.ExcludeTags)}
	if r.cfg.RequireListTag && len(tg.List) == 0 {
		r.log.Warn("REQUIRE_LIST_TAG is set but no LIST_TAGS resolved; no item will qualify", "app", app)
	}
	return tg
}

// evaluate applies decide to one item with panic recovery and state updates.
func (r *Reaper) evaluate(app string, id int, title string, it item, tg tagIDs, key string, now time.Time, sum *Summary) (q bool) {
	defer func() {
		if p := recover(); p != nil {
			r.log.Error("panic while evaluating item", "app", app, "id", id, "title", title, "panic", p)
			sum.Errors++
			q = false
		}
	}()
	sum.Scanned++
	first, ok := r.store.Get(key)
	d := decide(it, tg, first, ok, now, r.cfg)
	r.log.Debug("evaluated", "app", app, "id", id, "title", title, "reason", string(d.Reason), "qualifies", d.Qualifies)
	if d.ClearState {
		r.store.Delete(key)
	}
	if d.RecordState {
		r.store.Set(key, now)
	}
	return d.Qualifies
}

func (r *Reaper) prune(app string, present map[string]bool) {
	prefix := app + ":"
	for _, k := range r.store.Keys() {
		if strings.HasPrefix(k, prefix) && !present[k] {
			r.log.Debug("pruning state for removed item", "key", k)
			r.store.Delete(k)
		}
	}
}

func (r *Reaper) evalSonarr(ctx context.Context, now time.Time, sum *Summary) []candidate {
	tags, err := r.sonarr.ListTags(ctx)
	if err != nil {
		r.log.Error("sonarr: list tags failed", "err", err)
		sum.Errors++
		return nil
	}
	series, err := r.sonarr.ListSeries(ctx)
	if err != nil {
		r.log.Error("sonarr: list series failed", "err", err)
		sum.Errors++
		return nil
	}
	tg := r.resolveTags("sonarr", tags)
	var out []candidate
	present := map[string]bool{}
	for _, s := range series {
		key := state.SonarrKey(s.ID)
		present[key] = true
		it := item{Monitored: s.Monitored, Tags: s.Tags, HasFiles: s.Statistics.EpisodeFileCount > 0}
		if r.evaluate("sonarr", s.ID, s.Title, it, tg, key, now, sum) {
			out = append(out, candidate{app: "sonarr", id: s.ID, title: s.Title, key: key})
		}
	}
	r.prune("sonarr", present)
	return out
}

func (r *Reaper) evalRadarr(ctx context.Context, now time.Time, sum *Summary) []candidate {
	tags, err := r.radarr.ListTags(ctx)
	if err != nil {
		r.log.Error("radarr: list tags failed", "err", err)
		sum.Errors++
		return nil
	}
	movies, err := r.radarr.ListMovies(ctx)
	if err != nil {
		r.log.Error("radarr: list movies failed", "err", err)
		sum.Errors++
		return nil
	}
	tg := r.resolveTags("radarr", tags)
	var out []candidate
	present := map[string]bool{}
	for _, m := range movies {
		key := state.RadarrKey(m.ID)
		present[key] = true
		it := item{Monitored: m.Monitored, Tags: m.Tags, HasFiles: m.HasFile}
		if r.evaluate("radarr", m.ID, movieTitle(m.Title, m.Year), it, tg, key, now, sum) {
			out = append(out, candidate{app: "radarr", id: m.ID, title: movieTitle(m.Title, m.Year), key: key})
		}
	}
	r.prune("radarr", present)
	return out
}

func movieTitle(title string, year int) string {
	if year == 0 {
		return title
	}
	return title + " (" + strconv.Itoa(year) + ")"
}

// act handles one qualifying item (dry-run log or live delete), panic-safe.
func (r *Reaper) act(ctx context.Context, c candidate, sum *Summary) {
	defer func() {
		if p := recover(); p != nil {
			r.log.Error("panic while acting on item", "app", c.app, "id", c.id, "title", c.title, "panic", p)
			sum.Errors++
		}
	}()

	var ids []int
	var size int64
	if c.app == "sonarr" {
		files, err := r.sonarr.ListEpisodeFiles(ctx, c.id)
		if err != nil {
			r.log.Error("sonarr: list episode files failed", "id", c.id, "title", c.title, "err", err)
			sum.Errors++
			return
		}
		for _, f := range files {
			ids = append(ids, f.ID)
			size += f.Size
		}
	} else {
		files, err := r.radarr.ListMovieFiles(ctx, c.id)
		if err != nil {
			r.log.Error("radarr: list movie files failed", "id", c.id, "title", c.title, "err", err)
			sum.Errors++
			return
		}
		for _, f := range files {
			ids = append(ids, f.ID)
			size += f.Size
		}
	}
	if len(ids) == 0 {
		r.log.Debug("no files to delete", "app", c.app, "id", c.id, "title", c.title)
		return
	}

	attrs := []any{"app", c.app, "id", c.id, "title", c.title,
		"files", len(ids), "bytes", size, "size", humanSize(size)}
	if r.cfg.DryRun {
		r.log.Info("would delete", append(attrs, "dry_run", true)...)
		return
	}

	var err error
	if c.app == "sonarr" {
		err = r.sonarr.DeleteEpisodeFiles(ctx, ids)
	} else {
		err = r.radarr.DeleteMovieFiles(ctx, ids)
	}
	if err != nil {
		r.log.Error("delete failed", append(attrs, "err", err)...)
		sum.Errors++
		return
	}
	sum.FilesDeleted += len(ids)
	sum.BytesFreed += size
	r.store.Delete(c.key)
	r.log.Warn("deleted", append(attrs, "dry_run", false)...)
}

var _ Runner = (*Reaper)(nil)
