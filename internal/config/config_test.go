package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfigAndPresets(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Language != "turkish" {
		t.Fatalf("expected default language turkish, got %q", cfg.Language)
	}
	if cfg.LLM.Provider != "gemini" {
		t.Fatalf("expected default provider gemini, got %q", cfg.LLM.Provider)
	}
	if !cfg.Defaults.RequireLicense || !cfg.Defaults.RequireCIOrRelease {
		t.Fatalf("expected strict pre-LLM defaults to be enabled")
	}
	if len(cfg.Radars) != 3 {
		t.Fatalf("expected 3 starter presets, got %d", len(cfg.Radars))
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
	delete(cfg.Radars, "devtools-watch")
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
	if _, ok := loaded.Radars["devtools-watch"]; ok {
		t.Fatalf("deleted radar devtools-watch was unexpectedly re-injected")
	}
	if len(loaded.Radars) != 2 {
		t.Fatalf("expected 2 radars, got %d", len(loaded.Radars))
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

	selected, err := cfg.SelectRadars("")
	if err != nil {
		t.Fatalf("SelectRadars enabled: %v", err)
	}
	if len(selected) != 2 {
		t.Fatalf("expected 2 enabled radars, got %d", len(selected))
	}

	// Explicit disabled radar should still be selectable by name.
	one, err := cfg.SelectRadars("devtools-watch")
	if err != nil || len(one) != 1 || one[0].Name != "devtools-watch" {
		t.Fatalf("expected devtools-watch, got %+v, err=%v", one, err)
	}

	minScoreOverride := 9
	r := cfg.Radars["early-ai-cli"]
	r.MinScore = &minScoreOverride
	if got := r.EffectiveMinScore(cfg.Defaults); got != 9 {
		t.Fatalf("expected radar override 9, got %d", got)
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
