package rank

import (
	"math"
	"time"

	"github.com/makesikann/prestar/internal/store"
)

// InitialVelocity computes age-based star velocity (stars / max(age_days, 1.0)) on first discovery.
func InitialVelocity(stars int, repoCreatedAt, now time.Time) (float64, string) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	ageDays := now.Sub(repoCreatedAt).Hours() / 24.0
	if ageDays < 1.0 {
		ageDays = 1.0
	}
	vel := math.Max(0, float64(stars)/ageDays)
	return round2(vel), store.VelocitySourceAge
}

// CalculateVelocity computes true delta velocity (Δstars / Δdays) when a snapshot at least 3 hours old
// exists; otherwise it falls back to InitialVelocity.
func CalculateVelocity(currentStars int, repoCreatedAt, now time.Time, snapshots []store.Snapshot) (float64, string) {
	if now.IsZero() {
		now = time.Now().UTC()
	}

	const minSpan = 3 * time.Hour
	const window = 14 * 24 * time.Hour

	var bestInWindow *store.Snapshot
	var latestQualifying *store.Snapshot

	for i := range snapshots {
		s := &snapshots[i]
		age := now.Sub(s.RecordedAt)
		if age < minSpan {
			continue
		}
		if latestQualifying == nil || s.RecordedAt.After(latestQualifying.RecordedAt) {
			latestQualifying = s
		}
		if age <= window {
			if bestInWindow == nil || s.RecordedAt.Before(bestInWindow.RecordedAt) {
				bestInWindow = s
			}
		}
	}

	base := bestInWindow
	if base == nil {
		base = latestQualifying
	}
	if base == nil {
		return InitialVelocity(currentStars, repoCreatedAt, now)
	}

	days := now.Sub(base.RecordedAt).Hours() / 24.0
	if days <= 0 {
		return InitialVelocity(currentStars, repoCreatedAt, now)
	}
	vel := math.Max(0, float64(currentStars-base.Stars)/days)
	return round2(vel), store.VelocitySourceSnapshot
}

// ComputeRank returns the composite Prestar Rank score balancing LLM quality and star velocity.
func ComputeRank(llmScore int, velocityPerDay float64) float64 {
	return store.ComputeRankScore(llmScore, velocityPerDay)
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
