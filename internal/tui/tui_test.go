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

	// Switch to tab 4 (LLM & Fallback): rows 0=test_chain_btn, 1=primary_provider, 2=language, 3=batch_size
	next, _ := sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'4'}})
	sm = next.(SettingsModel)
	for range 3 {
		next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyDown})
		sm = next.(SettingsModel)
	}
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
	next, _ := sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'4'}}) // LLM & Fallback
	sm = next.(SettingsModel)

	// 1) Reorder fallback_providers: focus groq (#2 visible fallback) and press 'u' to move it above gemini (#1)
	sm.focusRowMatch(func(r settingsRow) bool {
		return r.id == "fb_provider" && r.provider == "groq"
	})
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	sm = next.(SettingsModel)

	visFB := sm.Config().VisibleFallbackProviders()
	if len(visFB) != 2 || visFB[0] != "groq" || visFB[1] != "gemini" {
		t.Fatalf("expected groq moved above gemini via 'u', got %v", visFB)
	}
	// Move groq back down with lowercase 'd'
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	sm = next.(SettingsModel)
	visFB = sm.Config().VisibleFallbackProviders()
	if visFB[0] != "gemini" || visFB[1] != "groq" {
		t.Fatalf("expected groq moved back below gemini via 'd', got %v", visFB)
	}

	// 2) Reorder models: switch inspected model provider to gemini (idx 0) and move 2nd model up via 'u' and down via 'd'
	sm.modelProvIdx = 0
	sm.focusRowMatch(func(r settingsRow) bool {
		return r.id == "model_item" && r.provider == "gemini" && r.model == "gemini-3.1-flash-lite"
	})
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	sm = next.(SettingsModel)
	if got := sm.Config().EffectiveModels("gemini")[0]; got != "gemini-3.1-flash-lite" {
		t.Fatalf("expected gemini-3.1-flash-lite at #1 after 'u', got %q", got)
	}
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	sm = next.(SettingsModel)
	if got := sm.Config().EffectiveModels("gemini")[0]; got != "gemini-3.5-flash-lite" {
		t.Fatalf("expected gemini-3.5-flash-lite restored to #1 after 'd', got %q", got)
	}

	// 3) Switch to Tab 3 (API Keys) and reorder stored Gemini keys with 'u' and 'd' (verifying 'd' moves down, NOT deletes!)
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'3'}})
	sm = next.(SettingsModel)
	sm.focusRowMatch(func(r settingsRow) bool {
		return r.id == "stored_key" && r.provider == "gemini" && r.keyIdx == 1
	})
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	sm = next.(SettingsModel)
	stored := sm.Config().ConfigStoredKeys("gemini")
	if len(stored) != 2 || stored[0] != "gem-second-2222" {
		t.Fatalf("expected gem-second-2222 moved to #1 via 'u', got %v", stored)
	}
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	sm = next.(SettingsModel)
	stored = sm.Config().ConfigStoredKeys("gemini")
	if len(stored) != 2 || stored[0] != "gem-first-1111" {
		t.Fatalf("expected 'd' to move key back down without deleting, got %v", stored)
	}

	// Simulate live API probe completion message and verify badge rendering in View()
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

func TestExploreModelInboxSeenAndDismissedTab(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "prestar.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Now().UTC()
	for idx, name := range []string{"org/first", "org/second", "org/third"} {
		if err := st.SaveNewRepo(context.Background(), &store.Repo{
			FullName:       name,
			GitHubID:       int64(idx + 1),
			URL:            "https://github.com/" + name,
			Language:       "Go",
			RepoCreatedAt:  now.Add(-24 * time.Hour),
			RepoPushedAt:   now,
			RadarName:      "devtools-cli",
			LLMScore:       9 - idx,
			VelocityPerDay: float64(10 - idx),
			Status:         store.StatusNew,
			FirstSeenAt:    now,
			LastSeenAt:     now,
			ScoredAt:       &now,
		}); err != nil {
			t.Fatalf("SaveNewRepo(%s): %v", name, err)
		}
	}

	m := NewExploreModel(config.DefaultConfig(), st)
	openedURL := ""
	m.openURL = func(u string) error {
		openedURL = u
		return nil
	}

	next, _ := m.Update(m.loadReposCmd()())
	m = next.(ExploreModel)
	if len(m.repos) != 3 {
		t.Fatalf("expected 3 NEW repos, got %d", len(m.repos))
	}

	// 1) Pressing 'o' opens URL and automatically marks 'new' -> 'seen'
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o'}})
	m = next.(ExploreModel)
	if openedURL != "https://github.com/org/first" {
		t.Fatalf("expected openedURL org/first, got %q", openedURL)
	}
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(ExploreModel)
	}
	gotFirst, _ := st.GetRepo(context.Background(), "org/first")
	if gotFirst.Status != store.StatusSeen || len(m.repos) != 2 {
		t.Fatalf("expected org/first marked seen and 2 remaining in NEW, got status=%q len=%d", gotFirst.Status, len(m.repos))
	}

	// 2) Pressing 'x' dismisses org/second, and switching to tab '4' (DISMISSED) shows it; pressing 'x' there restores it to NEW
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	m = next.(ExploreModel)
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(ExploreModel)
	}
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'4'}})
	m = next.(ExploreModel)
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(ExploreModel)
	}
	if len(m.repos) != 1 || m.repos[0].FullName != "org/second" {
		t.Fatalf("expected org/second in DISMISSED tab, got %+v", m.repos)
	}
	// Restore from DISMISSED with 'x'
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	m = next.(ExploreModel)
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(ExploreModel)
	}
	gotSecond, _ := st.GetRepo(context.Background(), "org/second")
	if gotSecond.Status != store.StatusNew {
		t.Fatalf("expected org/second restored to new, got %q", gotSecond.Status)
	}

	// 3) Switch back to NEW ('1') and press 'A' to mark all remaining new repos as seen
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}})
	m = next.(ExploreModel)
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(ExploreModel)
	}
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'A'}})
	m = next.(ExploreModel)
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(ExploreModel)
	}
	if len(m.repos) != 0 {
		t.Fatalf("expected 0 repos left in NEW after 'A', got %d", len(m.repos))
	}

	// 4) Switch to ALL ('3') and verify all 3 seen repos appear there
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'3'}})
	m = next.(ExploreModel)
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(ExploreModel)
	}
	if len(m.repos) != 3 {
		t.Fatalf("expected all 3 seen repos visible in ALL tab, got %d", len(m.repos))
	}
}

func TestExploreModelSignalsModeViewAndRightPane(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "prestar.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Now().UTC()
	if err := st.SaveNewRepo(context.Background(), &store.Repo{
		FullName:      "org/signals-demo",
		GitHubID:      42,
		URL:           "https://github.com/org/signals-demo",
		Description:   "Fast zero-config CLI",
		Language:      "Go",
		Stars:         55,
		Forks:         7,
		OpenIssues:    3,
		Topics:        []string{"cli", "tui"},
		ReadmeExcerpt: "# signals-demo\n\nA fast Go tool.\nBuilt for speed.",
		RepoCreatedAt: now.Add(-48 * time.Hour),
		RepoPushedAt:  now,
		RadarName:     "devtools-cli",
		Status:        store.StatusNew,
		FirstSeenAt:   now,
		LastSeenAt:    now,
		ScoredAt:      nil,
	}); err != nil {
		t.Fatalf("SaveNewRepo: %v", err)
	}

	cfg := config.DefaultConfig()
	cfg.LLM.Provider = "none"
	m := NewExploreModel(cfg, st)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 35})
	m = next.(ExploreModel)
	next, _ = m.Update(m.loadReposCmd()())
	m = next.(ExploreModel)

	view := m.View()
	for _, want := range []string{"signals", "README Preview:", "cli, tui"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected %q in signals View(), got:\n%s", want, view)
		}
	}
	for _, unwanted := range []string{"mod:no-llm", "[--]", "LLM anahtarı ekleyince", "add an LLM key"} {
		if strings.Contains(view, unwanted) {
			t.Fatalf("unexpected negative framing %q in signals View():\n%s", unwanted, view)
		}
	}

	// Pressing 'm' in signals mode shows informational toast without changing minScore.
	origMin := m.minScore
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
	m = next.(ExploreModel)
	if !strings.Contains(m.toast, "signals mode") || m.minScore != origMin {
		t.Fatalf("expected signals m-key toast and unchanged minScore=%d, got toast=%q minScore=%d", origMin, m.toast, m.minScore)
	}

	// When an LLM key IS configured, unscored repo shows ai:7+, [--] badge, and quiet 'u' hint.
	cfgWithLLM := config.DefaultConfig()
	cfgWithLLM.LLM.Provider = "gemini"
	_, _ = cfgWithLLM.AddAPIKey("gemini", "test-key-123456")
	m.cfg = cfgWithLLM
	viewWithLLM := m.View()
	for _, want := range []string{"ai:7+", "[--]", "Tip: Press 'u' to score this candidate."} {
		if !strings.Contains(viewWithLLM, want) {
			t.Fatalf("expected %q in View() when AI is configured, got:\n%s", want, viewWithLLM)
		}
	}
}

func TestInitWizardDefaultsToNoneWithoutKeys(t *testing.T) {
	for _, envKey := range []string{"GEMINI_API_KEY", "GEMINI_API_KEYS", "OPENAI_API_KEY", "OPENAI_API_KEYS", "GROQ_API_KEY", "GROQ_API_KEYS", "ANTHROPIC_API_KEY", "ANTHROPIC_API_KEYS"} {
		t.Setenv(envKey, "")
	}
	m := NewInitWizardModel(config.DefaultConfig())
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // stepLanguage -> stepProvider
	m = next.(InitWizardModel)
	if m.step != stepProvider {
		t.Fatalf("expected stepProvider, got %v", m.step)
	}
	if got := m.providers[m.cursor]; got != "none" {
		t.Fatalf("expected default provider cursor on 'none' when no keys exist, got %q", got)
	}
}

func TestInitWizardSetPrimaryProviderKeepsGeminiFallback(t *testing.T) {
	cfg := config.DefaultConfig() // default provider = gemini
	m := NewInitWizardModel(cfg)
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // stepLanguage -> stepProvider
	m = next.(InitWizardModel)

	// Move cursor explicitly to "groq"
	for i, p := range m.providers {
		if p == "groq" {
			m.cursor = i
			break
		}
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // stepProvider -> stepRadars
	m = next.(InitWizardModel)

	if m.cfg.LLM.Provider != "groq" {
		t.Fatalf("expected primary provider groq, got %q", m.cfg.LLM.Provider)
	}
	visFB := m.cfg.VisibleFallbackProviders()
	if len(visFB) == 0 || visFB[0] != "gemini" {
		t.Fatalf("expected gemini rotated to first fallback provider, got %v", visFB)
	}
}

func TestExploreModelHandlesScanFinishWhileInSettings(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "prestar.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	m := NewExploreModel(config.DefaultConfig(), st)
	m.scanning = true
	m.inSettings = true
	m.settings = NewSettingsModel("", m.cfg, true)

	next, _ := m.Update(scanFinishedMsg{err: context.Canceled})
	m = next.(ExploreModel)
	if m.scanning {
		t.Fatalf("expected m.scanning=false even when scanFinishedMsg arrives while in settings")
	}
}

func TestExploreModelRound3Polish(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "prestar.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Now().UTC()
	_ = st.SaveNewRepo(context.Background(), &store.Repo{
		FullName: "org/new-item", GitHubID: 1, URL: "https://github.com/org/new-item",
		RepoCreatedAt: now.Add(-24 * time.Hour), RepoPushedAt: now, RadarName: "devtools-cli",
		VelocityPerDay: 5.2, Status: store.StatusNew, FirstSeenAt: now, LastSeenAt: now,
	})
	_ = st.SaveNewRepo(context.Background(), &store.Repo{
		FullName: "org/bm-item", GitHubID: 2, URL: "https://github.com/org/bm-item",
		RepoCreatedAt: now.Add(-24 * time.Hour), RepoPushedAt: now, RadarName: "devtools-cli",
		VelocityPerDay: 3.1, Status: store.StatusBookmarked, FirstSeenAt: now, LastSeenAt: now,
	})

	cfg := config.DefaultConfig()
	cfg.LLM.Provider = "none"
	m := NewExploreModel(cfg, st)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = next.(ExploreModel)
	next, _ = m.Update(m.loadReposCmd()())
	m = next.(ExploreModel)

	// O-2: English velocity unit must be /d, not /g.
	view := m.View()
	if !strings.Contains(view, "(+5.2/d)") || strings.Contains(view, "/g)") {
		t.Fatalf("expected English /d velocity tag in View(), got:\n%s", view)
	}
	// Y-3: 80x24 View height must stay bounded to <= 25 lines.
	if lines := len(strings.Split(view, "\n")); lines > 25 {
		t.Fatalf("expected compact 80x24 View() <= 25 lines, got %d", lines)
	}

	// O-9: 'u' in signals mode shows friendly toast without starting scan.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	m = next.(ExploreModel)
	if m.scanning || !strings.Contains(m.toast, "settings ('c')") {
		t.Fatalf("expected friendly 'u' toast in signals mode, got scanning=%v toast=%q", m.scanning, m.toast)
	}

	// O-7: Switch to BOOKMARKED tab ('2'), press 'A' -> org/new-item MUST remain StatusNew!
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	m = next.(ExploreModel)
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(ExploreModel)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'A'}})
	m = next.(ExploreModel)
	gotNew, _ := st.GetRepo(context.Background(), "org/new-item")
	if gotNew.Status != store.StatusNew {
		t.Fatalf("expected Shift+A on BOOKMARKED tab not to mark unseen NEW item as seen, got %q", gotNew.Status)
	}

	// O-7: Unbookmarking via 'b' returns repo to StatusSeen (not StatusNew).
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	m = next.(ExploreModel)
	gotBM, _ := st.GetRepo(context.Background(), "org/bm-item")
	if gotBM.Status != store.StatusSeen {
		t.Fatalf("expected unbookmarked repo status=seen, got %q", gotBM.Status)
	}

	// O-3: Empty state in signals mode omits min score / 'm' hint.
	emptyPane := m.renderLeftPane(40, 10)
	if strings.Contains(emptyPane, "min score") {
		t.Fatalf("expected signals/BOOKMARKED empty state to omit min score hint, got %q", emptyPane)
	}
}

func TestSettingsModelConfirmProbesAndStarsValidation(t *testing.T) {
	if isValidGitHubStarsRange("50-200") {
		t.Fatalf("expected 50-200 to be rejected")
	}
	for _, valid := range []string{"", "100", "50..200", ">=50", "<=200", "10..*"} {
		if !isValidGitHubStarsRange(valid) {
			t.Fatalf("expected %q to be valid", valid)
		}
	}

	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.DefaultConfig()
	_, _ = cfg.AddAPIKey("gemini", "gem-key-first-1111")
	_, _ = cfg.AddAPIKey("gemini", "gem-key-second-2222")
	sm := NewSettingsModel(cfgPath, cfg, false)
	sm.probeStatuses["gemini/gemini-3.5-flash-lite#1"] = llm.ProbeResult{OK: true}
	sm.keyProbeStatuses["gemini#1"] = llm.ProbeResult{OK: true}

	// O-4: Deleting a key requires pressing delete/x TWICE.
	next, _ := sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'3'}}) // API Keys
	sm = next.(SettingsModel)
	sm.focusRowMatch(func(r settingsRow) bool { return r.id == "stored_key" && r.provider == "gemini" && r.keyIdx == 0 })
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	sm = next.(SettingsModel)
	if len(sm.Config().ConfigStoredKeys("gemini")) != 2 {
		t.Fatalf("expected first 'x' to ask for confirmation without deleting")
	}
	next, _ = sm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	sm = next.(SettingsModel)
	if len(sm.Config().ConfigStoredKeys("gemini")) != 1 {
		t.Fatalf("expected second 'x' to delete key")
	}

	// O-5: Deleting key must clear stale probe badges for gemini.
	if len(sm.keyProbeStatuses) != 0 || len(sm.probeStatuses) != 0 {
		t.Fatalf("expected gemini probe statuses cleared after deletion, got %v / %v", sm.probeStatuses, sm.keyProbeStatuses)
	}
}
