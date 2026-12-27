package config

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/makesikann/prestar/internal/i18n"
	"github.com/pelletier/go-toml/v2"
)

const LocalConfigName = "prestar.toml"

// Config, prestar için tüm global, LLM, filtreleme ve radar ayarlarını tutar.
type Config struct {
	Language    string                 `toml:"language"`
	GitHubToken string                 `toml:"github_token"`
	DBPath      string                 `toml:"db_path"`
	LLM         LLMConfig              `toml:"llm"`
	Defaults    DefaultsConfig         `toml:"defaults"`
	Radars      map[string]RadarConfig `toml:"radars"`
}

// LLMConfig, puanlama sağlayıcısını, 3D yedekleme matrisini, RPD toplu işleme ve eşzamanlılık ayarlarını yapılandırır.
type LLMConfig struct {
	Provider              string   `toml:"provider"`
	FallbackProviders     []string `toml:"fallback_providers,omitempty"`
	Model                 string   `toml:"model"`
	Concurrency           int      `toml:"concurrency"`
	BatchSize             int      `toml:"batch_size"`
	MaxReposPerScan       int      `toml:"max_repos_per_scan"`
	RequestDelayMs        int      `toml:"request_delay_ms"`
	SaveUnscoredOnFailure bool     `toml:"save_unscored_on_failure"`

	GeminiModels    []string `toml:"gemini_models,omitempty"`
	GroqModels      []string `toml:"groq_models,omitempty"`
	OpenAIModels    []string `toml:"openai_models,omitempty"`
	AnthropicModels []string `toml:"anthropic_models,omitempty"`
	OllamaModels    []string `toml:"ollama_models,omitempty"`

	GeminiAPIKey     string   `toml:"gemini_api_key"`
	GeminiAPIKeys    []string `toml:"gemini_api_keys,omitempty"`
	OpenAIAPIKey     string   `toml:"openai_api_key"`
	OpenAIAPIKeys    []string `toml:"openai_api_keys,omitempty"`
	OpenAIBaseURL    string   `toml:"openai_base_url"`
	GroqAPIKey       string   `toml:"groq_api_key"`
	GroqAPIKeys      []string `toml:"groq_api_keys,omitempty"`
	AnthropicAPIKey  string   `toml:"anthropic_api_key"`
	AnthropicAPIKeys []string `toml:"anthropic_api_keys,omitempty"`
	OllamaEndpoint   string   `toml:"ollama_endpoint"`
}

// DefaultsConfig, LLM öncesi global filtre ve puanlama eşiklerini tanımlar.
type DefaultsConfig struct {
	MinScore           int  `toml:"min_score"`
	MinReadmeChars     int  `toml:"min_readme_chars"`
	ReadmeMaxChars     int  `toml:"readme_max_chars"`
	RequireLicense     bool `toml:"require_license"`
	RequireCIOrRelease bool `toml:"require_ci_or_release"`
}

// RadarConfig, adlandırılmış bir GitHub arama ve puanlama profilini tanımlar.
type RadarConfig struct {
	Enabled           bool     `toml:"enabled"`
	Description       string   `toml:"description"`
	Keywords          []string `toml:"keywords"`
	ExcludeKeywords   []string `toml:"exclude_keywords,omitempty"`
	Topics            []string `toml:"topics,omitempty"`
	Languages         []string `toml:"languages"`
	Stars             string   `toml:"stars"`
	PushedWithinDays  int      `toml:"pushed_within_days"`
	CreatedWithinDays int      `toml:"created_within_days,omitempty"`
	GoodFirstIssues   bool     `toml:"good_first_issues,omitempty"`
	HelpWantedIssues  bool     `toml:"help_wanted_issues,omitempty"`
	SearchSort        string   `toml:"search_sort,omitempty"`
	BatchSize         int      `toml:"batch_size"`
	Prompt            string   `toml:"prompt"`

	MinScore           *int  `toml:"min_score,omitempty"`
	MinReadmeChars     *int  `toml:"min_readme_chars,omitempty"`
	ReadmeMaxChars     *int  `toml:"readme_max_chars,omitempty"`
	RequireLicense     *bool `toml:"require_license,omitempty"`
	RequireCIOrRelease *bool `toml:"require_ci_or_release,omitempty"`
}

// NamedRadar, bir radar profil adını yapılandırmasıyla eşleştirir.
type NamedRadar struct {
	Name  string
	Radar RadarConfig
}

func (r RadarConfig) EffectiveMinScore(d DefaultsConfig) int {
	if r.MinScore != nil {
		return *r.MinScore
	}
	return d.MinScore
}

func (r RadarConfig) EffectiveMinReadmeChars(d DefaultsConfig) int {
	if r.MinReadmeChars != nil {
		return *r.MinReadmeChars
	}
	return d.MinReadmeChars
}

func (r RadarConfig) EffectiveReadmeMaxChars(d DefaultsConfig) int {
	if r.ReadmeMaxChars != nil {
		return *r.ReadmeMaxChars
	}
	return d.ReadmeMaxChars
}

func (r RadarConfig) EffectiveRequireLicense(d DefaultsConfig) bool {
	if r.RequireLicense != nil {
		return *r.RequireLicense
	}
	return d.RequireLicense
}

func (r RadarConfig) EffectiveRequireCIOrRelease(d DefaultsConfig) bool {
	if r.RequireCIOrRelease != nil {
		return *r.RequireCIOrRelease
	}
	return d.RequireCIOrRelease
}

func (r RadarConfig) EffectiveBatchSize() int {
	if r.BatchSize <= 0 {
		return 50
	}
	if r.BatchSize > 100 {
		return 100
	}
	return r.BatchSize
}

func baseDefaults() *Config {
	return &Config{
		Language: i18n.LangEnglish,
		LLM: LLMConfig{
			Provider:              "gemini",
			FallbackProviders:     DefaultFallbackProviders(),
			Model:                 "gemini-3.5-flash-lite",
			Concurrency:           1,
			BatchSize:             8,
			MaxReposPerScan:       48,
			RequestDelayMs:        1200,
			SaveUnscoredOnFailure: true,
			GeminiModels:          DefaultProviderModels("gemini"),
			GroqModels:            DefaultProviderModels("groq"),
			OpenAIModels:          DefaultProviderModels("openai"),
			AnthropicModels:       DefaultProviderModels("anthropic"),
			OllamaModels:          DefaultProviderModels("ollama"),
			OpenAIBaseURL:         "https://api.openai.com/v1",
			OllamaEndpoint:        "http://localhost:11434/v1",
		},
		Defaults: DefaultsConfig{
			MinScore:           7,
			MinReadmeChars:     250,
			ReadmeMaxChars:     2400,
			RequireLicense:     true,
			RequireCIOrRelease: true,
		},
		Radars: nil,
	}
}

// DefaultConfig, başlangıç radar ön ayarlarıyla doldurulmuş yeni bir yapılandırma döndürür.
func DefaultConfig() *Config {
	cfg := baseDefaults()
	cfg.Radars = Presets()
	return cfg
}

// GlobalDir, ~/.config/prestar dizinini döndürür (ayarlanmışsa PRESTAR_CONFIG_DIR değerini kullanır).
func GlobalDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv("PRESTAR_CONFIG_DIR")); override != "" {
		return override, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf(i18n.T("cannot resolve home directory: %w", "ev dizini çözümlenemedi: %w"), err)
	}
	return filepath.Join(home, ".config", "prestar"), nil
}

// GlobalConfigPath, ~/.config/prestar/config.toml yolunu döndürür.
func GlobalConfigPath() (string, error) {
	dir, err := GlobalDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.toml"), nil
}

// DefaultDBPath, ~/.config/prestar/prestar.db yolunu döndürür.
func DefaultDBPath() (string, error) {
	dir, err := GlobalDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "prestar.db"), nil
}

// ResolvePath, hangi yapılandırma dosyasının kullanılacağını belirler: açıkça belirtilen > ./prestar.toml > global.
func ResolvePath(explicitPath string) (string, bool, error) {
	if strings.TrimSpace(explicitPath) != "" {
		_, err := os.Stat(explicitPath)
		if err == nil {
			return explicitPath, true, nil
		}
		if os.IsNotExist(err) {
			return explicitPath, false, nil
		}
		return "", false, fmt.Errorf(i18n.T("cannot check config file %q: %w", "yapılandırma dosyası kontrol edilemedi %q: %w"), explicitPath, err)
	}

	if _, err := os.Stat(LocalConfigName); err == nil {
		return LocalConfigName, true, nil
	} else if !os.IsNotExist(err) {
		return "", false, fmt.Errorf(i18n.T("cannot check local config file %q: %w", "yerel yapılandırma dosyası kontrol edilemedi %q: %w"), LocalConfigName, err)
	}

	globalPath, err := GlobalConfigPath()
	if err != nil {
		return "", false, err
	}
	if _, err := os.Stat(globalPath); err == nil {
		return globalPath, true, nil
	} else if os.IsNotExist(err) {
		return globalPath, false, nil
	} else {
		return "", false, fmt.Errorf(i18n.T("cannot check global config file %q: %w", "global yapılandırma dosyası kontrol edilemedi %q: %w"), globalPath, err)
	}
}

// Load, yapılandırmayı diskten okur; dosya yoksa DefaultConfig döndürür.
func Load(explicitPath string) (*Config, string, bool, error) {
	path, exists, err := ResolvePath(explicitPath)
	if err != nil {
		return nil, "", false, err
	}
	if !exists {
		return DefaultConfig(), path, false, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, path, true, fmt.Errorf(i18n.T("cannot read config %q: %w", "yapılandırma okunamadı %q: %w"), path, err)
	}

	cfg := baseDefaults()
	if err := toml.Unmarshal(data, cfg); err != nil {
		return nil, path, true, fmt.Errorf(i18n.T("cannot parse config %q: %w", "yapılandırma ayrıştırılamadı %q: %w"), path, err)
	}
	if cfg.Radars == nil {
		cfg.Radars = map[string]RadarConfig{}
	}
	if cfg.LLM.Concurrency <= 0 {
		cfg.LLM.Concurrency = 2
	}
	if cfg.LLM.BatchSize <= 0 {
		cfg.LLM.BatchSize = 8
	} else if cfg.LLM.BatchSize > 15 {
		cfg.LLM.BatchSize = 15
	}
	if cfg.LLM.MaxReposPerScan < 0 {
		cfg.LLM.MaxReposPerScan = 48
	}
	if cfg.LLM.RequestDelayMs < 0 {
		cfg.LLM.RequestDelayMs = 500
	}
	if cfg.Defaults.MinScore <= 0 {
		cfg.Defaults.MinScore = 7
	}
	if cfg.Defaults.MinReadmeChars < 0 {
		cfg.Defaults.MinReadmeChars = 250
	}
	if cfg.Defaults.ReadmeMaxChars <= 0 {
		cfg.Defaults.ReadmeMaxChars = 2400
	}
	return cfg, path, true, nil
}

// Save, yapılandırmayı TOML olarak diske atomik şekilde yazar.
func Save(path string, cfg *Config) error {
	if cfg == nil {
		return errors.New(i18n.T("cannot save nil config", "boş (nil) yapılandırma kaydedilemez"))
	}
	dir := filepath.Dir(path)
	if dir == "" {
		dir = "."
	}
	if dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf(i18n.T("cannot create config directory %q: %w", "yapılandırma dizini oluşturulamadı %q: %w"), dir, err)
		}
	}
	data, err := toml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf(i18n.T("cannot serialize config: %w", "yapılandırma serileştirilemedi: %w"), err)
	}

	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf(i18n.T("cannot write config %q: %w", "yapılandırma yazılamadı %q: %w"), path, err)
	}
	tmpName := tmp.Name()
	renamed := false
	defer func() {
		if !renamed {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf(i18n.T("cannot write config %q: %w", "yapılandırma yazılamadı %q: %w"), path, err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf(i18n.T("cannot write config %q: %w", "yapılandırma yazılamadı %q: %w"), path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf(i18n.T("cannot write config %q: %w", "yapılandırma yazılamadı %q: %w"), path, err)
	}
	_ = os.Chmod(tmpName, 0o600)
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf(i18n.T("cannot write config %q: %w", "yapılandırma yazılamadı %q: %w"), path, err)
	}
	renamed = true
	return nil
}

var (
	ghTokenMu        sync.Mutex
	ghTokenCached    string
	ghTokenCheckedAt time.Time
	ghTokenRetryTTL  = 10 * time.Second
	ghTokenLookup    = defaultGHTokenLookup
)

func resetGHTokenCache() {
	ghTokenMu.Lock()
	ghTokenCached = ""
	ghTokenCheckedAt = time.Time{}
	ghTokenMu.Unlock()
}

func defaultGHTokenLookup() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gh", "auth", "token").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// EffectiveGitHubToken resolves GITHUB_TOKEN > GH_TOKEN > config.github_token > `gh auth token`.
// Non-empty gh CLI tokens are cached for the process; empty results are retried after ghTokenRetryTTL.
func (c *Config) EffectiveGitHubToken() string {
	if v := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv("GH_TOKEN")); v != "" {
		return v
	}
	if v := strings.TrimSpace(c.GitHubToken); v != "" {
		return v
	}
	ghTokenMu.Lock()
	defer ghTokenMu.Unlock()
	if ghTokenCached != "" {
		return ghTokenCached
	}
	if !ghTokenCheckedAt.IsZero() && time.Since(ghTokenCheckedAt) < ghTokenRetryTTL {
		return ""
	}
	ghTokenCached = ghTokenLookup()
	ghTokenCheckedAt = time.Now()
	return ghTokenCached
}

// GitHubTokenSource, etkin anahtarın kaynağına göre "env", "config", "gh-cli" veya "" döndürür.
func (c *Config) GitHubTokenSource() string {
	if strings.TrimSpace(os.Getenv("GITHUB_TOKEN")) != "" || strings.TrimSpace(os.Getenv("GH_TOKEN")) != "" {
		return "env"
	}
	if strings.TrimSpace(c.GitHubToken) != "" {
		return "config"
	}
	if c.EffectiveGitHubToken() != "" {
		return "gh-cli"
	}
	return ""
}

// EffectiveDBPath, PRESTAR_DB_PATH > config.db_path > ~/.config/prestar/prestar.db sırasıyla yolu çözümler.
func (c *Config) EffectiveDBPath() (string, error) {
	if v := strings.TrimSpace(os.Getenv("PRESTAR_DB_PATH")); v != "" {
		return v, nil
	}
	if v := strings.TrimSpace(c.DBPath); v != "" {
		return v, nil
	}
	return DefaultDBPath()
}

// EffectiveAPIKey, bir sağlayıcı için birincil API anahtarını çözümler (Env > Config).
func (c *Config) EffectiveAPIKey(provider string) string {
	keys := c.EffectiveAPIKeys(provider)
	if len(keys) == 0 {
		return ""
	}
	return keys[0].Key
}

// EffectiveOllamaEndpoint, OLLAMA_ENDPOINT > config.llm.ollama_endpoint > varsayılan sırasıyla adresi çözümler.
func (c *Config) EffectiveOllamaEndpoint() string {
	if v := strings.TrimSpace(os.Getenv("OLLAMA_ENDPOINT")); v != "" {
		return v
	}
	if v := strings.TrimSpace(c.LLM.OllamaEndpoint); v != "" {
		return v
	}
	return "http://localhost:11434/v1"
}

// SelectRadars, adlandırılmış tek bir radarı (devre dışı olsa bile) veya ada göre sıralanmış tüm etkin radarları döndürür.
func (c *Config) SelectRadars(onlyName string) ([]NamedRadar, error) {
	if name := strings.TrimSpace(onlyName); name != "" {
		r, ok := c.Radars[name]
		if !ok {
			return nil, fmt.Errorf(i18n.T("unknown radar %q", "bilinmeyen radar %q"), name)
		}
		return []NamedRadar{{Name: name, Radar: r}}, nil
	}

	var names []string
	for name, r := range c.Radars {
		if r.Enabled {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	out := make([]NamedRadar, 0, len(names))
	for _, name := range names {
		out = append(out, NamedRadar{Name: name, Radar: c.Radars[name]})
	}
	return out, nil
}

// SetValue, cmt tarzı anahtar adlarını kullanarak bir yapılandırma değerini günceller.
func (c *Config) SetValue(key, value string) error {
	k := strings.ToLower(strings.TrimSpace(key))
	v := strings.TrimSpace(value)

	switch k {
	case "language":
		if v == "" {
			return errors.New(i18n.T("language cannot be empty", "language boş olamaz"))
		}
		c.Language = i18n.Normalize(v)
	case "github-token", "github_token":
		c.GitHubToken = v
	case "db-path", "db_path":
		c.DBPath = v
	case "provider":
		p := strings.ToLower(v)
		switch p {
		case "gemini", "openai", "groq", "ollama", "anthropic", "none":
			c.SetPrimaryProvider(p)
		default:
			return fmt.Errorf(i18n.T("unsupported provider %q (expected: gemini, openai, groq, ollama, anthropic, or none)", "desteklenmeyen sağlayıcı %q (beklenen: gemini, openai, groq, ollama, anthropic veya none)"), v)
		}
	case "model":
		if v == "" {
			return errors.New(i18n.T("model cannot be empty", "model boş olamaz"))
		}
		c.LLM.Model = v
		// Also move this model to the front of the active provider's model chain.
		curModels := c.EffectiveModels(c.LLM.Provider)
		_ = c.SetProviderModels(c.LLM.Provider, append([]string{v}, curModels...))
	case "fallback-providers", "fallback_providers":
		if v == "" || strings.EqualFold(v, "none") {
			c.LLM.FallbackProviders = []string{}
		} else {
			var list []string
			for _, item := range strings.Split(v, ",") {
				p := strings.ToLower(strings.TrimSpace(item))
				if p == "" {
					continue
				}
				switch p {
				case "gemini", "openai", "groq", "ollama", "anthropic":
					list = append(list, p)
				default:
					return fmt.Errorf(i18n.T("unsupported fallback provider %q", "desteklenmeyen yedek sağlayıcı %q"), item)
				}
			}
			c.LLM.FallbackProviders = dedupeStrings(list)
		}
	case "gemini-models", "gemini_models":
		return c.SetProviderModels("gemini", strings.Split(v, ","))
	case "groq-models", "groq_models":
		return c.SetProviderModels("groq", strings.Split(v, ","))
	case "openai-models", "openai_models":
		return c.SetProviderModels("openai", strings.Split(v, ","))
	case "anthropic-models", "anthropic_models":
		return c.SetProviderModels("anthropic", strings.Split(v, ","))
	case "ollama-models", "ollama_models":
		return c.SetProviderModels("ollama", strings.Split(v, ","))
	case "save-unscored-on-failure", "save_unscored_on_failure":
		b, err := strconv.ParseBool(v)
		if err != nil {
			return errors.New(i18n.T("save-unscored-on-failure must be true or false", "save-unscored-on-failure true veya false olmalıdır"))
		}
		c.LLM.SaveUnscoredOnFailure = b
	case "concurrency":
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 32 {
			return errors.New(i18n.T("concurrency must be an integer between 1 and 32", "concurrency 1 ile 32 arasında bir tam sayı olmalıdır"))
		}
		c.LLM.Concurrency = n
	case "llm-batch-size", "llm_batch_size", "batch-size", "batch_size":
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 15 {
			return errors.New(i18n.T("llm-batch-size must be an integer between 1 and 15", "llm-batch-size 1 ile 15 arasında bir tam sayı olmalıdır"))
		}
		c.LLM.BatchSize = n
	case "max-repos-per-scan", "max_repos_per_scan":
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 500 {
			return errors.New(i18n.T("max-repos-per-scan must be an integer between 0 and 500", "max-repos-per-scan 0 ile 500 arasında bir tam sayı olmalıdır"))
		}
		c.LLM.MaxReposPerScan = n
	case "request-delay-ms", "request_delay_ms":
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 60000 {
			return errors.New(i18n.T("request-delay-ms must be an integer between 0 and 60000", "request-delay-ms 0 ile 60000 arasında bir tam sayı olmalıdır"))
		}
		c.LLM.RequestDelayMs = n
	case "api-key", "gemini-api-key", "gemini_api_key":
		c.LLM.GeminiAPIKey = v
	case "openai-api-key", "openai_api_key":
		c.LLM.OpenAIAPIKey = v
	case "openai-base-url", "openai_base_url":
		c.LLM.OpenAIBaseURL = v
	case "groq-api-key", "groq_api_key":
		c.LLM.GroqAPIKey = v
	case "anthropic-api-key", "anthropic_api_key":
		c.LLM.AnthropicAPIKey = v
	case "ollama-endpoint", "ollama_endpoint":
		c.LLM.OllamaEndpoint = v
	case "min-score", "min_score":
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 10 {
			return errors.New(i18n.T("min-score must be an integer between 1 and 10", "min-score 1 ile 10 arasında bir tam sayı olmalıdır"))
		}
		c.Defaults.MinScore = n
	case "min-readme-chars", "min_readme_chars":
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return errors.New(i18n.T("min-readme-chars must be a non-negative integer", "min-readme-chars negatif olmayan bir tam sayı olmalıdır"))
		}
		c.Defaults.MinReadmeChars = n
	case "readme-max-chars", "readme_max_chars":
		n, err := strconv.Atoi(v)
		if err != nil || n < 100 {
			return errors.New(i18n.T("readme-max-chars must be >= 100", "readme-max-chars >= 100 olmalıdır"))
		}
		c.Defaults.ReadmeMaxChars = n
	case "require-license", "require_license":
		b, err := strconv.ParseBool(v)
		if err != nil {
			return errors.New(i18n.T("require-license must be true or false", "require-license true veya false olmalıdır"))
		}
		c.Defaults.RequireLicense = b
	case "require-ci-or-release", "require_ci_or_release":
		b, err := strconv.ParseBool(v)
		if err != nil {
			return errors.New(i18n.T("require-ci-or-release must be true or false", "require-ci-or-release true veya false olmalıdır"))
		}
		c.Defaults.RequireCIOrRelease = b
	default:
		return fmt.Errorf(i18n.T("unknown config key %q", "bilinmeyen yapılandırma anahtarı %q"), key)
	}
	return nil
}

// SyncPresets, 6 yerleşik dengeli radar ön ayarını yapılandırmayla birleştirir.
// replace true olduğunda mevcut ön ayarlar en güncel varsayılanlarla üzerine yazılır
// ve eski v0.1 başlangıç ön ayarları (early-ai-cli, devtools-watch) kaldırılır.
func (c *Config) SyncPresets(replace bool) (added, updated, removed []string) {
	if c.Radars == nil {
		c.Radars = map[string]RadarConfig{}
	}
	presets := Presets()
	for _, name := range PresetOrder() {
		preset := presets[name]
		if _, exists := c.Radars[name]; !exists {
			c.Radars[name] = preset
			added = append(added, name)
		} else if replace {
			c.Radars[name] = preset
			updated = append(updated, name)
		}
	}
	if replace {
		for _, legacy := range LegacyPresetNames() {
			if _, exists := c.Radars[legacy]; exists {
				delete(c.Radars, legacy)
				removed = append(removed, legacy)
			}
		}
	}
	return added, updated, removed
}

// Clone returns a deep copy of Config safe to pass across goroutines.
func (c *Config) Clone() *Config {
	if c == nil {
		return nil
	}
	cp := *c
	cp.LLM.FallbackProviders = cloneSlice(c.LLM.FallbackProviders)
	cp.LLM.GeminiModels = cloneSlice(c.LLM.GeminiModels)
	cp.LLM.GroqModels = cloneSlice(c.LLM.GroqModels)
	cp.LLM.OpenAIModels = cloneSlice(c.LLM.OpenAIModels)
	cp.LLM.AnthropicModels = cloneSlice(c.LLM.AnthropicModels)
	cp.LLM.OllamaModels = cloneSlice(c.LLM.OllamaModels)
	cp.LLM.GeminiAPIKeys = cloneSlice(c.LLM.GeminiAPIKeys)
	cp.LLM.OpenAIAPIKeys = cloneSlice(c.LLM.OpenAIAPIKeys)
	cp.LLM.GroqAPIKeys = cloneSlice(c.LLM.GroqAPIKeys)
	cp.LLM.AnthropicAPIKeys = cloneSlice(c.LLM.AnthropicAPIKeys)

	if c.Radars != nil {
		cp.Radars = make(map[string]RadarConfig, len(c.Radars))
		for k, r := range c.Radars {
			rc := r
			rc.Keywords = cloneSlice(r.Keywords)
			rc.ExcludeKeywords = cloneSlice(r.ExcludeKeywords)
			rc.Topics = cloneSlice(r.Topics)
			rc.Languages = cloneSlice(r.Languages)
			rc.MinScore = cloneIntPtr(r.MinScore)
			rc.MinReadmeChars = cloneIntPtr(r.MinReadmeChars)
			rc.ReadmeMaxChars = cloneIntPtr(r.ReadmeMaxChars)
			rc.RequireLicense = cloneBoolPtr(r.RequireLicense)
			rc.RequireCIOrRelease = cloneBoolPtr(r.RequireCIOrRelease)
			cp.Radars[k] = rc
		}
	}
	return &cp
}

func cloneSlice(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func cloneIntPtr(in *int) *int {
	if in == nil {
		return nil
	}
	v := *in
	return &v
}

func cloneBoolPtr(in *bool) *bool {
	if in == nil {
		return nil
	}
	v := *in
	return &v
}
