package config

import (
	"fmt"
	"os"
	"strings"
)

// AllProviders lists the supported LLM providers in canonical UI order.
func AllProviders() []string {
	return []string{"gemini", "groq", "openai", "anthropic", "ollama"}
}

// DefaultFallbackProviders returns the default secondary provider order.
func DefaultFallbackProviders() []string {
	return []string{"groq", "openai", "anthropic", "ollama"}
}

// DefaultProviderModels returns verified model fallback chains per provider.
// Gemini order is calibrated to live Google AI Studio Dec 2026 quotas:
// 3.5-flash-lite (500 RPD) -> 3.1-flash-lite (500 RPD) -> 3.8/3.6/2.5 -> Gemma 4 (14.4K RPD).
func DefaultProviderModels(provider string) []string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "gemini":
		return []string{
			"gemini-3.5-flash-lite",
			"gemini-3.1-flash-lite",
			"gemini-3.8-flash",
			"gemini-3.6-flash",
			"gemini-2.5-flash-lite",
			"gemma-4-31b-it",
			"gemma-4-26b-a4b-it",
		}
	case "groq":
		return []string{
			"llama-3.3-70b-versatile",
			"llama-3.1-8b-instant",
		}
	case "openai":
		return []string{
			"gpt-4o-mini",
		}
	case "anthropic":
		return []string{
			"claude-3-5-haiku-latest",
		}
	case "ollama":
		return []string{
			"qwen2.5:7b",
		}
	default:
		return nil
	}
}

// KnownModelCatalog returns the full selectable model catalog for a provider in the TUI Settings Studio.
func KnownModelCatalog(provider string) []string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "gemini":
		return []string{
			"gemini-3.5-flash-lite",
			"gemini-3.1-flash-lite",
			"gemini-3.8-flash",
			"gemini-3.6-flash",
			"gemini-2.5-flash-lite",
			"gemini-2.5-flash",
			"gemini-4-hydrogen",
			"gemini-helium",
			"gemma-4-31b-it",
			"gemma-4-26b-a4b-it",
		}
	case "groq":
		return []string{
			"llama-3.3-70b-versatile",
			"llama-3.1-8b-instant",
		}
	case "openai":
		return []string{
			"gpt-4o-mini",
			"gpt-4.1-mini",
			"gpt-4o",
		}
	case "anthropic":
		return []string{
			"claude-3-5-haiku-latest",
			"claude-3-7-sonnet-latest",
		}
	case "ollama":
		return []string{
			"qwen2.5:7b",
			"qwen3:8b",
			"llama3.2:3b",
		}
	default:
		return nil
	}
}

// ModelQuotaHint returns a human-readable quota/capability badge for known models.
func ModelQuotaHint(provider, model string) string {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "gemini-3.5-flash-lite":
		return "500 RPD · 15 RPM · 250K TPM (Önerilen)"
	case "gemini-3.1-flash-lite":
		return "500 RPD · 15 RPM · 250K TPM"
	case "gemini-3.8-flash":
		return "20 RPD · 5 RPM · 250K TPM"
	case "gemini-3.6-flash":
		return "20 RPD · 5 RPM · 250K TPM"
	case "gemini-4-hydrogen", "gemini-helium":
		return "20 RPD · 5 RPM · 250K TPM"
	case "gemini-2.5-flash-lite":
		return "20 RPD · 10 RPM · 250K TPM"
	case "gemini-2.5-flash":
		return "20 RPD · Eski Varsayılan"
	case "gemma-4-31b-it", "gemma-4-26b-a4b-it":
		return "14.4K RPD · 30 RPM · 16K TPM"
	case "llama-3.3-70b-versatile":
		return "Groq 70B Hızlı"
	case "llama-3.1-8b-instant":
		return "Groq 8B Yüksek Kota"
	case "gpt-4o-mini", "gpt-4.1-mini":
		return "OpenAI Ekonomik"
	case "claude-3-5-haiku-latest":
		return "Anthropic Haiku"
	default:
		if strings.EqualFold(provider, "ollama") {
			return "Lokal Ollama (Kota Yok)"
		}
		return "Özel Model"
	}
}

// KeyEntry represents a resolved API key with its origin ("env" or "config").
type KeyEntry struct {
	Key    string
	Source string
}

// FallbackTarget represents one concrete (Provider, Model, APIKey) execution step.
type FallbackTarget struct {
	Provider  string
	Model     string
	APIKey    string
	KeySource string // "env" | "config" | "local"
	KeyIndex  int    // 1-based index within the provider's key pool
	TotalKeys int
	BaseURL   string
}

// MaskedKey returns a redacted preview of the target's API key.
func (t FallbackTarget) MaskedKey() string {
	if t.Provider == "ollama" {
		return "lokal"
	}
	return MaskSecret(t.APIKey)
}

// Label returns a concise identifier like "gemini/gemini-3.5-flash-lite#1".
func (t FallbackTarget) Label() string {
	if t.Provider == "ollama" {
		return fmt.Sprintf("%s/%s", t.Provider, t.Model)
	}
	return fmt.Sprintf("%s/%s#%d", t.Provider, t.Model, t.KeyIndex)
}

// MaskSecret redacts an API token/secret for safe terminal and TUI display.
func MaskSecret(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "(ayarlanmadı)"
	}
	if len(s) <= 8 {
		return "****"
	}
	return s[:4] + "..." + s[len(s)-4:]
}

// EffectiveAPIKeys returns the ordered, deduplicated API key pool for a provider (Env > Config).
func (c *Config) EffectiveAPIKeys(provider string) []KeyEntry {
	p := strings.ToLower(strings.TrimSpace(provider))
	var multiEnv, singleEnv, legacySingle string
	var cfgSlice []string

	switch p {
	case "gemini":
		multiEnv = os.Getenv("GEMINI_API_KEYS")
		singleEnv = os.Getenv("GEMINI_API_KEY")
		legacySingle = c.LLM.GeminiAPIKey
		cfgSlice = c.LLM.GeminiAPIKeys
	case "openai":
		multiEnv = os.Getenv("OPENAI_API_KEYS")
		singleEnv = os.Getenv("OPENAI_API_KEY")
		legacySingle = c.LLM.OpenAIAPIKey
		cfgSlice = c.LLM.OpenAIAPIKeys
	case "groq":
		multiEnv = os.Getenv("GROQ_API_KEYS")
		singleEnv = os.Getenv("GROQ_API_KEY")
		legacySingle = c.LLM.GroqAPIKey
		cfgSlice = c.LLM.GroqAPIKeys
	case "anthropic":
		multiEnv = os.Getenv("ANTHROPIC_API_KEYS")
		singleEnv = os.Getenv("ANTHROPIC_API_KEY")
		legacySingle = c.LLM.AnthropicAPIKey
		cfgSlice = c.LLM.AnthropicAPIKeys
	default:
		return nil
	}

	seen := make(map[string]struct{})
	var out []KeyEntry
	add := func(raw, source string) {
		k := strings.TrimSpace(raw)
		if k == "" {
			return
		}
		if _, dup := seen[k]; dup {
			return
		}
		seen[k] = struct{}{}
		out = append(out, KeyEntry{Key: k, Source: source})
	}

	for _, part := range strings.Split(multiEnv, ",") {
		add(part, "env")
	}
	add(singleEnv, "env")
	add(legacySingle, "config")
	for _, k := range cfgSlice {
		add(k, "config")
	}
	return out
}

// ConfigStoredKeys returns only the keys persisted in config.toml for a provider (excluding env vars).
func (c *Config) ConfigStoredKeys(provider string) []string {
	p := strings.ToLower(strings.TrimSpace(provider))
	var legacySingle string
	var cfgSlice []string
	switch p {
	case "gemini":
		legacySingle, cfgSlice = c.LLM.GeminiAPIKey, c.LLM.GeminiAPIKeys
	case "openai":
		legacySingle, cfgSlice = c.LLM.OpenAIAPIKey, c.LLM.OpenAIAPIKeys
	case "groq":
		legacySingle, cfgSlice = c.LLM.GroqAPIKey, c.LLM.GroqAPIKeys
	case "anthropic":
		legacySingle, cfgSlice = c.LLM.AnthropicAPIKey, c.LLM.AnthropicAPIKeys
	default:
		return nil
	}
	var raw []string
	if strings.TrimSpace(legacySingle) != "" {
		raw = append(raw, strings.TrimSpace(legacySingle))
	}
	raw = append(raw, cfgSlice...)
	return dedupeStrings(raw)
}

func (c *Config) setConfigStoredKeys(provider string, keys []string) error {
	clean := dedupeStrings(keys)
	primary := ""
	var extras []string
	if len(clean) > 0 {
		primary = clean[0]
		if len(clean) > 1 {
			extras = clean[1:]
		}
	}
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "gemini":
		c.LLM.GeminiAPIKey = primary
		c.LLM.GeminiAPIKeys = extras
	case "openai":
		c.LLM.OpenAIAPIKey = primary
		c.LLM.OpenAIAPIKeys = extras
	case "groq":
		c.LLM.GroqAPIKey = primary
		c.LLM.GroqAPIKeys = extras
	case "anthropic":
		c.LLM.AnthropicAPIKey = primary
		c.LLM.AnthropicAPIKeys = extras
	default:
		return fmt.Errorf("desteklenmeyen anahtar sağlayıcısı: %q", provider)
	}
	return nil
}

// AddAPIKey appends a new API key to a provider's persisted pool in config.toml.
func (c *Config) AddAPIKey(provider, key string) (bool, error) {
	k := strings.TrimSpace(key)
	if k == "" {
		return false, fmt.Errorf("API anahtarı boş olamaz")
	}
	existing := c.ConfigStoredKeys(provider)
	for _, cur := range existing {
		if cur == k {
			return false, nil
		}
	}
	existing = append(existing, k)
	if err := c.setConfigStoredKeys(provider, existing); err != nil {
		return false, err
	}
	return true, nil
}

// RemoveAPIKeyAt removes the config-stored key at idx (0-based).
func (c *Config) RemoveAPIKeyAt(provider string, idx int) error {
	existing := c.ConfigStoredKeys(provider)
	if idx < 0 || idx >= len(existing) {
		return fmt.Errorf("geçersiz anahtar indeksi: %d", idx)
	}
	next := append([]string{}, existing[:idx]...)
	next = append(next, existing[idx+1:]...)
	return c.setConfigStoredKeys(provider, next)
}

// MoveAPIKey shifts a config-stored key up (-1) or down (+1) in rotation priority.
func (c *Config) MoveAPIKey(provider string, idx, delta int) bool {
	existing := c.ConfigStoredKeys(provider)
	target := idx + delta
	if idx < 0 || idx >= len(existing) || target < 0 || target >= len(existing) {
		return false
	}
	existing[idx], existing[target] = existing[target], existing[idx]
	_ = c.setConfigStoredKeys(provider, existing)
	return true
}

// ClearAPIKeys clears all config-stored API keys for a provider.
func (c *Config) ClearAPIKeys(provider string) error {
	return c.setConfigStoredKeys(provider, nil)
}

// EffectiveModels returns the ordered, deduplicated model chain for a provider.
func (c *Config) EffectiveModels(provider string) []string {
	p := strings.ToLower(strings.TrimSpace(provider))
	var configured []string
	switch p {
	case "gemini":
		configured = c.LLM.GeminiModels
	case "groq":
		configured = c.LLM.GroqModels
	case "openai":
		configured = c.LLM.OpenAIModels
	case "anthropic":
		configured = c.LLM.AnthropicModels
	case "ollama":
		configured = c.LLM.OllamaModels
	}

	var list []string
	if len(configured) > 0 {
		// Respect exact user-configured ordering so priority moves (K/J, u/d) are never overridden.
		list = append(list, configured...)
		if strings.EqualFold(c.LLM.Provider, p) {
			m := strings.TrimSpace(c.LLM.Model)
			if m != "" && !isForeignStockDefault(p, m) {
				list = append(list, m)
			}
		}
	} else {
		if strings.EqualFold(c.LLM.Provider, p) {
			m := strings.TrimSpace(c.LLM.Model)
			if m != "" && !isForeignStockDefault(p, m) {
				list = append(list, m)
			}
		}
		list = append(list, DefaultProviderModels(p)...)
	}
	return dedupeStrings(list)
}

// VisibleFallbackProviders returns active secondary fallback providers excluding the current primary provider.
func (c *Config) VisibleFallbackProviders() []string {
	primary := strings.ToLower(strings.TrimSpace(c.LLM.Provider))
	var raw []string
	if c.LLM.FallbackProviders != nil {
		raw = c.LLM.FallbackProviders
	} else {
		raw = DefaultFallbackProviders()
	}
	var out []string
	for _, p := range dedupeStrings(raw) {
		pl := strings.ToLower(p)
		if pl == primary || pl == "" || pl == "none" {
			continue
		}
		switch pl {
		case "gemini", "groq", "openai", "anthropic", "ollama":
			out = append(out, pl)
		}
	}
	return out
}

// SetPrimaryProvider switches the primary provider cleanly, rotating the previous primary
// into FallbackProviders and removing the new primary from FallbackProviders.
func (c *Config) SetPrimaryProvider(newProvider string) {
	oldP := strings.ToLower(strings.TrimSpace(c.LLM.Provider))
	newP := strings.ToLower(strings.TrimSpace(newProvider))
	fb := c.VisibleFallbackProviders()

	var updatedFB []string
	if oldP != "" && oldP != "none" && oldP != newP {
		updatedFB = append(updatedFB, oldP)
	}
	for _, p := range fb {
		if p != newP && p != oldP {
			updatedFB = append(updatedFB, p)
		}
	}
	c.LLM.Provider = newP
	c.LLM.FallbackProviders = dedupeStrings(updatedFB)
	if newP != "" && newP != "none" {
		models := c.EffectiveModels(newP)
		if len(models) > 0 {
			c.LLM.Model = models[0]
		}
	}
}

// SetProviderModels replaces the model chain for a provider (and syncs LLM.Model if primary).
func (c *Config) SetProviderModels(provider string, models []string) error {
	p := strings.ToLower(strings.TrimSpace(provider))
	clean := dedupeStrings(models)
	switch p {
	case "gemini":
		c.LLM.GeminiModels = clean
	case "groq":
		c.LLM.GroqModels = clean
	case "openai":
		c.LLM.OpenAIModels = clean
	case "anthropic":
		c.LLM.AnthropicModels = clean
	case "ollama":
		c.LLM.OllamaModels = clean
	default:
		return fmt.Errorf("desteklenmeyen sağlayıcı: %q", provider)
	}
	if strings.EqualFold(c.LLM.Provider, p) && len(clean) > 0 {
		c.LLM.Model = clean[0]
	}
	return nil
}

// OrderedProviders returns primary provider followed by deduplicated fallback_providers.
func (c *Config) OrderedProviders() []string {
	primary := strings.ToLower(strings.TrimSpace(c.LLM.Provider))
	if primary == "" || primary == "none" {
		return nil
	}
	raw := []string{primary}
	if c.LLM.FallbackProviders != nil {
		raw = append(raw, c.LLM.FallbackProviders...)
	} else {
		raw = append(raw, DefaultFallbackProviders()...)
	}
	var valid []string
	for _, p := range dedupeStrings(raw) {
		pl := strings.ToLower(p)
		switch pl {
		case "gemini", "groq", "openai", "anthropic", "ollama":
			valid = append(valid, pl)
		}
	}
	return valid
}

// BuildFallbackChain builds the Quality-First 3D fallback matrix:
// Provider -> Model -> API Key (rotates all keys on the best model before dropping to the next model).
func (c *Config) BuildFallbackChain() []FallbackTarget {
	if c == nil {
		return nil
	}
	providers := c.OrderedProviders()
	if len(providers) == 0 {
		return nil
	}

	var chain []FallbackTarget
	for _, prov := range providers {
		models := c.EffectiveModels(prov)
		if len(models) == 0 {
			continue
		}

		if prov == "ollama" {
			base := strings.TrimRight(c.EffectiveOllamaEndpoint(), "/")
			for _, m := range models {
				chain = append(chain, FallbackTarget{
					Provider:  "ollama",
					Model:     m,
					KeySource: "local",
					KeyIndex:  1,
					TotalKeys: 1,
					BaseURL:   base,
				})
			}
			continue
		}

		keys := c.EffectiveAPIKeys(prov)
		// Allow custom local/self-hosted OpenAI-compatible gateways even without an API key.
		if len(keys) == 0 && prov == "openai" && isCustomOpenAIEndpoint(c.LLM.OpenAIBaseURL) {
			keys = []KeyEntry{{Key: "", Source: "custom-url"}}
		}
		if len(keys) == 0 {
			// Skip unconfigured cloud fallback providers automatically.
			continue
		}

		baseURL := ""
		switch prov {
		case "gemini":
			baseURL = "https://generativelanguage.googleapis.com/v1beta"
		case "groq":
			baseURL = "https://api.groq.com/openai/v1"
		case "openai":
			baseURL = strings.TrimRight(strings.TrimSpace(c.LLM.OpenAIBaseURL), "/")
			if baseURL == "" {
				baseURL = "https://api.openai.com/v1"
			}
		case "anthropic":
			baseURL = "https://api.anthropic.com/v1"
		}

		for _, m := range models {
			for idx, ke := range keys {
				chain = append(chain, FallbackTarget{
					Provider:  prov,
					Model:     m,
					APIKey:    ke.Key,
					KeySource: ke.Source,
					KeyIndex:  idx + 1,
					TotalKeys: len(keys),
					BaseURL:   baseURL,
				})
			}
		}
	}
	return chain
}

func isCustomOpenAIEndpoint(rawURL string) bool {
	u := strings.ToLower(strings.TrimSpace(rawURL))
	return u != "" && !strings.Contains(u, "api.openai.com")
}

func isForeignStockDefault(provider, model string) bool {
	foreign := map[string]string{
		"gemini-3.5-flash-lite":   "gemini",
		"gemini-2.5-flash":        "gemini",
		"gpt-4o-mini":             "openai",
		"llama-3.3-70b-versatile": "groq",
		"claude-3-5-haiku-latest": "anthropic",
		"qwen2.5:7b":              "ollama",
	}
	if owner, ok := foreign[model]; ok && owner != provider {
		return true
	}
	return false
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	var out []string
	for _, s := range in {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}
