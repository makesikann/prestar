package tui

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/i18n"
	"github.com/makesikann/prestar/internal/llm"
)

const (
	settingsTabLLM = iota
	settingsTabKeys
	settingsTabRadars
	settingsTabDefaults
	settingsTabCount
)

func settingsTabTitle(idx int) string {
	switch idx {
	case settingsTabLLM:
		return "1. LLM & FALLBACK"
	case settingsTabKeys:
		return i18n.T("2. API KEYS", "2. API ANAHTARLARI")
	case settingsTabRadars:
		return i18n.T("3. RADAR PROFILES", "3. RADAR PROFİLLERİ")
	case settingsTabDefaults:
		return i18n.T("4. FILTERS & THRESHOLDS", "4. FİLTRE & BARAJLAR")
	default:
		return ""
	}
}

type settingsItemKind int

const (
	itemAction settingsItemKind = iota
	itemHeader
)

type settingsRow struct {
	kind     settingsItemKind
	id       string
	provider string
	model    string
	keyIdx   int
	radar    string
	label    string
	value    string
}

type promptTarget int

const (
	promptNone promptTarget = iota
	promptAddCustomModel
	promptSetGitHubToken
	promptAddProviderKey
	promptSetOpenAIBaseURL
	promptSetOllamaEndpoint
	promptNewRadarName
	promptRadarDesc
	promptRadarStars
	promptRadarLangs
	promptRadarKeywords
	promptRadarExcludes
	promptRadarTopics
	promptRadarPrompt
)

type singleProbeDoneMsg struct {
	isGitHub  bool
	ghSummary string
	ghOK      bool
	llmResult llm.ProbeResult
}

type chainProbeDoneMsg struct {
	ghChecked bool
	ghSummary string
	ghOK      bool
	results   []llm.ProbeResult
}

type modelsDiscoveredMsg struct {
	provider string
	models   []string
	err      error
}

// SettingsModel config.toml için 4 sekmeli tam kapsamlı Bubble Tea yapılandırma stüdyosudur.
type SettingsModel struct {
	cfg            *config.Config
	configPath     string
	embedded       bool
	Done           bool
	tab            int
	cursor         int
	modelProvIdx   int
	editingRadar   string
	radarFieldIdx  int
	promptMode     promptTarget
	promptProvider string
	input          textinput.Model
	spinner        spinner.Model
	testing          bool
	testingLabel     string
	probeStatuses    map[string]llm.ProbeResult
	keyProbeStatuses map[string]llm.ProbeResult
	discoveredModels map[string][]string
	ghProbeSummary   string
	ghProbeOK      *bool
	width            int
	height           int
	pendingConfirm   string
	toast            string
	errMsg           string
}

// NewSettingsModel 4 sekmeli etkileşimli yapılandırma stüdyosunu oluşturur.
func NewSettingsModel(configPath string, cfg *config.Config, embedded bool) SettingsModel {
	if cfg == nil {
		cfg = config.DefaultConfig()
	}
	ti := textinput.New()
	ti.CharLimit = 512
	ti.Width = 48

	sp := spinner.New()
	sp.Spinner = spinner.Dot

	provIdx := 0
	for i, p := range config.AllProviders() {
		if strings.EqualFold(p, cfg.LLM.Provider) {
			provIdx = i
			break
		}
	}

	m := SettingsModel{
		cfg:           cfg,
		configPath:    configPath,
		embedded:      embedded,
		modelProvIdx:  provIdx,
		input:         ti,
		spinner:          sp,
		probeStatuses:    make(map[string]llm.ProbeResult),
		keyProbeStatuses: make(map[string]llm.ProbeResult),
		discoveredModels: make(map[string][]string),
		width:            120,
		height:        34,
	}
	m.clampCursor(m.buildRows())
	return m
}

// Config SettingsModel tarafından yönetilen canlı yapılandırmayı döndürür.
func (m SettingsModel) Config() *config.Config {
	return m.cfg
}

func (m SettingsModel) Init() tea.Cmd { return nil }

func (m *SettingsModel) saveNow(note string) {
	m.errMsg = ""
	if m.configPath != "" {
		if err := config.Save(m.configPath, m.cfg); err != nil {
			m.errMsg = fmt.Sprintf(i18n.T("Failed to save: %v", "Kaydedilemedi: %v"), err)
			return
		}
	}
	if note != "" {
		m.toast = "✓ " + note + i18n.T(" (saved)", " (kaydedildi)")
	} else {
		m.toast = i18n.T("✓ Saved", "✓ Kaydedildi")
	}
}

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

func isValidGitHubStarsRange(s string) bool {
	v := strings.TrimSpace(s)
	if v == "" {
		return true
	}
	isNonNegInt := func(x string) bool {
		if x == "" {
			return false
		}
		n, err := strconv.Atoi(x)
		return err == nil && n >= 0
	}
	if strings.Contains(v, "..") {
		parts := strings.Split(v, "..")
		if len(parts) != 2 {
			return false
		}
		left, right := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		leftOK := left == "*" || isNonNegInt(left)
		rightOK := right == "*" || isNonNegInt(right)
		return leftOK && rightOK && !(left == "*" && right == "*")
	}
	for _, op := range []string{">=", "<=", ">", "<"} {
		if strings.HasPrefix(v, op) {
			return isNonNegInt(strings.TrimSpace(strings.TrimPrefix(v, op)))
		}
	}
	return isNonNegInt(v)
}

func (m *SettingsModel) focusRowMatch(match func(settingsRow) bool) {
	rows := m.buildRows()
	for i, r := range rows {
		if r.kind == itemAction && match(r) {
			m.cursor = i
			return
		}
	}
	m.clampCursor(rows)
}

func isMoveUpKey(key string) bool {
	return key == "u" || key == "[" || key == "shift+up" || key == "ctrl+up" || key == "alt+up" || key == "pgup"
}

func isMoveDownKey(key string) bool {
	return key == "d" || key == "]" || key == "shift+down" || key == "ctrl+down" || key == "alt+down" || key == "pgdn"
}

func (m *SettingsModel) openInput(mode promptTarget, provider, placeholder, initial string, secret bool) tea.Cmd {
	m.promptMode = mode
	m.promptProvider = provider
	m.input.Placeholder = placeholder
	m.input.SetValue(initial)
	m.input.CursorEnd()
	if secret {
		m.input.EchoMode = textinput.EchoPassword
		m.input.EchoCharacter = '•'
	} else {
		m.input.EchoMode = textinput.EchoNormal
	}
	return m.input.Focus()
}

func (m SettingsModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case spinner.TickMsg:
		if m.testing {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
	case modelsDiscoveredMsg:
		m.testing = false
		m.testingLabel = ""
		if msg.err != nil {
			m.errMsg = fmt.Sprintf(i18n.T("Model discovery failed (%s): %v", "Model keşfi başarısız (%s): %v"), msg.provider, msg.err)
			return m, nil
		}
		m.discoveredModels[msg.provider] = msg.models
		m.toast = fmt.Sprintf(i18n.T("Loaded %d live models for %s (Space to toggle)", "%s için %d canlı model yüklendi (Space ile aç/kapa)"), len(msg.models), msg.provider)
		return m, nil
	case singleProbeDoneMsg:
		m.testing = false
		m.testingLabel = ""
		if msg.isGitHub {
			ok := msg.ghOK
			m.ghProbeOK = &ok
			m.ghProbeSummary = msg.ghSummary
			if ok {
				m.toast = i18n.T("✓ GitHub API test passed: ", "✓ GitHub API testi başarılı: ") + msg.ghSummary
			} else {
				m.errMsg = i18n.T("GitHub API test failed: ", "GitHub API testi başarısız: ") + msg.ghSummary
			}
			return m, nil
		}
		pr := msg.llmResult
		m.probeStatuses[pr.Target.Label()] = pr
		m.keyProbeStatuses[fmt.Sprintf("%s#%d", pr.Target.Provider, pr.Target.KeyIndex)] = pr
		if pr.OK {
			m.toast = fmt.Sprintf(i18n.T("✓ %s working (%dms · JSON score:%d/%s)", "✓ %s çalışıyor (%dms · JSON puan:%d/%s)"), pr.Target.Label(), pr.Latency.Milliseconds(), pr.Score, pr.Category)
		} else {
			m.errMsg = fmt.Sprintf(i18n.T("✗ %s failed (%dms): %s", "✗ %s başarısız (%dms): %s"), pr.Target.Label(), pr.Latency.Milliseconds(), pr.Error)
		}
		return m, nil
	case chainProbeDoneMsg:
		m.testing = false
		m.testingLabel = ""
		if msg.ghChecked {
			ok := msg.ghOK
			m.ghProbeOK = &ok
			m.ghProbeSummary = msg.ghSummary
		}
		okCount := 0
		for _, pr := range msg.results {
			m.probeStatuses[pr.Target.Label()] = pr
			if _, exists := m.keyProbeStatuses[fmt.Sprintf("%s#%d", pr.Target.Provider, pr.Target.KeyIndex)]; !exists || pr.OK {
				m.keyProbeStatuses[fmt.Sprintf("%s#%d", pr.Target.Provider, pr.Target.KeyIndex)] = pr
			}
			if pr.OK {
				okCount++
			}
		}
		if len(msg.results) == 0 && msg.ghChecked {
			if msg.ghOK {
				m.toast = i18n.T("✓ GitHub working: ", "✓ GitHub çalışıyor: ") + msg.ghSummary
			} else {
				m.errMsg = i18n.T("✗ GitHub error: ", "✗ GitHub hatası: ") + msg.ghSummary
			}
			return m, nil
		}
		if okCount == len(msg.results) && (!msg.ghChecked || msg.ghOK) {
			m.toast = fmt.Sprintf(i18n.T("✓ Full chain test passed: %d/%d LLM targets ready", "✓ Tüm zincir testi başarılı: %d/%d LLM hedefi hazır"), okCount, len(msg.results))
		} else {
			m.toast = fmt.Sprintf(i18n.T("Chain test completed: %d/%d LLM targets passed (details in right pane)", "Zincir testi tamamlandı: %d/%d LLM hedefi başarılı (sağ panelde detaylar)"), okCount, len(msg.results))
		}
		return m, nil
	case tea.KeyMsg:
		if m.promptMode != promptNone {
			return m.handlePromptKey(msg)
		}
		if m.tab == settingsTabRadars && m.editingRadar != "" {
			return m.handleRadarEditorKey(msg)
		}

		m.errMsg = ""
		rows := m.buildRows()
		m.clampCursor(rows)

		switch msg.String() {
		case "ctrl+c":
			m.Done = true
			if m.embedded {
				return m, nil
			}
			return m, tea.Quit
		case "q", "esc":
			m.Done = true
			if m.embedded {
				return m, nil
			}
			return m, tea.Quit
		case "tab":
			m.tab = (m.tab + 1) % settingsTabCount
			m.cursor = 0
			m.pendingConfirm = ""
			m.clampCursor(m.buildRows())
			return m, nil
		case "shift+tab":
			m.tab = (m.tab - 1 + settingsTabCount) % settingsTabCount
			m.cursor = 0
			m.pendingConfirm = ""
			m.clampCursor(m.buildRows())
			return m, nil
		case "1", "2", "3", "4":
			idx := int(msg.String()[0] - '1')
			m.tab = idx
			m.cursor = 0
			m.pendingConfirm = ""
			m.clampCursor(m.buildRows())
			return m, nil
		case "up", "k":
			m.pendingConfirm = ""
			m.moveCursor(rows, -1)
			return m, nil
		case "down", "j":
			m.pendingConfirm = ""
			m.moveCursor(rows, 1)
			return m, nil
		case "T":
			return m.startFullChainProbe()
		case "t":
			if len(rows) > 0 && m.cursor < len(rows) {
				return m.startContextualProbe(rows[m.cursor])
			}
			return m.startFullChainProbe()
		case "f":
			if m.tab == settingsTabLLM {
				return m.startModelDiscovery(config.AllProviders()[m.modelProvIdx])
			}
		case "+":
			if m.tab == settingsTabLLM {
				prov := config.AllProviders()[m.modelProvIdx]
				cmd := m.openInput(promptAddCustomModel, prov, i18n.T("Enter custom model ID for "+prov+"...", prov+" için özel model ID girin..."), "", false)
				return m, cmd
			}
		case "n":
			if m.tab == settingsTabRadars {
				cmd := m.openInput(promptNewRadarName, "", i18n.T("new-radar-name", "yeni-radar-adi"), "", false)
				return m, cmd
			}
		case "P":
			if m.tab == settingsTabRadars {
				if m.pendingConfirm != "sync_presets" {
					m.pendingConfirm = "sync_presets"
					m.toast = i18n.T("Press 'P' again to reset all 6 built-in presets", "6 varsayılan şablonu sıfırlamak için tekrar 'P' tuşuna basın")
					return m, nil
				}
				m.pendingConfirm = ""
				added, updated, removed := m.cfg.SyncPresets(true)
				m.saveNow(fmt.Sprintf(i18n.T("6 balanced presets synced (+%d/~%d/-%d)", "6 dengeli preset senkronize edildi (+%d/~%d/-%d)"), len(added), len(updated), len(removed)))
				return m, nil
			}
		}

		if len(rows) == 0 || m.cursor >= len(rows) {
			return m, nil
		}
		cur := rows[m.cursor]
		return m.handleRowAction(cur, msg.String())
	}
	return m, nil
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

func (m SettingsModel) handlePromptKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "esc":
		m.promptMode = promptNone
		m.input.Blur()
		m.input.SetValue("")
		return m, nil
	case "enter":
		val := strings.TrimSpace(m.input.Value())
		mode := m.promptMode
		prov := m.promptProvider
		m.promptMode = promptNone
		m.input.Blur()
		m.input.SetValue("")

		switch mode {
		case promptAddCustomModel:
			if val != "" {
				cur := m.cfg.EffectiveModels(prov)
				_ = m.cfg.SetProviderModels(prov, append(cur, val))
				m.clearProviderProbes(prov)
				m.saveNow(fmt.Sprintf(i18n.T("Added to %s model chain: %s", "%s model zincirine eklendi: %s"), prov, val))
				m.focusRowMatch(func(r settingsRow) bool {
					return r.id == "model_item" && r.provider == prov && strings.EqualFold(r.model, val)
				})
			}
		case promptSetGitHubToken:
			m.cfg.GitHubToken = val
			m.ghProbeOK = nil
			m.ghProbeSummary = ""
			m.saveNow(i18n.T("GitHub token updated (press 't' to test)", "GitHub token güncellendi ('t' ile test edebilirsiniz)"))
		case promptAddProviderKey:
			if val != "" {
				added, err := m.cfg.AddAPIKey(prov, val)
				if err != nil {
					m.errMsg = err.Error()
				} else if added {
					m.clearProviderProbes(prov)
					m.saveNow(fmt.Sprintf(i18n.T("Added new key to %s pool (press 't' to test)", "%s anahtar havuzuna yeni key eklendi ('t' ile test edin)"), prov))
				} else {
					m.toast = i18n.T("This key is already in the pool", "Bu anahtar zaten havuzda kayıtlı")
				}
			}
		case promptSetOpenAIBaseURL:
			if val != "" {
				m.cfg.LLM.OpenAIBaseURL = val
				m.clearProviderProbes("openai")
				m.saveNow(i18n.T("OpenAI Base URL updated (press 't' to test)", "OpenAI Base URL güncellendi ('t' ile test edin)"))
			}
		case promptSetOllamaEndpoint:
			if val != "" {
				m.cfg.LLM.OllamaEndpoint = val
				m.clearProviderProbes("ollama")
				m.saveNow(i18n.T("Ollama Endpoint updated (press 't' to test)", "Ollama Endpoint güncellendi ('t' ile test edin)"))
			}
		case promptNewRadarName:
			name := strings.ToLower(strings.ReplaceAll(val, " ", "-"))
			if name != "" {
				if m.cfg.Radars == nil {
					m.cfg.Radars = map[string]config.RadarConfig{}
				}
				if _, exists := m.cfg.Radars[name]; exists {
					m.errMsg = fmt.Sprintf(i18n.T("Radar %q already exists", "Radar %q zaten mevcut"), name)
				} else {
					m.cfg.Radars[name] = config.RadarConfig{
						Enabled:          true,
						Description:      i18n.T("Custom radar: ", "Özel radar: ") + name,
						Keywords:         []string{"cli"},
						Languages:        []string{"Go", "Rust"},
						Stars:            "10..350",
						PushedWithinDays: 14,
						BatchSize:        20,
						Prompt:           i18n.T("Give 7+ score to original projects with strong engineering quality.", "Özgün ve yüksek mühendislik kalitesine sahip projelere 7+ puan ver."),
					}
					m.saveNow(i18n.T("New radar created: ", "Yeni radar oluşturuldu: ") + name)
					m.editingRadar = name
					m.radarFieldIdx = 0
				}
			}
		case promptRadarDesc, promptRadarStars, promptRadarLangs, promptRadarKeywords, promptRadarExcludes, promptRadarTopics, promptRadarPrompt:
			r, ok := m.cfg.Radars[m.editingRadar]
			if ok {
				switch mode {
				case promptRadarDesc:
					r.Description = val
				case promptRadarStars:
					if !isValidGitHubStarsRange(val) {
						m.errMsg = i18n.T("Invalid star range (use e.g. 15..450, >=50, <=200)", "Geçersiz yıldız aralığı (ör. 15..450, >=50, <=200 kullanın)")
						return m, nil
					}
					r.Stars = val
				case promptRadarLangs:
					r.Languages = splitCSV(val)
				case promptRadarKeywords:
					r.Keywords = splitCSV(val)
				case promptRadarExcludes:
					r.ExcludeKeywords = splitCSV(val)
				case promptRadarTopics:
					r.Topics = splitCSV(val)
				case promptRadarPrompt:
					r.Prompt = val
				}
				m.cfg.Radars[m.editingRadar] = r
				m.saveNow(m.editingRadar + i18n.T(" radar updated", " radarı güncellendi"))
			}
		}
		return m, nil
	default:
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
}

func (m SettingsModel) handleRowAction(row settingsRow, key string) (tea.Model, tea.Cmd) {
	if row.id == "test_chain_btn" {
		if key == "enter" || key == " " {
			return m.startFullChainProbe()
		}
		return m, nil
	}
	switch m.tab {
	case settingsTabLLM:
		return m.handleLLMTabRow(row, key)
	case settingsTabKeys:
		return m.handleKeysTabRow(row, key)
	case settingsTabRadars:
		return m.handleRadarsTabRow(row, key)
	case settingsTabDefaults:
		return m.handleDefaultsTabRow(row, key)
	}
	return m, nil
}

func (m SettingsModel) handleLLMTabRow(row settingsRow, key string) (tea.Model, tea.Cmd) {
	provsWithNone := append(config.AllProviders(), "none")

	switch row.id {
	case "primary_provider":
		if key == "left" || key == "h" || key == "right" || key == "l" || key == " " || key == "enter" {
			delta := 1
			if key == "left" || key == "h" {
				delta = -1
			}
			curIdx := 0
			for i, p := range provsWithNone {
				if p == m.cfg.LLM.Provider {
					curIdx = i
					break
				}
			}
			nextP := provsWithNone[(curIdx+delta+len(provsWithNone))%len(provsWithNone)]
			m.cfg.SetPrimaryProvider(nextP)
			if nextP != "none" {
				for i, p := range config.AllProviders() {
					if p == nextP {
						m.modelProvIdx = i
						break
					}
				}
			}
			m.saveNow(i18n.T("Primary provider: ", "Birincil sağlayıcı: ") + nextP)
		}
	case "language":
		if key == "left" || key == "right" || key == "h" || key == "l" || key == " " || key == "enter" {
			if strings.EqualFold(m.cfg.Language, "english") {
				m.cfg.Language = "turkish"
			} else {
				m.cfg.Language = "english"
			}
			i18n.SetLanguage(m.cfg.Language)
			m.saveNow(i18n.T("Language: ", "Dil: ") + m.cfg.Language)
		}
	case "batch_size":
		if key == "left" || key == "h" {
			if m.cfg.LLM.BatchSize > 1 {
				m.cfg.LLM.BatchSize--
				m.saveNow(fmt.Sprintf(i18n.T("Batch size: %d", "Batch boyutu: %d"), m.cfg.LLM.BatchSize))
			}
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			if m.cfg.LLM.BatchSize < 15 {
				m.cfg.LLM.BatchSize++
				m.saveNow(fmt.Sprintf(i18n.T("Batch size: %d", "Batch boyutu: %d"), m.cfg.LLM.BatchSize))
			}
		}
	case "max_repos":
		if key == "left" || key == "h" {
			m.cfg.LLM.MaxReposPerScan = maxInt(0, m.cfg.LLM.MaxReposPerScan-8)
			m.saveNow(fmt.Sprintf(i18n.T("Max repos/scan: %d", "Max repo/scan: %d"), m.cfg.LLM.MaxReposPerScan))
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			m.cfg.LLM.MaxReposPerScan = minInt(320, m.cfg.LLM.MaxReposPerScan+8)
			m.saveNow(fmt.Sprintf(i18n.T("Max repos/scan: %d", "Max repo/scan: %d"), m.cfg.LLM.MaxReposPerScan))
		}
	case "concurrency":
		if key == "left" || key == "h" {
			if m.cfg.LLM.Concurrency > 1 {
				m.cfg.LLM.Concurrency--
				m.saveNow(fmt.Sprintf("Concurrency: %d", m.cfg.LLM.Concurrency))
			}
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			if m.cfg.LLM.Concurrency < 8 {
				m.cfg.LLM.Concurrency++
				m.saveNow(fmt.Sprintf("Concurrency: %d", m.cfg.LLM.Concurrency))
			}
		}
	case "delay_ms":
		if key == "left" || key == "h" {
			m.cfg.LLM.RequestDelayMs = maxInt(0, m.cfg.LLM.RequestDelayMs-200)
			m.saveNow(fmt.Sprintf(i18n.T("Request delay: %dms", "İstek gecikmesi: %dms"), m.cfg.LLM.RequestDelayMs))
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			m.cfg.LLM.RequestDelayMs = minInt(10000, m.cfg.LLM.RequestDelayMs+200)
			m.saveNow(fmt.Sprintf(i18n.T("Request delay: %dms", "İstek gecikmesi: %dms"), m.cfg.LLM.RequestDelayMs))
		}
	case "save_unscored":
		if key == " " || key == "enter" || key == "left" || key == "right" {
			m.cfg.LLM.SaveUnscoredOnFailure = !m.cfg.LLM.SaveUnscoredOnFailure
			m.saveNow(fmt.Sprintf(i18n.T("Zero-loss unscored save: %v", "Sıfır kayıp puansız kayıt: %v"), m.cfg.LLM.SaveUnscoredOnFailure))
		}
	case "fb_provider":
		fb := m.cfg.VisibleFallbackProviders()
		idx := indexOfStr(fb, row.provider)
		switch {
		case key == " " || key == "enter":
			if idx >= 0 {
				fb = append(fb[:idx], fb[idx+1:]...)
			} else {
				fb = append(fb, row.provider)
			}
			m.cfg.LLM.FallbackProviders = fb
			m.focusRowMatch(func(r settingsRow) bool { return r.id == "fb_provider" && r.provider == row.provider })
			m.saveNow(i18n.T("Fallback provider list updated", "Yedek sağlayıcı listesi güncellendi"))
		case isMoveUpKey(key):
			if idx < 0 {
				m.toast = i18n.T("Enable the fallback provider with Space first, then move with u/d", "Önce Space ile yedek sağlayıcıyı aktif edin, sonra u/d ile taşıyın")
			} else if idx == 0 {
				m.toast = row.provider + i18n.T(" is already #1 fallback", " zaten 1. yedek sırada")
			} else {
				fb[idx], fb[idx-1] = fb[idx-1], fb[idx]
				m.cfg.LLM.FallbackProviders = fb
				m.focusRowMatch(func(r settingsRow) bool { return r.id == "fb_provider" && r.provider == row.provider })
				m.saveNow(fmt.Sprintf(i18n.T("%s -> moved up to fallback #%d", "%s -> %d. yedek sıraya yükseldi"), row.provider, idx))
			}
		case isMoveDownKey(key):
			if idx < 0 {
				m.toast = i18n.T("Enable the fallback provider with Space first, then move with u/d", "Önce Space ile yedek sağlayıcıyı aktif edin, sonra u/d ile taşıyın")
			} else if idx >= len(fb)-1 {
				m.toast = row.provider + i18n.T(" is already last fallback", " zaten son yedek sırada")
			} else {
				fb[idx], fb[idx+1] = fb[idx+1], fb[idx]
				m.cfg.LLM.FallbackProviders = fb
				m.focusRowMatch(func(r settingsRow) bool { return r.id == "fb_provider" && r.provider == row.provider })
				m.saveNow(fmt.Sprintf(i18n.T("%s -> moved down to fallback #%d", "%s -> %d. yedek sıraya indi"), row.provider, idx+2))
			}
		}
	case "model_provider_picker":
		allP := config.AllProviders()
		if key == "left" || key == "h" {
			m.modelProvIdx = (m.modelProvIdx - 1 + len(allP)) % len(allP)
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			m.modelProvIdx = (m.modelProvIdx + 1) % len(allP)
		}
	case "model_item":
		prov := row.provider
		active := m.cfg.EffectiveModels(prov)
		idx := indexOfStr(active, row.model)
		switch {
		case key == " " || key == "enter":
			if idx >= 0 {
				if len(active) <= 1 {
					m.errMsg = i18n.T("At least 1 active model must remain", "En az 1 aktif model kalmalıdır")
					return m, nil
				}
				active = append(active[:idx], active[idx+1:]...)
			} else {
				active = append(active, row.model)
			}
			_ = m.cfg.SetProviderModels(prov, active)
			m.clearProviderProbes(prov)
			m.focusRowMatch(func(r settingsRow) bool {
				return r.id == "model_item" && r.provider == prov && strings.EqualFold(r.model, row.model)
			})
			m.saveNow(fmt.Sprintf(i18n.T("%s model chain updated", "%s model zinciri güncellendi"), prov))
		case (key == "x" || key == "delete" || key == "backspace") && idx >= 0:
			if len(active) <= 1 {
				m.errMsg = i18n.T("At least 1 active model must remain", "En az 1 aktif model kalmalıdır")
				return m, nil
			}
			active = append(active[:idx], active[idx+1:]...)
			_ = m.cfg.SetProviderModels(prov, active)
			m.clearProviderProbes(prov)
			m.clampCursor(m.buildRows())
			m.saveNow(fmt.Sprintf(i18n.T("Removed from %s model chain: %s", "%s model zincirinden çıkarıldı: %s"), prov, row.model))
		case isMoveUpKey(key):
			if idx < 0 {
				m.toast = i18n.T("Enable the model with Space first, then move with u/d", "Önce Space ile modeli zincire ekleyin, sonra u/d ile taşıyın")
			} else if idx == 0 {
				m.toast = row.model + i18n.T(" is already #1", " zaten 1. sırada")
			} else {
				active[idx], active[idx-1] = active[idx-1], active[idx]
				_ = m.cfg.SetProviderModels(prov, active)
				m.clearProviderProbes(prov)
				m.focusRowMatch(func(r settingsRow) bool {
					return r.id == "model_item" && r.provider == prov && strings.EqualFold(r.model, row.model)
				})
				m.saveNow(fmt.Sprintf(i18n.T("%s -> moved up to #%d", "%s -> %d. sıraya yükseldi"), row.model, idx))
			}
		case isMoveDownKey(key):
			if idx < 0 {
				m.toast = i18n.T("Enable the model with Space first, then move with u/d", "Önce Space ile modeli zincire ekleyin, sonra u/d ile taşıyın")
			} else if idx >= len(active)-1 {
				m.toast = row.model + i18n.T(" is already last", " zaten son sırada")
			} else {
				active[idx], active[idx+1] = active[idx+1], active[idx]
				_ = m.cfg.SetProviderModels(prov, active)
				m.clearProviderProbes(prov)
				m.focusRowMatch(func(r settingsRow) bool {
					return r.id == "model_item" && r.provider == prov && strings.EqualFold(r.model, row.model)
				})
				m.saveNow(fmt.Sprintf(i18n.T("%s -> moved down to #%d", "%s -> %d. sıraya indi"), row.model, idx+2))
			}
		}
	case "add_custom_model":
		if key == "enter" || key == " " || key == "a" {
			prov := config.AllProviders()[m.modelProvIdx]
			cmd := m.openInput(promptAddCustomModel, prov, i18n.T("Enter custom model ID for "+prov+"...", prov+" için özel model ID girin..."), "", false)
			return m, cmd
		}
	case "fetch_live_models":
		if key == "enter" || key == " " || key == "f" {
			return m.startModelDiscovery(config.AllProviders()[m.modelProvIdx])
		}
	default:
		if isMoveUpKey(key) || isMoveDownKey(key) {
			m.toast = i18n.T("Select a Fallback Provider or Model row to reorder priority", "Öncelik taşımak için Yedek Sağlayıcı veya Model satırının üzerine gelin")
		}
	}
	return m, nil
}

func (m SettingsModel) handleKeysTabRow(row settingsRow, key string) (tea.Model, tea.Cmd) {
	switch row.id {
	case "github_token":
		if key == "enter" || key == "a" || key == " " {
			m.pendingConfirm = ""
			cmd := m.openInput(promptSetGitHubToken, "", i18n.T("ghp_... or github_pat_...", "ghp_... veya github_pat_..."), "", true)
			return m, cmd
		} else if key == "x" || key == "delete" || key == "backspace" {
			if m.pendingConfirm != "del_gh_token" {
				m.pendingConfirm = "del_gh_token"
				m.toast = i18n.T("Press delete/x again to clear GitHub token", "GitHub token'ı temizlemek için tekrar delete/x tuşuna basın")
				return m, nil
			}
			m.pendingConfirm = ""
			m.cfg.GitHubToken = ""
			m.ghProbeOK = nil
			m.ghProbeSummary = ""
			m.saveNow(i18n.T("Cleared GitHub token from config", "Config'deki GitHub token temizlendi"))
		}
	case "add_key":
		if key == "enter" || key == "a" || key == " " {
			m.pendingConfirm = ""
			cmd := m.openInput(promptAddProviderKey, row.provider, i18n.T("Paste "+row.provider+" API key...", row.provider+" API anahtarını yapıştırın..."), "", true)
			return m, cmd
		}
	case "stored_key":
		stored := m.cfg.ConfigStoredKeys(row.provider)
		switch {
		case key == "x" || key == "delete" || key == "backspace":
			confirmID := fmt.Sprintf("del_key:%s:%d", row.provider, row.keyIdx)
			if m.pendingConfirm != confirmID {
				m.pendingConfirm = confirmID
				m.toast = fmt.Sprintf(i18n.T("Press delete/x again to delete %s Key #%d", "%s Key #%d anahtarını silmek için tekrar delete/x tuşuna basın"), row.provider, row.keyIdx+1)
				return m, nil
			}
			m.pendingConfirm = ""
			if err := m.cfg.RemoveAPIKeyAt(row.provider, row.keyIdx); err != nil {
				m.errMsg = err.Error()
			} else {
				m.clearProviderProbes(row.provider)
				m.clampCursor(m.buildRows())
				m.saveNow(fmt.Sprintf(i18n.T("Deleted %s Key #%d", "%s Key #%d silindi"), row.provider, row.keyIdx+1))
			}
		case isMoveUpKey(key):
			m.pendingConfirm = ""
			if len(stored) <= 1 {
				m.toast = i18n.T("At least 2 stored keys required to reorder", "Sıralamak için bu sağlayıcıda en az 2 kayıtlı anahtar olmalı")
			} else if row.keyIdx == 0 {
				m.toast = i18n.T("This key is already #1", "Bu anahtar zaten 1. sırada")
			} else if m.cfg.MoveAPIKey(row.provider, row.keyIdx, -1) {
				m.clearProviderProbes(row.provider)
				newIdx := row.keyIdx - 1
				m.focusRowMatch(func(r settingsRow) bool {
					return r.id == "stored_key" && r.provider == row.provider && r.keyIdx == newIdx
				})
				m.saveNow(fmt.Sprintf(i18n.T("%s key moved up to #%d", "%s anahtarı #%d. sıraya yükseldi"), row.provider, newIdx+1))
			}
		case isMoveDownKey(key):
			m.pendingConfirm = ""
			if len(stored) <= 1 {
				m.toast = i18n.T("At least 2 stored keys required to reorder", "Sıralamak için bu sağlayıcıda en az 2 kayıtlı anahtar olmalı")
			} else if row.keyIdx >= len(stored)-1 {
				m.toast = i18n.T("This key is already last", "Bu anahtar zaten son sırada")
			} else if m.cfg.MoveAPIKey(row.provider, row.keyIdx, 1) {
				m.clearProviderProbes(row.provider)
				newIdx := row.keyIdx + 1
				m.focusRowMatch(func(r settingsRow) bool {
					return r.id == "stored_key" && r.provider == row.provider && r.keyIdx == newIdx
				})
				m.saveNow(fmt.Sprintf(i18n.T("%s key moved down to #%d", "%s anahtarı #%d. sıraya indi"), row.provider, newIdx+1))
			}
		}
	case "openai_base_url":
		if key == "enter" || key == " " || key == "e" {
			cmd := m.openInput(promptSetOpenAIBaseURL, "", "https://api.openai.com/v1", m.cfg.LLM.OpenAIBaseURL, false)
			return m, cmd
		}
	case "ollama_endpoint":
		if key == "enter" || key == " " || key == "e" {
			cmd := m.openInput(promptSetOllamaEndpoint, "", "http://localhost:11434/v1", m.cfg.LLM.OllamaEndpoint, false)
			return m, cmd
		}
	}
	return m, nil
}

func (m SettingsModel) handleRadarsTabRow(row settingsRow, key string) (tea.Model, tea.Cmd) {
	switch row.id {
	case "new_radar":
		if key == "enter" || key == " " || key == "n" {
			cmd := m.openInput(promptNewRadarName, "", i18n.T("new-radar-name", "yeni-radar-adi"), "", false)
			return m, cmd
		}
	case "sync_presets":
		if key == "enter" || key == " " {
			if m.pendingConfirm != "sync_presets" {
				m.pendingConfirm = "sync_presets"
				m.toast = i18n.T("Press Enter/Space again to reset all 6 built-in presets", "6 varsayılan şablonu sıfırlamak için tekrar Enter/Space basın")
				return m, nil
			}
			m.pendingConfirm = ""
			added, updated, removed := m.cfg.SyncPresets(true)
			m.saveNow(fmt.Sprintf(i18n.T("6 balanced presets synced (+%d/~%d/-%d)", "6 dengeli preset senkronize edildi (+%d/~%d/-%d)"), len(added), len(updated), len(removed)))
		}
	case "radar_row":
		r, ok := m.cfg.Radars[row.radar]
		if !ok {
			return m, nil
		}
		switch key {
		case " ":
			m.pendingConfirm = ""
			r.Enabled = !r.Enabled
			m.cfg.Radars[row.radar] = r
			m.saveNow(fmt.Sprintf(i18n.T("Radar %s -> enabled=%v", "Radar %s -> aktif=%v"), row.radar, r.Enabled))
		case "enter", "e":
			m.pendingConfirm = ""
			m.editingRadar = row.radar
			m.radarFieldIdx = 0
		case "x", "delete", "backspace":
			if len(m.cfg.Radars) <= 1 {
				m.errMsg = i18n.T("At least 1 radar profile must remain", "En az 1 radar profili kalmalıdır")
				return m, nil
			}
			confirmID := "del_radar:" + row.radar
			if m.pendingConfirm != confirmID {
				m.pendingConfirm = confirmID
				m.toast = fmt.Sprintf(i18n.T("Press delete/x again to delete radar %q", "%q radarını silmek için tekrar delete/x tuşuna basın"), row.radar)
				return m, nil
			}
			m.pendingConfirm = ""
			delete(m.cfg.Radars, row.radar)
			m.clampCursor(m.buildRows())
			m.saveNow(i18n.T("Deleted radar: ", "Radar silindi: ") + row.radar)
		}
	}
	return m, nil
}

func (m SettingsModel) handleRadarEditorKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	r, ok := m.cfg.Radars[m.editingRadar]
	if !ok {
		m.editingRadar = ""
		return m, nil
	}
	const numFields = 13

	switch msg.String() {
	case "ctrl+c", "esc", "q":
		m.editingRadar = ""
		return m, nil
	case "up", "k":
		if m.radarFieldIdx > 0 {
			m.radarFieldIdx--
		}
		return m, nil
	case "down", "j":
		if m.radarFieldIdx < numFields-1 {
			m.radarFieldIdx++
		}
		return m, nil
	}

	key := msg.String()
	switch m.radarFieldIdx {
	case 0:
		if key == " " || key == "enter" || key == "left" || key == "right" {
			r.Enabled = !r.Enabled
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(m.editingRadar + i18n.T(" status updated", " durumu güncellendi"))
		}
	case 1:
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarDesc, "", i18n.T("Radar description...", "Radar açıklaması..."), r.Description, false)
		}
	case 2:
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarStars, "", "15..450", r.Stars, false)
		}
	case 3:
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarLangs, "", "Go, Rust, TypeScript", strings.Join(r.Languages, ", "), false)
		}
	case 4:
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarKeywords, "", "database, proxy, compiler", strings.Join(r.Keywords, ", "), false)
		}
	case 5:
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarExcludes, "", "mcp, agent, claude", strings.Join(r.ExcludeKeywords, ", "), false)
		}
	case 6:
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarTopics, "", "ebpf, wasm", strings.Join(r.Topics, ", "), false)
		}
	case 7:
		if key == "left" || key == "h" {
			r.PushedWithinDays = maxInt(0, r.PushedWithinDays-2)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("pushed_within_days updated", "pushed_within_days güncellendi"))
		} else if key == "right" || key == "l" {
			r.PushedWithinDays = minInt(365, r.PushedWithinDays+2)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("pushed_within_days updated", "pushed_within_days güncellendi"))
		}
	case 8:
		if key == "left" || key == "h" {
			r.CreatedWithinDays = maxInt(0, r.CreatedWithinDays-15)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("created_within_days updated", "created_within_days güncellendi"))
		} else if key == "right" || key == "l" {
			r.CreatedWithinDays = minInt(730, r.CreatedWithinDays+15)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("created_within_days updated", "created_within_days güncellendi"))
		}
	case 9:
		if key == "left" || key == "h" {
			r.BatchSize = maxInt(5, r.EffectiveBatchSize()-5)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("batch_size updated", "batch_size güncellendi"))
		} else if key == "right" || key == "l" {
			r.BatchSize = minInt(100, r.EffectiveBatchSize()+5)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("batch_size updated", "batch_size güncellendi"))
		}
	case 10:
		if key == " " || key == "enter" || key == "left" || key == "right" {
			r.GoodFirstIssues = !r.GoodFirstIssues
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("good_first_issues updated", "good_first_issues güncellendi"))
		}
	case 11:
		if key == " " || key == "enter" || key == "left" || key == "right" {
			sorts := []string{"", "stars", "updated"}
			cur := 0
			for i, s := range sorts {
				if s == r.SearchSort {
					cur = i
					break
				}
			}
			r.SearchSort = sorts[(cur+1)%len(sorts)]
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("search_sort updated", "search_sort güncellendi"))
		}
	case 12:
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarPrompt, "", i18n.T("Custom LLM scoring criteria for this radar...", "Bu radara özel LLM puanlama kriteri..."), r.Prompt, false)
		}
	}
	return m, nil
}

func (m SettingsModel) handleDefaultsTabRow(row settingsRow, key string) (tea.Model, tea.Cmd) {
	switch row.id {
	case "min_score":
		if key == "left" || key == "h" {
			if m.cfg.Defaults.MinScore > 1 {
				m.cfg.Defaults.MinScore--
				m.saveNow(fmt.Sprintf(i18n.T("Min score: %d", "Min puan: %d"), m.cfg.Defaults.MinScore))
			}
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			if m.cfg.Defaults.MinScore < 10 {
				m.cfg.Defaults.MinScore++
				m.saveNow(fmt.Sprintf(i18n.T("Min score: %d", "Min puan: %d"), m.cfg.Defaults.MinScore))
			}
		}
	case "min_readme":
		if key == "left" || key == "h" {
			m.cfg.Defaults.MinReadmeChars = maxInt(0, m.cfg.Defaults.MinReadmeChars-50)
			m.saveNow(fmt.Sprintf(i18n.T("Min README: %d chars", "Min README: %d kr"), m.cfg.Defaults.MinReadmeChars))
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			m.cfg.Defaults.MinReadmeChars = minInt(2000, m.cfg.Defaults.MinReadmeChars+50)
			m.saveNow(fmt.Sprintf(i18n.T("Min README: %d chars", "Min README: %d kr"), m.cfg.Defaults.MinReadmeChars))
		}
	case "max_readme":
		if key == "left" || key == "h" {
			m.cfg.Defaults.ReadmeMaxChars = maxInt(400, m.cfg.Defaults.ReadmeMaxChars-200)
			m.saveNow(fmt.Sprintf(i18n.T("Max README trim: %d chars", "Max README kırpma: %d kr"), m.cfg.Defaults.ReadmeMaxChars))
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			m.cfg.Defaults.ReadmeMaxChars = minInt(12000, m.cfg.Defaults.ReadmeMaxChars+200)
			m.saveNow(fmt.Sprintf(i18n.T("Max README trim: %d chars", "Max README kırpma: %d kr"), m.cfg.Defaults.ReadmeMaxChars))
		}
	case "req_license":
		if key == " " || key == "enter" || key == "left" || key == "right" {
			m.cfg.Defaults.RequireLicense = !m.cfg.Defaults.RequireLicense
			m.saveNow(fmt.Sprintf(i18n.T("Require real license: %v", "Katı lisans şartı: %v"), m.cfg.Defaults.RequireLicense))
		}
	case "req_ci":
		if key == " " || key == "enter" || key == "left" || key == "right" {
			m.cfg.Defaults.RequireCIOrRelease = !m.cfg.Defaults.RequireCIOrRelease
			m.saveNow(fmt.Sprintf(i18n.T("Require CI/Release: %v", "Katı CI/Release şartı: %v"), m.cfg.Defaults.RequireCIOrRelease))
		}
	}
	return m, nil
}

func (m SettingsModel) buildRows() []settingsRow {
	var rows []settingsRow

	switch m.tab {
	case settingsTabLLM:
		rows = append(rows,
			settingsRow{kind: itemAction, id: "test_chain_btn", label: i18n.T("[Test Active API & Fallback Chain]", "[Aktif API & Fallback Zincirini Test Et]"), value: i18n.T("t: selected · T: full chain", "t: seçili · T: tüm zincir")},
			settingsRow{kind: itemAction, id: "primary_provider", label: i18n.T("Primary Provider", "Birincil Sağlayıcı"), value: "< " + m.cfg.LLM.Provider + " >"},
			settingsRow{kind: itemAction, id: "language", label: i18n.T("Language (UI & LLM)", "Dil (Arayüz & LLM)"), value: "< " + m.cfg.Language + " >"},
			settingsRow{kind: itemAction, id: "batch_size", label: i18n.T("RPD Batch Size (batch_size)", "RPD Paket Boyutu (batch_size)"), value: fmt.Sprintf(i18n.T("< %d repos / single HTTP req >", "< %d repo / tek HTTP isteği >"), m.cfg.LLM.BatchSize)},
			settingsRow{kind: itemAction, id: "max_repos", label: i18n.T("Cap per Scan (max_repos)", "Tarama Başına Tavan (max_repos)"), value: fmt.Sprintf(i18n.T("< %d repos >", "< %d repo >"), m.cfg.LLM.MaxReposPerScan)},
			settingsRow{kind: itemAction, id: "concurrency", label: i18n.T("Concurrent Workers (concurrency)", "Eşzamanlı Worker (concurrency)"), value: fmt.Sprintf("< %d >", m.cfg.LLM.Concurrency)},
			settingsRow{kind: itemAction, id: "delay_ms", label: i18n.T("Request Delay (RPM guard)", "İstek Arası Bekleme (RPM koruma)"), value: fmt.Sprintf("< %d ms >", m.cfg.LLM.RequestDelayMs)},
			settingsRow{kind: itemAction, id: "save_unscored", label: i18n.T("Zero Data Loss ([--] Last Resort)", "Sıfır Veri Kaybı ([--] Son Halka)"), value: boolCheck(m.cfg.LLM.SaveUnscoredOnFailure)},
			settingsRow{kind: itemHeader, label: i18n.T("── Fallback Provider Order (Space: toggle · u/d: move · t: test) ──", "── Yedek Sağlayıcı Sırası (Space: aç/kapa · u/d: taşı · t: test) ──")},
		)
		fb := m.cfg.VisibleFallbackProviders()
		for rankIdx, p := range fb {
			rows = append(rows, settingsRow{
				kind:     itemAction,
				id:       "fb_provider",
				provider: p,
				label:    fmt.Sprintf("[x] %d. %-10s", rankIdx+1, p),
				value:    m.providerKeySummary(p),
			})
		}
		for _, p := range config.AllProviders() {
			if strings.EqualFold(p, m.cfg.LLM.Provider) || indexOfStr(fb, p) >= 0 {
				continue
			}
			rows = append(rows, settingsRow{
				kind:     itemAction,
				id:       "fb_provider",
				provider: p,
				label:    fmt.Sprintf("[ ] ·  %-10s", p),
				value:    m.providerKeySummary(p),
			})
		}

		inspectedProv := config.AllProviders()[m.modelProvIdx]
		rows = append(rows,
			settingsRow{kind: itemHeader, label: i18n.T("── Provider Model Chain (Space: toggle · u/d: move · f: fetch · t: test) ──", "── Sağlayıcı Model Zinciri (Space: aç/kapa · u/d: taşı · f: getir · t: test) ──")},
			settingsRow{kind: itemAction, id: "model_provider_picker", label: i18n.T("Model List Provider", "Düzenlenen Model Listesi"), value: "< " + inspectedProv + " >"},
			settingsRow{kind: itemAction, id: "fetch_live_models", label: i18n.T("[Fetch Live Models from API]", "[Canlı Modelleri API'den Getir]"), value: "f"},
		)
		activeModels := m.cfg.EffectiveModels(inspectedProv)
		for idx, mdl := range activeModels {
			rows = append(rows, settingsRow{
				kind:     itemAction,
				id:       "model_item",
				provider: inspectedProv,
				model:    mdl,
				label:    fmt.Sprintf("[x] %d. %s", idx+1, mdl),
				value:    config.ModelQuotaHint(inspectedProv, mdl),
			})
		}
		availableModels := m.discoveredModels[inspectedProv]
		if len(availableModels) == 0 {
			availableModels = config.KnownModelCatalog(inspectedProv)
		} else {
			// Append seed defaults after live results if not already present.
			for _, seed := range config.KnownModelCatalog(inspectedProv) {
				if indexOfStr(availableModels, seed) < 0 {
					availableModels = append(availableModels, seed)
				}
			}
		}
		for _, mdl := range availableModels {
			if indexOfStr(activeModels, mdl) >= 0 {
				continue
			}
			hint := config.ModelQuotaHint(inspectedProv, mdl)
			if len(m.discoveredModels[inspectedProv]) > 0 {
				hint = i18n.T("Live (/models)", "Canlı (/models)")
			}
			rows = append(rows, settingsRow{
				kind:     itemAction,
				id:       "model_item",
				provider: inspectedProv,
				model:    mdl,
				label:    fmt.Sprintf("[ ] ·  %s", mdl),
				value:    hint,
			})
		}
		rows = append(rows, settingsRow{
			kind:  itemAction,
			id:    "add_custom_model",
			label: i18n.T("[+ Add Custom Model ID]", "[+ Özel Model Adı Yazarak Ekle]"),
			value: inspectedProv,
		})

	case settingsTabKeys:
		ghVal := config.MaskSecret(m.cfg.EffectiveGitHubToken())
		switch m.cfg.GitHubTokenSource() {
		case "gh-cli":
			ghVal += " [GH CLI]"
		case "env":
			ghVal += " [ENV]"
		}
		rows = append(rows,
			settingsRow{kind: itemAction, id: "test_chain_btn", label: i18n.T("[Test GitHub & All Active API Keys]", "[GitHub & Tüm Aktif API Anahtarlarını Test Et]"), value: "Enter/T"},
			settingsRow{kind: itemHeader, label: i18n.T("── GitHub GraphQL Access (Enter: edit · t: test · x: clear) ──", "── GitHub GraphQL Erişimi (Enter: düzenle · t: test · x: temizle) ──")},
			settingsRow{kind: itemAction, id: "github_token", label: "GitHub Token", value: ghVal},
			settingsRow{kind: itemHeader, label: i18n.T("── Multi-Key LLM Pools (Enter: add · u/d: move · t: test · x: del) ──", "── Çoklu LLM Anahtarları (Enter: ekle · u/d: taşı · t: test · x: sil) ──")},
		)
		for _, p := range []string{"gemini", "groq", "openai", "anthropic"} {
			allKeys := m.cfg.EffectiveAPIKeys(p)
			stored := m.cfg.ConfigStoredKeys(p)
			rows = append(rows, settingsRow{
				kind:     itemAction,
				id:       "add_key",
				provider: p,
				label:    fmt.Sprintf(i18n.T("[+ Add %s API Key]", "[+ %s Yeni API Anahtarı Ekle]"), strings.ToUpper(p)),
				value:    fmt.Sprintf(i18n.T("Active pool: %d keys", "Aktif havuz: %d anahtar"), len(allKeys)),
			})
			for _, ke := range allKeys {
				if ke.Source == "env" {
					rows = append(rows, settingsRow{
						kind:  itemHeader,
						label: fmt.Sprintf(i18n.T("    • %s  [ENV - read-only]", "    • %s  [ENV - salt okunur]"), config.MaskSecret(ke.Key)),
					})
				}
			}
			for i, sk := range stored {
				effIdx := i + 1
				for ei, ke := range allKeys {
					if ke.Key == sk {
						effIdx = ei + 1
						break
					}
				}
				valBadge := "[config.toml · t: test]"
				if pr, ok := m.keyProbeStatuses[fmt.Sprintf("%s#%d", p, effIdx)]; ok {
					if pr.OK {
						valBadge = fmt.Sprintf("[config.toml · ✓ %dms]", pr.Latency.Milliseconds())
					} else {
						valBadge = i18n.T("[config.toml · ✗ ERROR]", "[config.toml · ✗ HATA]")
					}
				}
				rows = append(rows, settingsRow{
					kind:     itemAction,
					id:       "stored_key",
					provider: p,
					keyIdx:   i,
					label:    fmt.Sprintf("    Key #%d: %s", i+1, config.MaskSecret(sk)),
					value:    valBadge,
				})
			}
		}
		rows = append(rows,
			settingsRow{kind: itemHeader, label: i18n.T("── Custom API Endpoints (Enter: edit · t: test) ──", "── Özel API Uç Noktaları (Enter: düzenle · t: test) ──")},
			settingsRow{kind: itemAction, id: "openai_base_url", label: "OpenAI / OpenRouter Base URL", value: m.cfg.LLM.OpenAIBaseURL},
			settingsRow{kind: itemAction, id: "ollama_endpoint", label: i18n.T("Local Ollama Endpoint", "Lokal Ollama Endpoint"), value: m.cfg.EffectiveOllamaEndpoint()},
		)

	case settingsTabRadars:
		rows = append(rows,
			settingsRow{kind: itemAction, id: "new_radar", label: i18n.T("[+ Create New Custom Radar Profile]", "[+ Yeni Özel Radar Profili Oluştur]"), value: "n"},
			settingsRow{kind: itemAction, id: "sync_presets", label: i18n.T("[Sync 6 Balanced Default Presets]", "[6 Dengeli Varsayılan Şablonu Senkronize Et]"), value: "P"},
			settingsRow{kind: itemHeader, label: i18n.T("── Saved Radars (Space: toggle · Enter: edit · x: del) ──", "── Kayıtlı Radarlar (Space: aç/kapa · Enter: düzenle · x: sil) ──")},
		)
		var names []string
		for name := range m.cfg.Radars {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			r := m.cfg.Radars[name]
			box := "[ ]"
			if r.Enabled {
				box = "[x]"
			}
			rows = append(rows, settingsRow{
				kind:  itemAction,
				id:    "radar_row",
				radar: name,
				label: fmt.Sprintf("%s %-16s", box, name),
				value: fmt.Sprintf("stars:%s · batch:%d · %s", r.Stars, r.EffectiveBatchSize(), strings.Join(r.Languages, "/")),
			})
		}

	case settingsTabDefaults:
		rows = append(rows,
			settingsRow{kind: itemHeader, label: i18n.T("── Global Quality Thresholds & 0-Token Go Filter ──", "── Global Kalite Barajları ve 0-Token Go Filtresi ──")},
			settingsRow{kind: itemAction, id: "min_score", label: i18n.T("Minimum LLM Score (min_score)", "Minimum LLM Puan Barajı (min_score)"), value: fmt.Sprintf("< %d / 10 >", m.cfg.Defaults.MinScore)},
			settingsRow{kind: itemAction, id: "min_readme", label: i18n.T("Minimum README Length", "Minimum README Uzunluğu"), value: fmt.Sprintf(i18n.T("< %d chars >", "< %d karakter >"), m.cfg.Defaults.MinReadmeChars)},
			settingsRow{kind: itemAction, id: "max_readme", label: i18n.T("LLM Max README Trim", "LLM Maksimum README Kırpma"), value: fmt.Sprintf(i18n.T("< %d chars >", "< %d karakter >"), m.cfg.Defaults.ReadmeMaxChars)},
			settingsRow{kind: itemAction, id: "req_license", label: i18n.T("Require Real License (excl. NOASSERTION)", "Gerçek Lisans Zorunluluğu (NOASSERTION hariç)"), value: boolCheck(m.cfg.Defaults.RequireLicense)},
			settingsRow{kind: itemAction, id: "req_ci", label: i18n.T("Require CI Workflow or Release/Tag", "En Az 1 CI Workflow veya Release/Tag Şartı"), value: boolCheck(m.cfg.Defaults.RequireCIOrRelease)},
		)
	}
	return rows
}

func (m SettingsModel) providerKeySummary(provider string) string {
	if provider == "ollama" {
		return i18n.T("local endpoint", "lokal uç nokta")
	}
	n := len(m.cfg.EffectiveAPIKeys(provider))
	if n == 0 {
		if provider == "openai" && !strings.Contains(strings.ToLower(m.cfg.LLM.OpenAIBaseURL), "api.openai.com") && strings.TrimSpace(m.cfg.LLM.OpenAIBaseURL) != "" {
			return i18n.T("custom URL (no key needed)", "özel URL (anahtarsız hazır)")
		}
		return i18n.T("(no key — skipped)", "(anahtar yok — atlanır)")
	}
	return fmt.Sprintf(i18n.T("%d keys ready", "%d anahtar hazır"), n)
}

func (m *SettingsModel) clampCursor(rows []settingsRow) {
	if len(rows) == 0 {
		m.cursor = 0
		return
	}
	if m.cursor >= len(rows) {
		m.cursor = len(rows) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	if rows[m.cursor].kind == itemHeader {
		for i := m.cursor; i < len(rows); i++ {
			if rows[i].kind == itemAction {
				m.cursor = i
				return
			}
		}
		for i := m.cursor; i >= 0; i-- {
			if rows[i].kind == itemAction {
				m.cursor = i
				return
			}
		}
	}
}

func (m *SettingsModel) moveCursor(rows []settingsRow, delta int) {
	next := m.cursor + delta
	for next >= 0 && next < len(rows) {
		if rows[next].kind == itemAction {
			m.cursor = next
			return
		}
		next += delta
	}
}

func (m SettingsModel) View() string {
	var b strings.Builder

	var tabs []string
	for i := 0; i < settingsTabCount; i++ {
		title := settingsTabTitle(i)
		if i == m.tab {
			tabs = append(tabs, tuiTabActive.Render(title))
		} else {
			tabs = append(tabs, tuiTabInactive.Render(title))
		}
	}
	b.WriteString(fmt.Sprintf("%s  %s\n", tuiHeaderStyle.Render(i18n.T("prestar settings", "prestar ayarlar")), strings.Join(tabs, " ")))

	totalW := m.width
	if totalW <= 0 {
		totalW = 120
	}
	if totalW < 40 {
		totalW = 40
	}
	leftW := totalW * 54 / 100
	rightW := totalW - leftW - 6
	if leftW < 18 {
		leftW = 18
	}
	if rightW < 18 {
		rightW = 18
	}
	paneH := maxInt(8, m.height-6)

	var leftContent string
	if m.tab == settingsTabRadars && m.editingRadar != "" {
		leftContent = clipLines(m.renderRadarSubEditor(maxInt(14, leftW-4), paneH), paneH)
	} else {
		leftContent = clipLines(m.renderRowsPane(maxInt(14, leftW-4), paneH), paneH)
	}
	rightContent := clipLines(m.renderPreviewPane(maxInt(14, rightW-4), paneH), paneH)

	leftPane := tuiPaneBorder.Width(leftW).Height(paneH).MaxHeight(paneH + 2).Render(leftContent)
	rightPane := tuiPaneBorder.Width(rightW).Height(paneH).MaxHeight(paneH + 2).Render(rightContent)
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane) + "\n")

	if m.promptMode != promptNone {
		b.WriteString(i18n.T("Enter value: ", "Değer girin: ") + m.input.View() + "  " + tuiDim.Render(i18n.T("(Enter: save · Esc: cancel)", "(Enter: kaydet · Esc: iptal)")) + "\n")
	} else if m.testing {
		b.WriteString(m.spinner.View() + " " + m.testingLabel + "\n")
	} else if m.errMsg != "" {
		b.WriteString(tuiErrStyle.Render(i18n.T("Error: ", "Hata: ")+m.errMsg) + "\n")
	} else if m.toast != "" {
		b.WriteString(tuiToastStyle.Render(m.toast) + "\n")
	}

	backHint := i18n.T("q/Esc: quit", "q/Esc: çık")
	if m.embedded {
		backHint = i18n.T("q/Esc: back to repos", "q/Esc: repolara dön")
	}
	if m.tab == settingsTabRadars && m.editingRadar != "" {
		backHint = i18n.T("Esc: back to radar list", "Esc: radar listesine dön")
	}
	b.WriteString(tuiDim.Render(i18n.T("Tab/1-4: tab · ↑/↓: navigate · Space/Enter/←/→: change · u/d: reorder · t/T: API test · ", "Tab/1-4: sekme · ↑/↓: gezin · Space/Enter/←/→: değiştir · u/d: öncelik taşı · t/T: API test · ") + backHint))
	return b.String()
}

func (m SettingsModel) renderRowsPane(maxW, maxH int) string {
	rows := m.buildRows()
	start := 0
	if m.cursor >= maxH {
		start = m.cursor - maxH + 1
	}
	var lines []string
	for i := start; i < len(rows) && len(lines) < maxH; i++ {
		row := rows[i]
		if row.kind == itemHeader {
			lines = append(lines, tuiSectionHead.Render(truncateRunes(row.label, maxW)))
			continue
		}
		raw := row.label
		if row.value != "" {
			raw = fmt.Sprintf("%-34s %s", row.label, row.value)
		}
		avail := maxInt(12, maxW-2)
		if i == m.cursor {
			lines = append(lines, tuiCursorArrow.Render("> ")+tuiActiveItem.Render(truncateRunes(raw, avail)))
		} else {
			clipped := truncateRunes(raw, avail)
			if row.value != "" && len([]rune(row.label)) < avail-2 {
				valSpace := maxInt(0, avail-35)
				lbl := truncateRunes(row.label, minInt(34, avail))
				if valSpace > 3 {
					clipped = fmt.Sprintf("%-34s %s", lbl, tuiDim.Render(truncateRunes(row.value, valSpace)))
				} else {
					clipped = truncateRunes(raw, avail)
				}
			}
			lines = append(lines, "  "+clipped)
		}
	}
	return strings.Join(lines, "\n")
}

func (m SettingsModel) renderRadarSubEditor(maxW, maxH int) string {
	r := m.cfg.Radars[m.editingRadar]
	sortLabel := r.SearchSort
	if sortLabel == "" {
		sortLabel = "best-match"
	}
	fields := [][2]string{
		{i18n.T("Enabled (Space)", "Durum (Space)"), boolCheck(r.Enabled)},
		{i18n.T("Description (Enter)", "Açıklama (Enter)"), r.Description},
		{i18n.T("Star Range (Enter)", "Yıldız Aralığı (Enter)"), r.Stars},
		{i18n.T("Languages (Enter)", "Diller (Enter)"), strings.Join(r.Languages, ", ")},
		{i18n.T("Keywords (Enter)", "Anahtar Kelimeler (Enter)"), strings.Join(r.Keywords, ", ")},
		{i18n.T("Exclude Keywords (Enter)", "Negatif Filtre / Exclude (Enter)"), strings.Join(r.ExcludeKeywords, ", ")},
		{i18n.T("Topics (Enter)", "Topics (Enter)"), strings.Join(r.Topics, ", ")},
		{i18n.T("Pushed Within Days (←/→)", "Son Commit Günü (←/→)"), strconv.Itoa(r.PushedWithinDays) + i18n.T(" days", " gün")},
		{i18n.T("Max Repo Age Days (←/→)", "Maks. Repo Yaşı (←/→)"), strconv.Itoa(r.CreatedWithinDays) + i18n.T(" days (0=unlimited)", " gün (0=sınırsız)")},
		{i18n.T("Batch Size (←/→)", "Batch Boyutu (←/→)"), strconv.Itoa(r.EffectiveBatchSize()) + i18n.T(" repos", " repo")},
		{i18n.T("Good First Issue (Space)", "Good First Issue (Space)"), boolCheck(r.GoodFirstIssues)},
		{i18n.T("Search Sort (Space)", "Arama Sıralaması (Space)"), "< " + sortLabel + " >"},
		{i18n.T("Custom LLM Prompt (Enter)", "LLM Özel Prompt (Enter)"), truncateRunes(r.Prompt, 40)},
	}

	var lines []string
	lines = append(lines, tuiSectionHead.Render(i18n.T("Radar Editor: ", "Radar Düzenleyici: ")+m.editingRadar+i18n.T(" (Esc: back)", " (Esc: geri)")))
	lines = append(lines, "")
	for i, f := range fields {
		if len(lines) >= maxH {
			break
		}
		line := fmt.Sprintf("%-30s %s", f[0], f[1])
		if i == m.radarFieldIdx {
			lines = append(lines, tuiCursorArrow.Render("> ")+tuiActiveItem.Render(truncateRunes(line, maxInt(12, maxW-2))))
		} else {
			lines = append(lines, "  "+truncateRunes(line, maxInt(12, maxW-2)))
		}
	}
	return strings.Join(lines, "\n")
}

func (m SettingsModel) renderPreviewPane(maxW, maxH int) string {
	wrap := lipgloss.NewStyle().Width(maxInt(28, maxW))
	var b strings.Builder

	if m.tab == settingsTabRadars {
		targetRadar := m.editingRadar
		if targetRadar == "" {
			rows := m.buildRows()
			if m.cursor < len(rows) && rows[m.cursor].radar != "" {
				targetRadar = rows[m.cursor].radar
			}
		}
		if targetRadar != "" {
			if r, ok := m.cfg.Radars[targetRadar]; ok {
				b.WriteString(tuiSectionHead.Render(i18n.T("Live Radar & GraphQL Query Preview", "Canlı Radar & GraphQL Sorgu Önizlemesi")) + "\n\n")
				b.WriteString(tuiActiveItem.Render(targetRadar) + "\n")
				b.WriteString(wrap.Render(r.Description) + "\n\n")
				queries := github.BuildSearchQueries(r, time.Now().UTC())
				b.WriteString(tuiScore8.Render(fmt.Sprintf(i18n.T("Generated GitHub Queries (%d parts):", "Üretilen GitHub Sorguları (%d parça):"), len(queries))) + "\n")
				for idx, q := range queries {
					b.WriteString(wrap.Render(fmt.Sprintf("%d) %s", idx+1, q)) + "\n\n")
				}
				if len(r.ExcludeKeywords) > 0 {
					b.WriteString(tuiBadgeOK.Render(i18n.T("0-Token Go Negative Filter:", "0-Token Go Negatif Filtre:")) + "\n")
					b.WriteString(wrap.Render(strings.Join(r.ExcludeKeywords, ", ")) + "\n")
				}
				return b.String()
			}
		}
	}

	b.WriteString(tuiSectionHead.Render(i18n.T("Live 3D Fallback Matrix & API Status", "Canlı 3D Fallback Matrisi & API Durumu")) + "\n")
	if m.configPath != "" {
		b.WriteString(tuiDim.Render(truncateRunes(m.configPath, maxW)) + "\n")
	}
	if m.ghProbeOK != nil {
		if *m.ghProbeOK {
			b.WriteString(tuiBadgeOK.Render("GitHub: ✓ "+truncateRunes(m.ghProbeSummary, maxW-12)) + "\n")
		} else {
			b.WriteString(tuiErrStyle.Render("GitHub: ✗ "+truncateRunes(m.ghProbeSummary, maxW-12)) + "\n")
		}
	}
	b.WriteString("\n")

	if strings.EqualFold(m.cfg.LLM.Provider, "none") {
		b.WriteString(tuiScore9.Render(i18n.T("LLM disabled (none) — Running strict 0-RPD Go filter only.", "LLM devre dışı (none) — Sadece 0-RPD katı Go filtresi çalışır.")) + "\n")
		return b.String()
	}

	chain := m.cfg.BuildFallbackChain()
	if len(chain) == 0 {
		b.WriteString(tuiErrStyle.Render(i18n.T("No active LLM targets! Add at least one key in '2. API KEYS'.", "Aktif LLM hedefi yok! '2. API ANAHTARLARI' sekmesinden en az bir anahtar ekleyin.")) + "\n")
		return b.String()
	}

	usedLines := 5
	for i, t := range chain {
		if usedLines >= maxH-3 {
			b.WriteString(tuiDim.Render(fmt.Sprintf(i18n.T("  ... +%d more fallback steps\n", "  ... +%d ek fallback adımı daha\n"), len(chain)-i)))
			break
		}
		statusBadge := ""
		errLine := ""
		if pr, tested := m.probeStatuses[t.Label()]; tested {
			if pr.OK {
				statusBadge = " " + tuiBadgeOK.Render(fmt.Sprintf("✓ %dms", pr.Latency.Milliseconds()))
			} else {
				statusBadge = " " + tuiErrStyle.Render(i18n.T("✗ ERROR", "✗ HATA"))
				errLine = "    " + tuiErrStyle.Render(truncateRunes(pr.Error, maxW-5)) + "\n"
			}
		}

		step := fmt.Sprintf("%2d. %s/%s [%s]", i+1, t.Provider, t.Model, t.MaskedKey())
		b.WriteString(truncateRunes(step, maxInt(16, maxW-10)) + statusBadge + "\n")
		usedLines++
		if errLine != "" {
			b.WriteString(errLine)
			usedLines++
		} else {
			hint := config.ModelQuotaHint(t.Provider, t.Model)
			b.WriteString("    " + tuiDim.Render(truncateRunes(hint+" · "+t.BaseURL, maxW-4)) + "\n")
			usedLines++
		}
	}

	b.WriteString("\n")
	if m.cfg.LLM.SaveUnscoredOnFailure {
		b.WriteString(tuiBadgeOK.Render(i18n.T("✓ Last Resort: Zero Data Loss ([--] SQLite save enabled)", "✓ Son Halka: Sıfır Veri Kaybı ([--] SQLite kaydı aktif)")))
	} else {
		b.WriteString(tuiDim.Render(i18n.T("· Last Resort: Unscored save disabled", "· Son Halka: Puansız kayıt kapalı")))
	}
	return b.String()
}

func boolCheck(b bool) string {
	if b {
		return i18n.T("[x] Enabled", "[x] Aktif")
	}
	return i18n.T("[ ] Disabled", "[ ] Kapalı")
}

func indexOfStr(slice []string, target string) int {
	for i, s := range slice {
		if strings.EqualFold(s, target) {
			return i
		}
	}
	return -1
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		t := strings.TrimSpace(part)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

func truncateRunes(s string, maxLen int) string {
	if maxLen <= 3 {
		return s
	}
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen-1]) + "…"
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// RunSettings bağımsız 4 sekmeli TUI Ayarlar Stüdyosunu başlatır.
func RunSettings(configPath string, cfg *config.Config) error {
	p := tea.NewProgram(NewSettingsModel(configPath, cfg, false), tea.WithAltScreen())
	_, err := p.Run()
	return err
}
