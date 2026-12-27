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
	rep1, err := Run(context.Background(), cfg, st, gh, scorer, ScanOptions{RadarName: "devtools-cli", Now: t1})
	if err != nil {
		t.Fatalf("Run pass 1: %v", err)
	}
	if len(rep1.NewQualified) != 1 || atomic.LoadInt32(&scorer.calls) != 1 {
		t.Fatalf("expected 1 qualified and 1 LLM call, got qualified=%d calls=%d", len(rep1.NewQualified), scorer.calls)
	}

	// 2. geçiş: 6 saat sonra yıldızlar 20 -> 44 oldu, LLM çağrısı 1'de kalmalı!
	atomic.StoreInt32(&pass, 1)
	t2 := t1.Add(6 * time.Hour)
	rep2, err := Run(context.Background(), cfg, st, gh, scorer, ScanOptions{RadarName: "devtools-cli", Now: t2})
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

type batchMockScorer struct {
	multiCalls int32
}

func (b *batchMockScorer) Name() string { return "batch-mock" }
func (b *batchMockScorer) Score(_ context.Context, in llm.ScoreInput) (llm.ScoreResult, error) {
	return llm.ScoreResult{FullName: in.FullName, Score: 6, Category: "CLI"}, nil
}
func (b *batchMockScorer) ScoreMulti(_ context.Context, inputs []llm.ScoreInput) (map[string]llm.ScoreResult, error) {
	atomic.AddInt32(&b.multiCalls, 1)
	out := make(map[string]llm.ScoreResult, len(inputs))
	for i, in := range inputs {
		sc := 6 // wrapper ceiling
		if i == 0 {
			sc = 9 // rare gem
		}
		out[in.FullName] = llm.ScoreResult{
			FullName:   in.FullName,
			Score:      sc,
			Category:   "Systems",
			Summary:    "Recalibrated " + in.FullName,
			WhyNotable: "Ruthless rubric applied.",
			Tags:       []string{"systems"},
		}
	}
	return out, nil
}

func TestRescorePreservesBookmarkAndBatchesRPD(t *testing.T) {
	cfg := config.DefaultConfig()
	st, err := store.Open(filepath.Join(t.TempDir(), "prestar.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Now().UTC()
	for idx, name := range []string{"org/kernel-wasm", "org/vinted-mcp", "org/dingtalk-mcp"} {
		status := store.StatusNew
		if idx == 0 {
			status = store.StatusBookmarked
		}
		if err := st.SaveNewRepo(context.Background(), &store.Repo{
			FullName:       name,
			GitHubID:       int64(200 + idx),
			URL:            "https://github.com/" + name,
			ReadmeExcerpt:  "Detailed technical architecture README for " + name,
			RepoCreatedAt:  now.Add(-48 * time.Hour),
			RepoPushedAt:   now,
			RadarName:      "systems-infra",
			LLMScore:       9, // inflated v0.1 score
			Status:         status,
			VelocityPerDay: float64(30 - idx*5),
			FirstSeenAt:    now,
			LastSeenAt:     now,
			ScoredAt:       &now,
		}); err != nil {
			t.Fatalf("SaveNewRepo: %v", err)
		}
	}

	scorer := &batchMockScorer{}
	rep, err := Rescore(context.Background(), cfg, st, nil, scorer, RescoreOptions{})
	if err != nil {
		t.Fatalf("Rescore: %v", err)
	}
	if rep.LLMRequests != 1 || atomic.LoadInt32(&scorer.multiCalls) != 1 {
		t.Fatalf("expected 3 repos rescored in 1 single RPD batch call, got reqs=%d", rep.LLMRequests)
	}
	if rep.ScoreHistogram[9] != 1 || rep.ScoreHistogram[6] != 2 {
		t.Fatalf("expected 1 nine and 2 sixes after calibration, got %+v", rep.ScoreHistogram)
	}

	gem, _ := st.GetRepo(context.Background(), "org/kernel-wasm")
	if gem.Status != store.StatusBookmarked || gem.LLMScore != 9 {
		t.Fatalf("bookmark status or score lost: %+v", gem)
	}
	capped, _ := st.GetRepo(context.Background(), "org/vinted-mcp")
	if capped.LLMScore != 6 {
		t.Fatalf("expected wrapper capped at 6, got %d", capped.LLMScore)
	}
}

type alwaysFailScorer struct{}

func (alwaysFailScorer) Name() string { return "fail" }
func (alwaysFailScorer) Score(_ context.Context, _ llm.ScoreInput) (llm.ScoreResult, error) {
	return llm.ScoreResult{}, &llm.HTTPStatusError{StatusCode: http.StatusTooManyRequests, Body: "RPD exhausted"}
}

func TestZeroLossUnscoredSaveAndRescoreUnscoredOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"data": {
				"rateLimit": {"cost": 1, "remaining": 4999, "resetAt": "2026-12-27T13:00:00Z"},
				"search": {
					"repositoryCount": 1,
					"nodes": [{
						"databaseId": 501,
						"nameWithOwner": "org/saved-on-429",
						"url": "https://github.com/org/saved-on-429",
						"description": "Must survive total LLM outage",
						"stargazerCount": 60,
						"forkCount": 4,
						"createdAt": "2026-12-20T00:00:00Z",
						"pushedAt": "2026-12-27T10:00:00Z",
						"primaryLanguage": {"name": "Rust"},
						"licenseInfo": {"spdxId": "MIT"},
						"workflows": {"entries": [{"name": "ci.yml"}]},
						"readmeMD": {"text": "` + strings.Repeat("Zero loss architecture README text. ", 12) + `", "isBinary": false}
					}]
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

	// OnlyUnscored=true'nun bunu yok saydığını doğrulamak için 1 adet puanlanmış repo önceden ekle.
	now := time.Now().UTC()
	if err := st.SaveNewRepo(context.Background(), &store.Repo{
		FullName:      "org/already-scored",
		GitHubID:      500,
		URL:           "https://github.com/org/already-scored",
		ReadmeExcerpt: "Already scored README",
		RepoCreatedAt: now.Add(-48 * time.Hour),
		RepoPushedAt:  now,
		RadarName:     "systems-infra",
		LLMScore:      8,
		Status:        store.StatusNew,
		FirstSeenAt:   now,
		LastSeenAt:    now,
		ScoredAt:      &now,
	}); err != nil {
		t.Fatalf("SaveNewRepo pre: %v", err)
	}

	gh := github.NewClient("tok")
	gh.Endpoint = srv.URL

	rep, err := Run(context.Background(), cfg, st, gh, alwaysFailScorer{}, ScanOptions{RadarName: "systems-infra", Now: now})
	if err != nil {
		t.Fatalf("Run on 429: %v", err)
	}
	if rep.SavedUnscored != 1 {
		t.Fatalf("expected SavedUnscored=1, got %d", rep.SavedUnscored)
	}
	saved, _ := st.GetRepo(context.Background(), "org/saved-on-429")
	if saved == nil || saved.ScoredAt != nil || saved.ReadmeExcerpt == "" {
		t.Fatalf("expected unscored repo saved with cached ReadmeExcerpt, got %+v", saved)
	}

	// Kota kurtarıldı: OnlyUnscored=true ile Rescore YALNIZCA org/saved-on-429 reposuna dokunmalı (1 repo), org/already-scored'a değil!
	goodScorer := &countingScorer{}
	resRep, err := Rescore(context.Background(), cfg, st, gh, goodScorer, RescoreOptions{OnlyUnscored: true})
	if err != nil {
		t.Fatalf("Rescore OnlyUnscored: %v", err)
	}
	if resRep.TotalSelected != 1 || resRep.Rescored != 1 || atomic.LoadInt32(&goodScorer.calls) != 1 {
		t.Fatalf("expected exactly 1 unscored repo rescored, got %+v (calls=%d)", resRep, goodScorer.calls)
	}
}

func TestBudgetTrimmedCandidatesSavedUnscoredAndFirstError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"data": {
				"rateLimit": {"cost": 1, "remaining": 4990, "resetAt": "2026-12-27T12:00:00Z"},
				"search": {
					"repositoryCount": 2,
					"nodes": [
						{
							"databaseId": 601,
							"nameWithOwner": "org/fast-one",
							"url": "https://github.com/org/fast-one",
							"description": "Fast repo",
							"stargazerCount": 100,
							"forkCount": 5,
							"createdAt": "2026-12-20T00:00:00Z",
							"pushedAt": "2026-12-27T10:00:00Z",
							"primaryLanguage": {"name": "Go"},
							"licenseInfo": {"spdxId": "MIT"},
							"workflows": {"entries": [{"name": "ci.yml"}]},
							"readmeMD": {"text": "` + strings.Repeat("Fast repo README content for testing. ", 12) + `", "isBinary": false}
						},
						{
							"databaseId": 602,
							"nameWithOwner": "org/trimmed-two",
							"url": "https://github.com/org/trimmed-two",
							"description": "Trimmed by MaxReposPerScan",
							"stargazerCount": 20,
							"forkCount": 2,
							"createdAt": "2026-12-20T00:00:00Z",
							"pushedAt": "2026-12-27T10:00:00Z",
							"primaryLanguage": {"name": "Rust"},
							"licenseInfo": {"spdxId": "MIT"},
							"workflows": {"entries": [{"name": "ci.yml"}]},
							"readmeMD": {"text": "` + strings.Repeat("Trimmed repo README content for testing. ", 12) + `", "isBinary": false}
						}
					]
				}
			}
		}`))
	}))
	defer srv.Close()

	cfg := config.DefaultConfig()
	cfg.LLM.MaxReposPerScan = 1
	cfg.LLM.SaveUnscoredOnFailure = true

	st, err := store.Open(filepath.Join(t.TempDir(), "prestar.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	gh := github.NewClient("tok")
	gh.Endpoint = srv.URL

	now := time.Now().UTC()
	rep, err := Run(context.Background(), cfg, st, gh, alwaysFailScorer{}, ScanOptions{RadarName: "systems-infra", Now: now})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.SkippedByBudget != 1 || rep.SavedUnscored != 2 {
		t.Fatalf("expected SkippedByBudget=1 and SavedUnscored=2 (1 trimmed + 1 failed), got %+v", rep)
	}
	if rep.FirstError == "" {
		t.Fatalf("expected FirstError populated when LLM fails")
	}
	trimmed, _ := st.GetRepo(context.Background(), "org/trimmed-two")
	if trimmed == nil || trimmed.ScoredAt != nil {
		t.Fatalf("expected org/trimmed-two saved unscored in SQLite, got %+v", trimmed)
	}
}

func TestAnonymousScanPreservesExistingSignals(t *testing.T) {
	rawSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("Anonymous REST README text for testing. ", 12)))
	}))
	defer rawSrv.Close()

	restSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "9")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"total_count": 1,
			"items": [{
				"id": 701,
				"full_name": "org/rich-signals",
				"html_url": "https://github.com/org/rich-signals",
				"description": "Updated desc",
				"stargazers_count": 120,
				"forks_count": 8,
				"open_issues_count": 6,
				"language": "Go",
				"license": {"spdx_id": "MIT"},
				"created_at": "2026-12-20T00:00:00Z",
				"pushed_at": "2026-12-27T12:00:00Z"
			}]
		}`))
	}))
	defer restSrv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "prestar.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Now().UTC()
	if err := st.SaveNewRepo(context.Background(), &store.Repo{
		FullName:         "org/rich-signals",
		GitHubID:         701,
		URL:              "https://github.com/org/rich-signals",
		Language:         "Go",
		LicenseSPDX:      "MIT",
		HasCI:            true,
		HasRelease:       true,
		GoodFirstIssues:  4,
		HelpWantedIssues: 2,
		Stars:            100,
		LLMScore:         9,
		RepoCreatedAt:    now.Add(-7 * 24 * time.Hour),
		RepoPushedAt:     now.Add(-2 * time.Hour),
		RadarName:        "systems-infra",
		Status:           store.StatusNew,
		FirstSeenAt:      now.Add(-24 * time.Hour),
		LastSeenAt:       now.Add(-24 * time.Hour),
		ScoredAt:         &now,
	}); err != nil {
		t.Fatalf("SaveNewRepo: %v", err)
	}

	gh := github.NewClient("") // anonymous REST
	gh.RESTEndpoint = restSrv.URL
	gh.RawBaseURL = rawSrv.URL

	cfg := config.DefaultConfig()
	if _, err := Run(context.Background(), cfg, st, gh, alwaysFailScorer{}, ScanOptions{RadarName: "systems-infra", NoLLM: true, Now: now}); err != nil {
		t.Fatalf("anonymous Run: %v", err)
	}

	after, err := st.GetRepo(context.Background(), "org/rich-signals")
	if err != nil {
		t.Fatalf("GetRepo: %v", err)
	}
	if !after.HasCI || !after.HasRelease || after.GoodFirstIssues != 4 || after.HelpWantedIssues != 2 {
		t.Fatalf("expected GraphQL signals preserved during anonymous scan, got %+v", after)
	}
	if after.Stars != 120 {
		t.Fatalf("expected stars updated to 120, got %d", after.Stars)
	}
}

func TestPartialAnonymousScanKeepsEarlierRadars(t *testing.T) {
	var calls int32
	rawSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("Partial anonymous README content for testing. ", 12)))
	}))
	defer rawSrv.Close()

	restSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n > 1 {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
			return
		}
		w.Header().Set("X-RateLimit-Remaining", "1")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"total_count": 1,
			"items": [{
				"id": 801,
				"full_name": "org/kept-from-first-radar",
				"html_url": "https://github.com/org/kept-from-first-radar",
				"description": "Must survive rate limit on radar 2",
				"stargazers_count": 50,
				"language": "Go",
				"license": {"spdx_id": "MIT"},
				"created_at": "2026-12-20T00:00:00Z",
				"pushed_at": "2026-12-27T12:00:00Z"
			}]
		}`))
	}))
	defer restSrv.Close()

	cfg := config.DefaultConfig()
	cfg.Radars = map[string]config.RadarConfig{
		"a-first":  {Enabled: true, Keywords: []string{"cli"}, BatchSize: 5},
		"b-second": {Enabled: true, Keywords: []string{"tui"}, BatchSize: 5},
	}

	st, err := store.Open(filepath.Join(t.TempDir(), "prestar.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	gh := github.NewClient("")
	gh.RESTEndpoint = restSrv.URL
	gh.RawBaseURL = rawSrv.URL

	rep, err := Run(context.Background(), cfg, st, gh, alwaysFailScorer{}, ScanOptions{NoLLM: true, Now: time.Now().UTC()})
	if err != nil {
		t.Fatalf("expected graceful partial scan, got error: %v", err)
	}
	if len(rep.Radars) != 1 || len(rep.NewQualified) != 1 || !strings.Contains(rep.QuotaHint, "1/2") {
		t.Fatalf("unexpected partial report: radars=%d qualified=%d hint=%q", len(rep.Radars), len(rep.NewQualified), rep.QuotaHint)
	}
}
