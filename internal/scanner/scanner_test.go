package scanner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/llm"
	"github.com/makesikann/prestar/internal/store"
)

type countingScorer struct {
	calls int32
}

func (c *countingScorer) Name() string { return "mock" }
func (c *countingScorer) Score(_ context.Context, in llm.ScoreInput) (llm.ScoreResult, error) {
	atomic.AddInt32(&c.calls, 1)
	return llm.ScoreResult{
		Score:      8,
		Category:   "CLI",
		Summary:    "Summary for " + in.FullName,
		WhyNotable: "Clean Go tool.",
		Tags:       []string{"cli", "go"},
		IsNoise:    false,
	}, nil
}

func TestTwoPassScanDeduplicatesLLMAndUpdatesVelocity(t *testing.T) {
	var pass int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stars := 20
		if atomic.LoadInt32(&pass) > 0 {
			stars = 44
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"data": {
				"rateLimit": {"cost": 1, "remaining": 4999, "resetAt": "2026-12-26T13:00:00Z"},
				"search": {
					"repositoryCount": 2,
					"nodes": [
						{
							"databaseId": 101,
							"nameWithOwner": "org/valid-cli",
							"url": "https://github.com/org/valid-cli",
							"description": "Valid CLI",
							"stargazerCount": ` + itoa(stars) + `,
							"forkCount": 2,
							"createdAt": "2026-12-20T00:00:00Z",
							"pushedAt": "2026-12-26T10:00:00Z",
							"primaryLanguage": {"name": "Go"},
							"licenseInfo": {"spdxId": "MIT"},
							"workflows": {"entries": [{"name": "ci.yml"}]},
							"readmeMD": {"text": "` + strings.Repeat("Valid documentation text. ", 15) + `", "isBinary": false}
						},
						{
							"databaseId": 102,
							"nameWithOwner": "org/no-license",
							"url": "https://github.com/org/no-license",
							"stargazerCount": 15,
							"createdAt": "2026-12-20T00:00:00Z",
							"pushedAt": "2026-12-26T10:00:00Z",
							"workflows": {"entries": [{"name": "ci.yml"}]},
							"readmeMD": {"text": "` + strings.Repeat("No license repo. ", 20) + `", "isBinary": false}
						}
					]
				}
			}
		}`))
	}))
	defer srv.Close()

	cfg := config.DefaultConfig()
	st, err := store.Open(filepath.Join(t.TempDir(), "prestar.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	gh := github.NewClient("tok")
	gh.Endpoint = srv.URL
	scorer := &countingScorer{}

	t1 := time.Date(2026, 12, 26, 6, 0, 0, 0, time.UTC)
	rep1, err := Run(context.Background(), cfg, st, gh, scorer, ScanOptions{RadarName: "early-ai-cli", Now: t1})
	if err != nil {
		t.Fatalf("Run pass 1: %v", err)
	}
	if len(rep1.NewQualified) != 1 || atomic.LoadInt32(&scorer.calls) != 1 {
		t.Fatalf("expected 1 qualified and 1 LLM call, got qualified=%d calls=%d", len(rep1.NewQualified), scorer.calls)
	}

	// Pass 2: 6 hours later, stars increased from 20 -> 44, LLM calls must remain 1!
	atomic.StoreInt32(&pass, 1)
	t2 := t1.Add(6 * time.Hour)
	rep2, err := Run(context.Background(), cfg, st, gh, scorer, ScanOptions{RadarName: "early-ai-cli", Now: t2})
	if err != nil {
		t.Fatalf("Run pass 2: %v", err)
	}
	if atomic.LoadInt32(&scorer.calls) != 1 {
		t.Fatalf("expected 0 new LLM calls on pass 2, total calls=%d", scorer.calls)
	}
	if rep2.Radars[0].UpdatedKnown != 1 {
		t.Fatalf("expected 1 UpdatedKnown, got %d", rep2.Radars[0].UpdatedKnown)
	}

	got, err := st.GetRepo(context.Background(), "org/valid-cli")
	if err != nil || got == nil {
		t.Fatalf("GetRepo: %v", err)
	}
	if got.VelocitySource != store.VelocitySourceSnapshot || got.Stars != 44 {
		t.Fatalf("expected snapshot velocity and 44 stars, got %+v", got)
	}
}

func itoa(n int) string {
	if n == 20 {
		return "20"
	}
	return "44"
}
