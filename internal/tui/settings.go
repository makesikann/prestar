package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/i18n"
	"github.com/makesikann/prestar/internal/llm"
)

const (
	settingsTabRadars = iota
	settingsTabDefaults
	settingsTabKeys
	settingsTabLLM
	settingsTabCount
)

func settingsTabTitle(idx int) string {
	switch idx {
	case settingsTabRadars:
		return i18n.T("1. RADAR PROFILES", "1. RADAR PROFİLLERİ")
	case settingsTabDefaults:
		return i18n.T("2. FILTERS & THRESHOLDS", "2. FİLTRE & BARAJLAR")
	case settingsTabKeys:
		return i18n.T("3. API KEYS", "3. API ANAHTARLARI")
	case settingsTabLLM:
		return "4. LLM & FALLBACK"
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

type oauthCodeMsg struct {
	dc  github.DeviceCodeResponse
	err error
}

type oauthDoneMsg struct {
	token string
	err   error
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
	oauthCancel      context.CancelFunc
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
	case oauthCodeMsg:
		if msg.err != nil {
			m.testing = false
			m.testingLabel = ""
			m.errMsg = fmt.Sprintf(i18n.T("GitHub OAuth failed: %v", "GitHub OAuth başarısız: %v"), msg.err)
			return m, nil
		}
		_ = OpenURL(msg.dc.VerificationURI)
		ctx, cancel := context.WithCancel(context.Background())
		m.oauthCancel = cancel
		m.testing = true
		m.testingLabel = fmt.Sprintf(i18n.T("GitHub code: %s — Open %s (Esc to cancel)", "GitHub kodu: %s — %s adresini açın (iptal için Esc)"), msg.dc.UserCode, msg.dc.VerificationURI)
		return m, tea.Batch(m.spinner.Tick, m.pollGitHubOAuth(ctx, msg.dc))
	case oauthDoneMsg:
		if m.oauthCancel != nil {
			m.oauthCancel()
			m.oauthCancel = nil
		}
		m.testing = false
		m.testingLabel = ""
		if msg.err != nil {
			m.errMsg = fmt.Sprintf(i18n.T("GitHub login failed: %v", "GitHub girişi başarısız: %v"), msg.err)
			return m, nil
		}
		m.cfg.GitHubToken = msg.token
		m.ghProbeOK = nil
		m.ghProbeSummary = ""
		m.saveNow(i18n.T("GitHub connected via OAuth", "GitHub OAuth ile bağlandı"))
		return m.startContextualProbe(settingsRow{id: "github_token"})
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
			if m.oauthCancel != nil {
				m.oauthCancel()
				m.oauthCancel = nil
			}
			m.Done = true
			if m.embedded {
				return m, nil
			}
			return m, tea.Quit
		case "q", "esc":
			if m.oauthCancel != nil {
				m.oauthCancel()
				m.oauthCancel = nil
				m.testing = false
				m.testingLabel = ""
				m.toast = i18n.T("GitHub login cancelled", "GitHub girişi iptal edildi")
				return m, nil
			}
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
		case "L":
			if strings.EqualFold(m.cfg.Language, "english") {
				m.cfg.Language = "turkish"
			} else {
				m.cfg.Language = "english"
			}
			i18n.SetLanguage(m.cfg.Language)
			m.saveNow(i18n.T("Language: ", "Dil: ") + m.cfg.Language)
			return m, nil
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
