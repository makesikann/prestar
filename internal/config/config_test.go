package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaultConfigAndPresets(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Language != "english" {
		t.Fatalf("expected default language english, got %q", cfg.Language)
	}
	if cfg.LLM.Provider != "gemini" || cfg.LLM.Model != "gemini-3.5-flash-lite" {
		t.Fatalf("expected default gemini/gemini-3.5-flash-lite, got %q/%q", cfg.LLM.Provider, cfg.LLM.Model)
	}
	if !cfg.Defaults.RequireLicense || !cfg.Defaults.RequireCIOrRelease {
		t.Fatalf("expected strict pre-LLM defaults to be enabled")
	}
	if len(cfg.Radars) != 6 {
		t.Fatalf("expected 6 balanced starter presets, got %d", len(cfg.Radars))
	}
	if cfg.LLM.BatchSize != 8 || cfg.LLM.MaxReposPerScan != 48 {
		t.Fatalf("unexpected RPD defaults: batch=%d max=%d", cfg.LLM.BatchSize, cfg.LLM.MaxReposPerScan)
	}
	for _, name := range PresetOrder() {
		if _, ok := cfg.Radars[name]; !ok {
			t.Fatalf("missing preset %q", name)
		}
	}
}

func TestSaveAndLoadDoesNotReinjectDeletedRadars(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.toml")

	cfg := DefaultConfig()
	delete(cfg.Radars, "security-net")
	cfg.Language = "english"

	if err := Save(cfgPath, cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	loaded, gotPath, exists, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if !exists || gotPath != cfgPath {
		t.Fatalf("unexpected load metadata: exists=%v path=%q", exists, gotPath)
	}
	if loaded.Language != "english" {
		t.Fatalf("expected english, got %q", loaded.Language)
	}
	if _, ok := loaded.Radars["security-net"]; ok {
		t.Fatalf("deleted radar security-net was unexpectedly re-injected")
	}
	if len(loaded.Radars) != 5 {
		t.Fatalf("expected 5 radars, got %d", len(loaded.Radars))
	}
}

func TestResolvePathLocalOverridesGlobal(t *testing.T) {
	globalDir := t.TempDir()
	t.Setenv("PRESTAR_CONFIG_DIR", globalDir)

	workDir := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	if err := os.Chdir(workDir); err != nil {
		t.Fatalf("Chdir: %v", err)
	}

	// Without local prestar.toml, resolves to global config path (not yet existing).
	path, exists, err := ResolvePath("")
	if err != nil {
		t.Fatalf("ResolvePath: %v", err)
	}
	wantGlobal := filepath.Join(globalDir, "config.toml")
	if path != wantGlobal || exists {
		t.Fatalf("expected (%q, false), got (%q, %v)", wantGlobal, path, exists)
	}

	// Create ./prestar.toml and verify it takes precedence over global.
	if err := os.WriteFile(LocalConfigName, []byte("language = \"english\"\n"), 0o600); err != nil {
		t.Fatalf("write local config: %v", err)
	}
	path, exists, err = ResolvePath("")
	if err != nil {
		t.Fatalf("ResolvePath local: %v", err)
	}
	if path != LocalConfigName || !exists {
		t.Fatalf("expected (%q, true), got (%q, %v)", LocalConfigName, path, exists)
	}
}

func TestEnvPrecedenceWithoutSecretLeakage(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.toml")

	cfg := DefaultConfig()
	cfg.GitHubToken = "file-gh-token"
	cfg.LLM.GeminiAPIKey = "file-gemini-key"

	t.Setenv("GITHUB_TOKEN", "env-gh-token")
	t.Setenv("GEMINI_API_KEY", "env-gemini-key")

	if got := cfg.EffectiveGitHubToken(); got != "env-gh-token" {
		t.Fatalf("expected env-gh-token, got %q", got)
	}
	if got := cfg.EffectiveAPIKey("gemini"); got != "env-gemini-key" {
		t.Fatalf("expected env-gemini-key, got %q", got)
	}

	if err := Save(cfgPath, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(raw) == "" || contains(string(raw), "env-gh-token") || contains(string(raw), "env-gemini-key") {
		t.Fatalf("environment secret leaked into saved config.toml")
	}
}

func TestSetValueSelectRadarsAndOverrides(t *testing.T) {
	cfg := DefaultConfig()
	if err := cfg.SetValue("provider", "groq"); err != nil {
		t.Fatalf("SetValue provider: %v", err)
	}
	if err := cfg.SetValue("min-score", "8"); err != nil {
		t.Fatalf("SetValue min-score: %v", err)
	}
	if err := cfg.SetValue("provider", "invalid"); err == nil {
		t.Fatalf("expected error for invalid provider")
	}

	if err := cfg.SetValue("llm-batch-size", "10"); err != nil {
		t.Fatalf("SetValue llm-batch-size: %v", err)
	}
	if err := cfg.SetValue("max-repos-per-scan", "60"); err != nil {
		t.Fatalf("SetValue max-repos-per-scan: %v", err)
	}

	rDisabled := cfg.Radars["security-net"]
	rDisabled.Enabled = false
	cfg.Radars["security-net"] = rDisabled

	selected, err := cfg.SelectRadars("")
	if err != nil {
		t.Fatalf("SelectRadars enabled: %v", err)
	}
	if len(selected) != 5 {
		t.Fatalf("expected 5 enabled radars, got %d", len(selected))
	}

	// Explicit disabled radar should still be selectable by name.
	one, err := cfg.SelectRadars("security-net")
	if err != nil || len(one) != 1 || one[0].Name != "security-net" {
		t.Fatalf("expected security-net, got %+v, err=%v", one, err)
	}

	minScoreOverride := 9
	r := cfg.Radars["systems-infra"]
	r.MinScore = &minScoreOverride
	if got := r.EffectiveMinScore(cfg.Defaults); got != 9 {
		t.Fatalf("expected radar override 9, got %d", got)
	}

	// SyncPresets --replace removes legacy v0.1 presets while preserving custom radars.
	cfg.Radars["early-ai-cli"] = RadarConfig{Enabled: true}
	cfg.Radars["my-custom"] = RadarConfig{Enabled: true}
	_, _, removed := cfg.SyncPresets(true)
	if len(removed) != 1 || removed[0] != "early-ai-cli" {
		t.Fatalf("expected early-ai-cli removed, got %v", removed)
	}
	if _, ok := cfg.Radars["my-custom"]; !ok {
		t.Fatalf("custom radar should be preserved")
	}
}

func TestBuildFallbackChainQualityFirstMatrix(t *testing.T) {
	cfg := DefaultConfig()
	cfg.LLM.Provider = "gemini"
	cfg.LLM.FallbackProviders = []string{"groq", "openai"} // exclude ollama for deterministic cloud test
	cfg.LLM.GeminiModels = []string{"gemini-3.5-flash-lite", "gemini-3.1-flash-lite"}
	cfg.LLM.Model = "gemini-3.5-flash-lite"
	cfg.LLM.GroqModels = []string{"llama-3.3-70b-versatile"}

	_, _ = cfg.AddAPIKey("gemini", "gem-key-111111111")
	_, _ = cfg.AddAPIKey("gemini", "gem-key-222222222")
	_, _ = cfg.AddAPIKey("groq", "groq-key-111111111")
	// openai has 0 keys -> must be skipped automatically!

	chain := cfg.BuildFallbackChain()
	if len(chain) != 5 {
		t.Fatalf("expected 5 targets (2 gemini models x 2 keys + 1 groq), got %d: %+v", len(chain), chain)
	}
	wantLabels := []string{
		"gemini/gemini-3.5-flash-lite#1",
		"gemini/gemini-3.5-flash-lite#2",
		"gemini/gemini-3.1-flash-lite#1",
		"gemini/gemini-3.1-flash-lite#2",
		"groq/llama-3.3-70b-versatile#1",
	}
	for i, want := range wantLabels {
		if got := chain[i].Label(); got != want {
			t.Fatalf("step %d: expected %q, got %q", i, want, got)
		}
	}
}

func TestSetPrimaryProviderModelReorderAndCustomOpenAIEndpoint(t *testing.T) {
	cfg := DefaultConfig()
	cfg.LLM.FallbackProviders = []string{"groq", "openai"}

	// Switching primary provider to openai rotates gemini into fallback_providers and drops openai from fallbacks.
	if err := cfg.SetValue("provider", "openai"); err != nil {
		t.Fatalf("SetValue provider: %v", err)
	}
	if cfg.LLM.Provider != "openai" {
		t.Fatalf("expected provider openai, got %q", cfg.LLM.Provider)
	}
	vis := cfg.VisibleFallbackProviders()
	if len(vis) != 2 || vis[0] != "gemini" || vis[1] != "groq" {
		t.Fatalf("expected visible fallbacks [gemini groq], got %v", vis)
	}

	// Even if config.toml manually had primary duplicated in fallback_providers, VisibleFallbackProviders excludes it.
	cfg.LLM.FallbackProviders = []string{"openai", "gemini"}
	vis = cfg.VisibleFallbackProviders()
	if len(vis) != 1 || vis[0] != "gemini" {
		t.Fatalf("expected [gemini], got %v", vis)
	}

	// Reordering models is respected even if LLM.Model previously pointed to the old #1.
	cfg.LLM.Provider = "gemini"
	cfg.LLM.Model = "gemini-3.5-flash-lite"
	cfg.LLM.GeminiModels = []string{"gemini-3.1-flash-lite", "gemini-3.5-flash-lite"}
	effModels := cfg.EffectiveModels("gemini")
	if len(effModels) < 2 || effModels[0] != "gemini-3.1-flash-lite" || effModels[1] != "gemini-3.5-flash-lite" {
		t.Fatalf("EffectiveModels overrode user reorder: %v", effModels)
	}

	// Custom keyless OpenAI-compatible local gateway is included in BuildFallbackChain.
	customCfg := DefaultConfig()
	customCfg.LLM.Provider = "openai"
	customCfg.LLM.FallbackProviders = []string{}
	customCfg.LLM.OpenAIBaseURL = "http://localhost:8787/v1"
	customCfg.LLM.OpenAIModels = []string{"gemini1/models/gemini-3.5-flash-lite"}
	customCfg.LLM.Model = "gemini1/models/gemini-3.5-flash-lite"

	chain := customCfg.BuildFallbackChain()
	if len(chain) != 1 || chain[0].Provider != "openai" || chain[0].KeySource != "custom-url" {
		t.Fatalf("expected 1 custom-url openai target, got %+v", chain)
	}
}

func TestSaveIsAtomicAndLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")

	cfg1 := DefaultConfig()
	cfg1.Language = "turkish"
	if err := Save(cfgPath, cfg1); err != nil {
		t.Fatalf("first Save: %v", err)
	}

	cfg2 := DefaultConfig()
	cfg2.Language = "english"
	if err := Save(cfgPath, cfg2); err != nil {
		t.Fatalf("second Save: %v", err)
	}

	loaded, _, exists, err := Load(cfgPath)
	if err != nil || !exists || loaded.Language != "english" {
		t.Fatalf("expected loaded language english, got exists=%v err=%v lang=%q", exists, err, loaded.Language)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.toml" {
		t.Fatalf("expected only config.toml in dir, got %v", entries)
	}
}

func TestEffectiveGitHubTokenGHCLIFallback(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")

	origLookup := ghTokenLookup
	origTTL := ghTokenRetryTTL
	resetGHTokenCache()
	ghTokenLookup = func() string { return "gho_from_cli_test_1234" }
	t.Cleanup(func() {
		ghTokenLookup = origLookup
		ghTokenRetryTTL = origTTL
		resetGHTokenCache()
	})

	cfg := DefaultConfig()
	if got := cfg.EffectiveGitHubToken(); got != "gho_from_cli_test_1234" {
		t.Fatalf("expected gh-cli token, got %q", got)
	}
	if src := cfg.GitHubTokenSource(); src != "gh-cli" {
		t.Fatalf("expected source gh-cli, got %q", src)
	}

	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(cfgPath, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if contains(string(raw), "gho_from_cli_test_1234") {
		t.Fatalf("gh-cli token leaked into saved config.toml")
	}

	// Empty lookup must NOT stay cached forever; it should retry after ghTokenRetryTTL.
	resetGHTokenCache()
	ghTokenRetryTTL = 10 * time.Millisecond
	calls := 0
	ghTokenLookup = func() string {
		calls++
		if calls == 1 {
			return ""
		}
		return "gho_after_login"
	}
	if got := cfg.EffectiveGitHubToken(); got != "" {
		t.Fatalf("expected empty on first call, got %q", got)
	}
	time.Sleep(20 * time.Millisecond)
	if got := cfg.EffectiveGitHubToken(); got != "gho_after_login" {
		t.Fatalf("expected retry to pick up gh token after TTL, got %q", got)
	}
}

func TestConfigCloneIsolation(t *testing.T) {
	orig := DefaultConfig()
	orig.LLM.FallbackProviders = []string{"groq", "openai"}
	minS := 8
	r := orig.Radars["systems-infra"]
	r.MinScore = &minS
	orig.Radars["systems-infra"] = r

	cp := orig.Clone()
	cp.LLM.FallbackProviders[0] = "anthropic"
	delete(cp.Radars, "systems-infra")
	cp.Radars["new-radar"] = RadarConfig{Enabled: true}

	if orig.LLM.FallbackProviders[0] != "groq" {
		t.Fatalf("Clone mutated original FallbackProviders: %v", orig.LLM.FallbackProviders)
	}
	if _, ok := orig.Radars["systems-infra"]; !ok {
		t.Fatalf("Clone mutated original Radars map")
	}
	if _, ok := orig.Radars["new-radar"]; ok {
		t.Fatalf("Clone leaked new radar into original map")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexString(s, sub) >= 0)
}

func indexString(s, sub string) int {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
