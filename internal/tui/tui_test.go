package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/llm"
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

	// Tab 0 rows: 0=test_chain_btn, 1=primary_provider, 2=language, 3=batch_size
	for range 3 {
		next, _ := sm.Update(tea.KeyMsg{Type: tea.KeyDown})
		sm = next.(SettingsModel)
	}
	next, _ := sm.Update(tea.KeyMsg{Type: tea.KeyRight})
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

func TestSettingsModelPriorityReorderingAndProbe(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.DefaultConfig()
	// Simulate user's tricky config state where primary was duplicated at index 0 of fallback_providers!
	cfg.LLM.Provider = "openai"
	cfg.LLM.OpenAIBaseURL = "http://localhost:8787/v1"
	cfg.LLM.FallbackProviders = []string{"openai", "gemini", "groq"}
	_, _ = cfg.AddAPIKey("gemini", "gem-first-1111")
	_, _ = cfg.AddAPIKey("gemini", "gem-second-2222")

	sm := NewSettingsModel(cfgPath, cfg, false)

	// 1) Reorder fallback_providers: focus groq (#2 visible fallback) and press 'K' to move it above gemini (#1)
	sm.focusRowMatch(func(r settingsRow) bool {
		return r.id == "fb_provider" && r.provider == "groq"
	})
	next, _ := sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'K'}})
	sm = next.(SettingsModel)

	visFB := sm.Config().VisibleFallbackProviders()
	if len(visFB) != 2 || visFB[0] != "groq" || visFB[1] != "gemini" {
		t.Fatalf("expected groq moved above gemini via 'K', got %v", visFB)
	}
	// Move groq back down with lowercase 'd'
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	sm = next.(SettingsModel)
	visFB = sm.Config().VisibleFallbackProviders()
	if visFB[0] != "gemini" || visFB[1] != "groq" {
		t.Fatalf("expected groq moved back below gemini via 'd', got %v", visFB)
	}

	// 2) Reorder models: switch inspected model provider to gemini (idx 0) and move 2nd model up via 'u' and down via 'J'
	sm.modelProvIdx = 0
	sm.focusRowMatch(func(r settingsRow) bool {
		return r.id == "model_item" && r.provider == "gemini" && r.model == "gemini-3.1-flash-lite"
	})
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	sm = next.(SettingsModel)
	if got := sm.Config().EffectiveModels("gemini")[0]; got != "gemini-3.1-flash-lite" {
		t.Fatalf("expected gemini-3.1-flash-lite at #1 after 'u', got %q", got)
	}
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'J'}})
	sm = next.(SettingsModel)
	if got := sm.Config().EffectiveModels("gemini")[0]; got != "gemini-3.5-flash-lite" {
		t.Fatalf("expected gemini-3.5-flash-lite restored to #1 after 'J', got %q", got)
	}

	// 3) Switch to Tab 2 (API Keys) and reorder stored Gemini keys with 'K' and 'd' (verifying 'd' moves down, NOT deletes!)
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	sm = next.(SettingsModel)
	sm.focusRowMatch(func(r settingsRow) bool {
		return r.id == "stored_key" && r.provider == "gemini" && r.keyIdx == 1
	})
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'K'}})
	sm = next.(SettingsModel)
	stored := sm.Config().ConfigStoredKeys("gemini")
	if len(stored) != 2 || stored[0] != "gem-second-2222" {
		t.Fatalf("expected gem-second-2222 moved to #1 via 'K', got %v", stored)
	}
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	sm = next.(SettingsModel)
	stored = sm.Config().ConfigStoredKeys("gemini")
	if len(stored) != 2 || stored[0] != "gem-first-1111" {
		t.Fatalf("expected 'd' to move key back down without deleting, got %v", stored)
	}

	// 4) Simulate live API probe completion message and verify badge rendering in View()
	target := sm.Config().BuildFallbackChain()[0]
	next, _ = sm.Update(singleProbeDoneMsg{
		llmResult: llm.ProbeResult{
			Target:   target,
			OK:       true,
			Latency:  245 * time.Millisecond,
			Score:    8,
			Category: "CLI",
		},
	})
	sm = next.(SettingsModel)
	if !strings.Contains(sm.View(), "245ms") {
		t.Fatalf("expected probe latency badge 245ms in settings View()")
	}
}
