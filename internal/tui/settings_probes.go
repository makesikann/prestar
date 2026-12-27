package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/i18n"
	"github.com/makesikann/prestar/internal/llm"
)

func (m *SettingsModel) clearProviderProbes(provider string) {
	p := strings.ToLower(strings.TrimSpace(provider))
	prefix := p + "/"
	keyPrefix := p + "#"
	for k := range m.probeStatuses {
		if strings.HasPrefix(strings.ToLower(k), prefix) {
			delete(m.probeStatuses, k)
		}
	}
	for k := range m.keyProbeStatuses {
		if strings.HasPrefix(strings.ToLower(k), keyPrefix) {
			delete(m.keyProbeStatuses, k)
		}
	}
}


func (m SettingsModel) startGitHubOAuth() (tea.Model, tea.Cmd) {
	if m.testing {
		return m, nil
	}
	m.testing = true
	m.testingLabel = i18n.T("Requesting GitHub login code...", "GitHub giriş kodu alınıyor...")
	cmd := func() tea.Msg {
		dc, err := github.RequestDeviceCode(context.Background(), github.ResolveOAuthClientID())
		return oauthCodeMsg{dc: dc, err: err}
	}
	return m, tea.Batch(m.spinner.Tick, cmd)
}

func (m SettingsModel) pollGitHubOAuth(ctx context.Context, dc github.DeviceCodeResponse) tea.Cmd {
	return func() tea.Msg {
		token, err := github.PollDeviceToken(ctx, github.ResolveOAuthClientID(), dc)
		return oauthDoneMsg{token: token, err: err}
	}
}

func (m SettingsModel) startModelDiscovery(provider string) (tea.Model, tea.Cmd) {
	if m.testing {
		return m, nil
	}
	cfgSnap := m.cfg.Clone()
	m.testing = true
	m.testingLabel = fmt.Sprintf(i18n.T("Fetching live models for %s...", "%s için canlı modeller alınıyor..."), provider)
	cmd := func() tea.Msg {
		models, err := llm.DiscoverModels(context.Background(), cfgSnap, provider)
		return modelsDiscoveredMsg{provider: provider, models: models, err: err}
	}
	return m, tea.Batch(m.spinner.Tick, cmd)
}

func (m SettingsModel) startFullChainProbe() (tea.Model, tea.Cmd) {
	if m.testing {
		return m, nil
	}
	chain := m.cfg.BuildFallbackChain()
	ghTok := m.cfg.EffectiveGitHubToken()
	m.testing = true
	m.testingLabel = fmt.Sprintf(i18n.T("Testing GitHub + %d LLM steps...", "GitHub + %d LLM adımı test ediliyor..."), len(chain))

	cmd := func() tea.Msg {
		ctx := context.Background()
		var ghOK bool
		var ghSummary string
		ghChecked := false
		if ghTok != "" {
			ghChecked = true
			login, rem, lat, err := github.NewClient(ghTok).Ping(ctx)
			if err == nil {
				ghOK = true
				ghSummary = fmt.Sprintf(i18n.T("@%s (%d left · %dms)", "@%s (%d kalan · %dms)"), login, rem, lat.Milliseconds())
			} else {
				ghSummary = err.Error()
			}
		}
		results := make([]llm.ProbeResult, 0, len(chain))
		for _, t := range chain {
			results = append(results, llm.ProbeTarget(ctx, t))
		}
		return chainProbeDoneMsg{
			ghChecked: ghChecked,
			ghSummary: ghSummary,
			ghOK:      ghOK,
			results:   results,
		}
	}
	return m, tea.Batch(m.spinner.Tick, cmd)
}

func (m SettingsModel) startContextualProbe(row settingsRow) (tea.Model, tea.Cmd) {
	if m.testing {
		return m, nil
	}

	if row.id == "github_token" {
		ghTok := m.cfg.EffectiveGitHubToken()
		if ghTok == "" {
			m.errMsg = i18n.T("No GitHub token found to test", "Test edilecek GitHub token bulunamadı")
			return m, nil
		}
		m.testing = true
		m.testingLabel = i18n.T("Testing GitHub GraphQL token...", "GitHub GraphQL token test ediliyor...")
		cmd := func() tea.Msg {
			login, rem, lat, err := github.NewClient(ghTok).Ping(context.Background())
			if err != nil {
				return singleProbeDoneMsg{isGitHub: true, ghOK: false, ghSummary: err.Error()}
			}
			return singleProbeDoneMsg{
				isGitHub:  true,
				ghOK:      true,
				ghSummary: fmt.Sprintf(i18n.T("@%s (%d left · %dms)", "@%s (%d kalan · %dms)"), login, rem, lat.Milliseconds()),
			}
		}
		return m, tea.Batch(m.spinner.Tick, cmd)
	}

	target, ok := m.resolveProbeTargetForRow(row)
	if !ok {
		m.errMsg = i18n.T("No active API key or endpoint found for selected item", "Seçili öğe için test edilecek aktif API anahtarı veya uç nokta bulunamadı")
		return m, nil
	}

	m.testing = true
	m.testingLabel = target.Label() + i18n.T(" testing...", " test ediliyor...")
	cmd := func() tea.Msg {
		pr := llm.ProbeTarget(context.Background(), target)
		return singleProbeDoneMsg{llmResult: pr}
	}
	return m, tea.Batch(m.spinner.Tick, cmd)
}

func (m SettingsModel) resolveProbeTargetForRow(row settingsRow) (config.FallbackTarget, bool) {
	buildFor := func(prov, mdl, specificKey string, keyIdx int) (config.FallbackTarget, bool) {
		p := strings.ToLower(strings.TrimSpace(prov))
		if p == "" || p == "none" {
			return config.FallbackTarget{}, false
		}
		if mdl == "" {
			models := m.cfg.EffectiveModels(p)
			if len(models) == 0 {
				return config.FallbackTarget{}, false
			}
			mdl = models[0]
		}
		if p == "ollama" {
			return config.FallbackTarget{
				Provider:  "ollama",
				Model:     mdl,
				KeySource: "local",
				KeyIndex:  1,
				BaseURL:   strings.TrimRight(m.cfg.EffectiveOllamaEndpoint(), "/"),
			}, true
		}

		apiKey := specificKey
		kIdx := keyIdx
		if apiKey == "" {
			keys := m.cfg.EffectiveAPIKeys(p)
			if len(keys) > 0 {
				apiKey = keys[0].Key
				kIdx = 1
			} else if p == "openai" && !strings.Contains(strings.ToLower(m.cfg.LLM.OpenAIBaseURL), "api.openai.com") && strings.TrimSpace(m.cfg.LLM.OpenAIBaseURL) != "" {
				kIdx = 1
			} else {
				return config.FallbackTarget{}, false
			}
		}

		baseURL := ""
		switch p {
		case "gemini":
			baseURL = "https://generativelanguage.googleapis.com/v1beta"
		case "groq":
			baseURL = "https://api.groq.com/openai/v1"
		case "openai":
			baseURL = strings.TrimRight(strings.TrimSpace(m.cfg.LLM.OpenAIBaseURL), "/")
			if baseURL == "" {
				baseURL = "https://api.openai.com/v1"
			}
		case "anthropic":
			baseURL = "https://api.anthropic.com/v1"
		}
		return config.FallbackTarget{
			Provider: p,
			Model:    mdl,
			APIKey:   apiKey,
			KeyIndex: maxInt(1, kIdx),
			BaseURL:  baseURL,
		}, true
	}

	switch row.id {
	case "model_item":
		return buildFor(row.provider, row.model, "", 1)
	case "stored_key":
		stored := m.cfg.ConfigStoredKeys(row.provider)
		if row.keyIdx >= 0 && row.keyIdx < len(stored) {
			rawKey := stored[row.keyIdx]
			effIdx := row.keyIdx + 1
			for i, ke := range m.cfg.EffectiveAPIKeys(row.provider) {
				if ke.Key == rawKey {
					effIdx = i + 1
					break
				}
			}
			return buildFor(row.provider, "", rawKey, effIdx)
		}
	case "add_key", "fb_provider":
		return buildFor(row.provider, "", "", 1)
	case "openai_base_url":
		return buildFor("openai", "", "", 1)
	case "ollama_endpoint":
		return buildFor("ollama", "", "", 1)
	case "model_provider_picker", "add_custom_model":
		return buildFor(config.AllProviders()[m.modelProvIdx], "", "", 1)
	}

	chain := m.cfg.BuildFallbackChain()
	if len(chain) > 0 {
		return chain[0], true
	}
	return buildFor(m.cfg.LLM.Provider, m.cfg.LLM.Model, "", 1)
}

