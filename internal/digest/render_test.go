package digest

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/makesikann/prestar/internal/store"
)

func TestParseSinceDuration(t *testing.T) {
	d, err := ParseSinceDuration("7d")
	if err != nil || d != 7*24*time.Hour {
		t.Fatalf("expected 7d, got %v (err=%v)", d, err)
	}
	w, err := ParseSinceDuration("2w")
	if err != nil || w != 14*24*time.Hour {
		t.Fatalf("expected 2w, got %v (err=%v)", w, err)
	}
	if _, err := ParseSinceDuration("bad"); err == nil {
		t.Fatalf("expected error for invalid duration")
	}
}

func TestRenderers(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	repos := []store.Repo{
		{
			FullName:       "makesikann/prestar",
			URL:            "https://github.com/makesikann/prestar",
			Language:       "Go",
			LicenseSPDX:    "MIT",
			HasCI:          true,
			Stars:          35,
			VelocityPerDay: 5.5,
			RadarName:      "early-ai-cli",
			LLMScore:       9,
			LLMSummary:     "Hızlı GitHub radar CLI.",
			LLMWhyNotable:  "Tek binary çalışır.",
			LLMTags:        []string{"go", "cli"},
			ScoredAt:       &now,
		},
	}

	term := RenderTerminalList(repos)
	if !strings.Contains(term, "makesikann/prestar") || !strings.Contains(term, "[9/10]") || !strings.Contains(term, "Showing 1 Candidates") {
		t.Fatalf("unexpected terminal output: %s", term)
	}

	md := RenderMarkdown(repos, MarkdownOptions{SinceLabel: "7d", GeneratedAt: now})
	if !strings.Contains(md, "[makesikann/prestar](https://github.com/makesikann/prestar)") || !strings.Contains(md, "**Summary:**") {
		t.Fatalf("unexpected markdown output: %s", md)
	}

	js, err := RenderJSON(nil)
	if err != nil || strings.TrimSpace(string(js)) != "[]" {
		t.Fatalf("expected empty JSON array, got %q (err=%v)", string(js), err)
	}
	var parsed []store.Repo
	js2, err := RenderJSON(repos)
	if err != nil || json.Unmarshal(js2, &parsed) != nil || len(parsed) != 1 {
		t.Fatalf("RenderJSON round-trip failed: %v", err)
	}
}
