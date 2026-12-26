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
		RepoCreatedAt: now.Add(-24 * time.Hour),
		RepoPushedAt:  now,
		RadarName:     "early-ai-cli",
		LLMScore:      9,
		Status:        store.StatusNew,
		FirstSeenAt:   now,
		LastSeenAt:    now,
		ScoredAt:      &now,
	}); err != nil {
		t.Fatalf("SaveNewRepo: %v", err)
	}

	m := NewExploreModel(config.DefaultConfig(), st)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 35})
	m = next.(ExploreModel)

	msg := m.loadReposCmd()()
	next, _ = m.Update(msg)
	m = next.(ExploreModel)
	if len(m.repos) != 1 {
		t.Fatalf("expected 1 repo loaded, got %d", len(m.repos))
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
}
