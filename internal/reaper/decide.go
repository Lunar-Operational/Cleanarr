package reaper

import (
	"fmt"
	"time"

	"github.com/lovelyylayna/arr-reaper/internal/config"
)

// Reason explains a Decision.
type Reason string

const (
	ReasonMonitored       Reason = "monitored"
	ReasonExcludedTag     Reason = "excluded_tag"
	ReasonMissingListTag  Reason = "missing_list_tag"
	ReasonNoFiles         Reason = "no_files"
	ReasonFirstSeen       Reason = "first_seen"
	ReasonInGracePeriod   Reason = "in_grace_period"
	ReasonGracePeriodOver Reason = "grace_period_over"
)

// item is the app-independent view of a series or movie.
type item struct {
	Monitored bool
	Tags      []int
	HasFiles  bool
}

// tagIDs holds the resolved tag IDs for one app.
type tagIDs struct {
	List    map[int]bool
	Exclude map[int]bool
}

// Decision is the outcome of evaluating one item.
type Decision struct {
	Qualifies   bool
	Reason      Reason
	RecordState bool // caller should Store.Set(key, now)
	ClearState  bool // caller should Store.Delete(key)
}

func (d Decision) String() string { return fmt.Sprintf("%s (qualifies=%t)", d.Reason, d.Qualifies) }

// decide is a pure function applying the reaping rules to one item.
// firstSeen/ok come from the state store.
func decide(it item, tg tagIDs, firstSeen time.Time, ok bool, now time.Time, cfg config.Config) Decision {
	if it.Monitored {
		return Decision{Reason: ReasonMonitored, ClearState: true}
	}
	hasList := false
	for _, t := range it.Tags {
		if tg.Exclude[t] {
			return Decision{Reason: ReasonExcludedTag}
		}
		if tg.List[t] {
			hasList = true
		}
	}
	if cfg.RequireListTag && !hasList {
		return Decision{Reason: ReasonMissingListTag}
	}
	if !it.HasFiles {
		return Decision{Reason: ReasonNoFiles}
	}
	if !ok {
		return Decision{Reason: ReasonFirstSeen, RecordState: true}
	}
	if now.Sub(firstSeen) < cfg.GracePeriod {
		return Decision{Reason: ReasonInGracePeriod}
	}
	return Decision{Qualifies: true, Reason: ReasonGracePeriodOver}
}

// humanSize formats bytes using binary units.
func humanSize(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit && exp < 5; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}
