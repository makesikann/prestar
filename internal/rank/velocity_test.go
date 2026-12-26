package rank

import (
	"testing"
	"time"

	"github.com/makesikann/prestar/internal/store"
)

func TestInitialAndSnapshotVelocity(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	created := now.Add(-10 * 24 * time.Hour)

	vel, src := InitialVelocity(50, created, now)
	if src != store.VelocitySourceAge || vel != 5.0 {
		t.Fatalf("expected (5.0, age), got (%v, %s)", vel, src)
	}

	// Snapshot < 3 hours old -> falls back to age
	snapsShort := []store.Snapshot{{Stars: 40, RecordedAt: now.Add(-1 * time.Hour)}}
	vel, src = CalculateVelocity(50, created, now, snapsShort)
	if src != store.VelocitySourceAge {
		t.Fatalf("expected age fallback for <3h snapshot, got %s", src)
	}

	// Snapshot 2 days old -> real delta velocity (80 - 50) / 2 = 15.0
	snapsReal := []store.Snapshot{{Stars: 50, RecordedAt: now.Add(-48 * time.Hour)}}
	vel, src = CalculateVelocity(80, created, now, snapsReal)
	if src != store.VelocitySourceSnapshot || vel != 15.0 {
		t.Fatalf("expected (15.0, snapshot), got (%v, %s)", vel, src)
	}
}
