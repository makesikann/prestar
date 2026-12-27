package tui

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/store"
)

func TestInitWizardTransitions(t *testing.T) {
	m := NewInitWizardModel(config.DefaultConfig())
	// Step 1: Enter -> provider
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(InitWizardModel)
	if m.step != stepProvider {
		t.Fatalf("expected stepProvider, got %v", m.step)
	}
	// Step 2: Enter -> radars
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(InitWizardModel)
	if m.step != stepRadars {
		t.Fatalf("expected stepRadars, got %v", m.step)
	}
	// Step 3: Enter -> saved
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(InitWizardModel)
	if !m.Saved {
		t.Fatalf("expected wizard Saved=true")
	}
}

func TestExploreModelTriageAndFilters(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "prestar.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Now().UTC()
	if err := st.SaveNewRepo(context.Background(), &store.Repo{
		FullName:      "org/tui-test",
		GitHubID:      1,
		URL:           "https://github.com/org/tui-test",
		Language:      "Rust",
		RepoCreatedAt: now.Add(-24 * time.Hour),
		RepoPushedAt:  now,
		RadarName:     "systems-infra",
		LLMScore:      9,
		Status:        store.StatusNew,
		FirstSeenAt:   now,
		LastSeenAt:    now,
		ScoredAt:      &now,
	}); err != nil {
		t.Fatalf("SaveNewRepo: %v", err)
	}
	// Also save a score-6 wrapper repo: must be hidden by default minScore=7!
	if err := st.SaveNewRepo(context.Background(), &store.Repo{
		FullName:      "org/low-wrapper",
		GitHubID:      2,
		URL:           "https://github.com/org/low-wrapper",
		Language:      "Python",
		RepoCreatedAt: now.Add(-24 * time.Hour),
		RepoPushedAt:  now,
		RadarName:     "early-ai",
		LLMScore:      6,
		Status:        store.StatusNew,
		FirstSeenAt:   now,
		LastSeenAt:    now,
		ScoredAt:      &now,
	}); err != nil {
		t.Fatalf("SaveNewRepo low: %v", err)
	}

	m := NewExploreModel(config.DefaultConfig(), st)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 35})
	m = next.(ExploreModel)

	msg := m.loadReposCmd()()
	next, _ = m.Update(msg)
	m = next.(ExploreModel)
	if len(m.repos) != 1 || m.repos[0].FullName != "org/tui-test" {
		t.Fatalf("expected only score>=7 repo loaded (1), got %d", len(m.repos))
	}

	// Test '/' inline search and Esc clear
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m = next.(ExploreModel)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("nomatch")})
	m = next.(ExploreModel)
	if len(m.repos) != 0 {
		t.Fatalf("expected 0 repos for 'nomatch', got %d", len(m.repos))
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(ExploreModel)
	if len(m.repos) != 1 {
		t.Fatalf("expected search cleared back to 1 repo, got %d", len(m.repos))
	}

	// Test 'm' threshold cycle (7 -> 8 -> 9 -> 6)
	for range 3 {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
		m = next.(ExploreModel)
	}
	if m.minScore != 6 {
		t.Fatalf("expected minScore=6 after 3 presses, got %d", m.minScore)
	}
	next, _ = m.Update(m.loadReposCmd()())
	m = next.(ExploreModel)
	if len(m.repos) != 2 {
		t.Fatalf("expected 2 repos when minScore=6, got %d", len(m.repos))
	}

	// Press 'b' to bookmark
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	m = next.(ExploreModel)
	got, _ := st.GetRepo(context.Background(), "org/tui-test")
	if got.Status != store.StatusBookmarked {
		t.Fatalf("expected bookmarked status, got %q", got.Status)
	}

	// View should render cleanly
	if v := m.View(); v == "" {
		t.Fatalf("expected non-empty view")
	}

	// Press 'c' to open embedded Settings Studio and 'esc' to return live!
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	m = next.(ExploreModel)
	if !m.inSettings {
		t.Fatalf("expected m.inSettings=true after pressing 'c'")
	}
	if sv := m.View(); sv == "" {
		t.Fatalf("expected settings view to render")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(ExploreModel)
	if m.inSettings {
		t.Fatalf("expected Esc to exit embedded settings back to ExploreModel")
	}
}

func TestSettingsModelTabsAndAutoSave(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.DefaultConfig()
	sm := NewSettingsModel(cfgPath, cfg, false)

	// Tab 0: adjust batch_size right arrow (8 -> 9) and verify auto-save to disk
	next, _ := sm.Update(tea.KeyMsg{Type: tea.KeyDown}) // language
	sm = next.(SettingsModel)
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyDown}) // batch_size
	sm = next.(SettingsModel)
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRight})
	sm = next.(SettingsModel)

	loaded, _, exists, err := config.Load(cfgPath)
	if err != nil || !exists || loaded.LLM.BatchSize != 9 {
		t.Fatalf("expected auto-saved batch_size=9 on disk, got exists=%v err=%v cfg=%+v", exists, err, loaded)
	}

	// Render all 4 tabs cleanly without panic
	for tabKey := '1'; tabKey <= '4'; tabKey++ {
		next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tabKey}})
		sm = next.(SettingsModel)
		if v := sm.View(); v == "" {
			t.Fatalf("tab %c rendered empty view", tabKey)
		}
	}
}
