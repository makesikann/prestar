package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestTasteProfileRankingAndPromptBlock(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	now := time.Now().UTC().Truncate(time.Second)

	seed := []*Repo{
		{
			FullName: "org/liked-rust-cli", GitHubID: 1, URL: "https://github.com/org/liked-rust-cli",
			Language: "Rust", LLMCategory: "CLI", LLMSummary: "Zero-bloat terminal profiler",
			Topics: []string{"cli", "perf"}, LLMTags: []string{"rust", "cli"},
			RepoCreatedAt: now, RepoPushedAt: now, RadarName: "devtools-cli",
			LLMScore: 9, Status: StatusBookmarked, FirstSeenAt: now, LastSeenAt: now, ScoredAt: &now,
		},
		{
			FullName: "org/disliked-js-wrapper", GitHubID: 2, URL: "https://github.com/org/disliked-js-wrapper",
			Language: "JavaScript", LLMCategory: "MCP", LLMSummary: "Simple chat connector",
			Topics: []string{"wrapper", "bot"}, LLMTags: []string{"mcp", "wrapper"},
			RepoCreatedAt: now, RepoPushedAt: now, RadarName: "early-ai",
			LLMScore: 6, Status: StatusDismissed, FirstSeenAt: now, LastSeenAt: now, ScoredAt: &now,
		},
		{
			FullName: "org/noise-ignored", GitHubID: 3, URL: "https://github.com/org/noise-ignored",
			Language: "PHP", IsNoise: true, Status: StatusDismissed,
			RepoCreatedAt: now, RepoPushedAt: now, RadarName: "web-selfhosted",
			FirstSeenAt: now, LastSeenAt: now, ScoredAt: &now,
		},
		// Two equally scored NEW candidates (same velocity, same stars) — taste loop should rank rust/cli above js/wrapper!
		{
			FullName: "org/new-js", GitHubID: 4, URL: "https://github.com/org/new-js",
			Language: "JavaScript", Topics: []string{"wrapper"}, LLMTags: []string{"wrapper"},
			Stars: 40, VelocityPerDay: 5.0, LLMScore: 7, Status: StatusNew,
			RepoCreatedAt: now, RepoPushedAt: now, RadarName: "devtools-cli",
			FirstSeenAt: now, LastSeenAt: now, ScoredAt: &now,
		},
		{
			FullName: "org/new-rust", GitHubID: 5, URL: "https://github.com/org/new-rust",
			Language: "Rust", Topics: []string{"cli"}, LLMTags: []string{"cli"},
			Stars: 40, VelocityPerDay: 5.0, LLMScore: 7, Status: StatusNew,
			RepoCreatedAt: now, RepoPushedAt: now, RadarName: "devtools-cli",
			FirstSeenAt: now, LastSeenAt: now, ScoredAt: &now,
		},
	}
	for _, r := range seed {
		if err := st.SaveNewRepo(ctx, r); err != nil {
			t.Fatalf("SaveNewRepo(%s): %v", r.FullName, err)
		}
	}

	tp, err := st.LoadTasteProfile(ctx)
	if err != nil {
		t.Fatalf("LoadTasteProfile: %v", err)
	}
	if tp.TotalBookmarks != 1 || tp.TotalDismissed != 1 {
		t.Fatalf("expected 1 liked / 1 disliked (excluding noise), got %+v", tp)
	}
	if _, hasPHP := tp.LanguageScores["php"]; hasPHP {
		t.Fatalf("noise repo should not influence taste profile")
	}

	block := tp.PromptBlock()
	for _, want := range []string{"PERSONAL TASTE CALIBRATION", "org/liked-rust-cli", "org/disliked-js-wrapper"} {
		if !strings.Contains(block, want) {
			t.Fatalf("expected %q in PromptBlock(), got:\n%s", want, block)
		}
	}

	// ScoreAdjustment is strictly bounded.
	if adj := tp.ScoreAdjustment("Rust", []string{"cli", "perf"}, nil); adj <= 0 || adj > maxTasteTotalAdj {
		t.Fatalf("unexpected positive adjustment: %v", adj)
	}
	if adj := tp.ScoreAdjustment("JavaScript", []string{"wrapper", "bot"}, nil); adj >= 0 || adj < -maxTasteTotalAdj {
		t.Fatalf("unexpected negative adjustment: %v", adj)
	}

	// ListRepos (NEW) must place org/new-rust ahead of org/new-js even though "new-js" sorts earlier alphabetically.
	listed, err := st.ListRepos(ctx, ListFilter{Status: StatusNew, SortBy: SortByRank})
	if err != nil || len(listed) != 2 {
		t.Fatalf("ListRepos: len=%d err=%v", len(listed), err)
	}
	if listed[0].FullName != "org/new-rust" {
		t.Fatalf("expected org/new-rust ranked first by taste profile, got %s then %s", listed[0].FullName, listed[1].FullName)
	}
}

func TestPickDiverseSamplesAvoidsSingleDayEchoChamber(t *testing.T) {
	// 5 identical-domain Rust/CLI repos + 1 Go/Systems + 1 Zig/Security.
	// Diverse selection must pick Go/Systems and Zig/Security instead of 5 Rust/CLI clones.
	cands := []TasteSample{
		{FullName: "r/1", Language: "Rust", Category: "CLI", Score: 8, Summary: "cli 1"},
		{FullName: "r/2", Language: "Rust", Category: "CLI", Score: 8, Summary: "cli 2"},
		{FullName: "r/3", Language: "Rust", Category: "CLI", Score: 8, Summary: "cli 3"},
		{FullName: "r/4", Language: "Rust", Category: "CLI", Score: 8, Summary: "cli 4"},
		{FullName: "r/5", Language: "Rust", Category: "CLI", Score: 8, Summary: "cli 5"},
		{FullName: "g/1", Language: "Go", Category: "Systems", Score: 9, Summary: "sys 1"},
		{FullName: "z/1", Language: "Zig", Category: "Security", Score: 9, Summary: "sec 1"},
	}

	picked := pickDiverseSamples(cands, 5)
	if len(picked) != 5 {
		t.Fatalf("expected 5 samples, got %d", len(picked))
	}
	found := make(map[string]bool)
	for _, s := range picked {
		found[s.FullName] = true
	}
	if !found["g/1"] || !found["z/1"] {
		t.Fatalf("expected Go/Systems and Zig/Security represented for diversity, got %+v", picked)
	}
}

func TestLoadTasteProfileClampsAfterAccumulation(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	now := time.Now().UTC().Truncate(time.Second)

	// 4 OLDER Go bookmarks
	for i := range 4 {
		ts := now.Add(-time.Duration(30+i) * 24 * time.Hour)
		if err := st.SaveNewRepo(ctx, &Repo{
			FullName: fmt.Sprintf("old/go-%d", i), GitHubID: int64(10 + i), URL: "https://github.com/old/go",
			Language: "Go", Status: StatusBookmarked, RepoCreatedAt: ts, RepoPushedAt: ts,
			RadarName: "devtools-cli", FirstSeenAt: ts, LastSeenAt: ts,
		}); err != nil {
			t.Fatalf("SaveNewRepo old: %v", err)
		}
	}
	// 10 NEWER Go dismissals (net majority is -6 * 0.75 = -4.5 -> clamped to -3.0, NOT 0.0!)
	for i := range 10 {
		ts := now.Add(-time.Duration(i) * time.Minute)
		if err := st.SaveNewRepo(ctx, &Repo{
			FullName: fmt.Sprintf("new/go-%d", i), GitHubID: int64(100 + i), URL: "https://github.com/new/go",
			Language: "Go", Status: StatusDismissed, RepoCreatedAt: ts, RepoPushedAt: ts,
			RadarName: "devtools-cli", FirstSeenAt: ts, LastSeenAt: ts,
		}); err != nil {
			t.Fatalf("SaveNewRepo new: %v", err)
		}
	}

	tp, err := st.LoadTasteProfile(ctx)
	if err != nil {
		t.Fatalf("LoadTasteProfile: %v", err)
	}
	if got := tp.LanguageScores["go"]; got != -maxTasteLangWeight {
		t.Fatalf("expected net Go weight %v after post-loop clamp, got %v", -maxTasteLangWeight, got)
	}
}
