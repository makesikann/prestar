package tui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/github"
)

const (
	settingsTabLLM = iota
	settingsTabKeys
	settingsTabRadars
	settingsTabDefaults
)

var settingsTabTitles = []string{
	"1. LLM & FALLBACK",
	"2. API ANAHTARLARI",
	"3. RADAR PROFİLLERİ",
	"4. FİLTRE & BARAJLAR",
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

// SettingsModel is a full 4-tab Bubble Tea configuration studio for config.toml.
type SettingsModel struct {
	cfg            *config.Config
	configPath     string
	embedded       bool
	Done           bool
	tab            int
	cursor         int
	modelProvIdx   int // which provider's model chain is currently inspected in Tab 0
	editingRadar   string
	radarFieldIdx  int
	promptMode     promptTarget
	promptProvider string
	input          textinput.Model
	width          int
	height         int
	toast          string
	errMsg         string
}

// NewSettingsModel constructs the 4-tab interactive configuration studio.
func NewSettingsModel(configPath string, cfg *config.Config, embedded bool) SettingsModel {
	if cfg == nil {
		cfg = config.DefaultConfig()
	}
	ti := textinput.New()
	ti.CharLimit = 512
	ti.Width = 48

	provIdx := 0
	for i, p := range config.AllProviders() {
		if strings.EqualFold(p, cfg.LLM.Provider) {
			provIdx = i
			break
		}
	}

	return SettingsModel{
		cfg:          cfg,
		configPath:   configPath,
		embedded:     embedded,
		modelProvIdx: provIdx,
		input:        ti,
		width:        120,
		height:       34,
	}
}

// Config returns the live configuration managed by SettingsModel.
func (m SettingsModel) Config() *config.Config {
	return m.cfg
}

func (m SettingsModel) Init() tea.Cmd { return nil }

func (m *SettingsModel) saveNow(note string) {
	m.errMsg = ""
	if m.configPath != "" {
		if err := config.Save(m.configPath, m.cfg); err != nil {
			m.errMsg = fmt.Sprintf("Kaydedilemedi: %v", err)
			return
		}
	}
	if note != "" {
		m.toast = "✓ " + note + " (kaydedildi)"
	} else {
		m.toast = "✓ Kaydedildi"
	}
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
			m.tab = (m.tab + 1) % len(settingsTabTitles)
			m.cursor = 0
			m.clampCursor(m.buildRows())
			return m, nil
		case "shift+tab":
			m.tab = (m.tab - 1 + len(settingsTabTitles)) % len(settingsTabTitles)
			m.cursor = 0
			m.clampCursor(m.buildRows())
			return m, nil
		case "1", "2", "3", "4":
			idx := int(msg.String()[0] - '1')
			m.tab = idx
			m.cursor = 0
			m.clampCursor(m.buildRows())
			return m, nil
		case "up", "k":
			m.moveCursor(rows, -1)
			return m, nil
		case "down", "j":
			m.moveCursor(rows, 1)
			return m, nil
		case "+":
			if m.tab == settingsTabLLM {
				prov := config.AllProviders()[m.modelProvIdx]
				cmd := m.openInput(promptAddCustomModel, prov, prov+" için özel model ID girin...", "", false)
				return m, cmd
			}
		case "n":
			if m.tab == settingsTabRadars {
				cmd := m.openInput(promptNewRadarName, "", "yeni-radar-adi", "", false)
				return m, cmd
			}
		case "P":
			if m.tab == settingsTabRadars {
				added, updated, removed := m.cfg.SyncPresets(true)
				m.saveNow(fmt.Sprintf("6 dengeli preset senkronize edildi (+%d/~%d/-%d)", len(added), len(updated), len(removed)))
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
				m.saveNow(fmt.Sprintf("%s model zincirine eklendi: %s", prov, val))
			}
		case promptSetGitHubToken:
			m.cfg.GitHubToken = val
			m.saveNow("GitHub token güncellendi")
		case promptAddProviderKey:
			if val != "" {
				added, err := m.cfg.AddAPIKey(prov, val)
				if err != nil {
					m.errMsg = err.Error()
				} else if added {
					m.saveNow(fmt.Sprintf("%s anahtar havuzuna yeni key eklendi", prov))
				} else {
					m.toast = "Bu anahtar zaten havuzda kayıtlı"
				}
			}
		case promptSetOpenAIBaseURL:
			if val != "" {
				m.cfg.LLM.OpenAIBaseURL = val
				m.saveNow("OpenAI Base URL güncellendi")
			}
		case promptSetOllamaEndpoint:
			if val != "" {
				m.cfg.LLM.OllamaEndpoint = val
				m.saveNow("Ollama Endpoint güncellendi")
			}
		case promptNewRadarName:
			name := strings.ToLower(strings.ReplaceAll(val, " ", "-"))
			if name != "" {
				if m.cfg.Radars == nil {
					m.cfg.Radars = map[string]config.RadarConfig{}
				}
				if _, exists := m.cfg.Radars[name]; exists {
					m.errMsg = fmt.Sprintf("Radar %q zaten mevcut", name)
				} else {
					m.cfg.Radars[name] = config.RadarConfig{
						Enabled:          true,
						Description:      "Özel radar: " + name,
						Keywords:         []string{"cli"},
						Languages:        []string{"Go", "Rust"},
						Stars:            "10..350",
						PushedWithinDays: 14,
						BatchSize:        20,
						Prompt:           "Özgün ve yüksek mühendislik kalitesine sahip projelere 7+ puan ver.",
					}
					m.saveNow("Yeni radar oluşturuldu: " + name)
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
				m.saveNow(m.editingRadar + " radarı güncellendi")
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
			m.cfg.LLM.Provider = nextP
			if nextP != "none" {
				models := m.cfg.EffectiveModels(nextP)
				if len(models) > 0 {
					m.cfg.LLM.Model = models[0]
				}
				for i, p := range config.AllProviders() {
					if p == nextP {
						m.modelProvIdx = i
						break
					}
				}
			}
			m.saveNow("Birincil sağlayıcı: " + nextP)
		}
	case "language":
		if key == "left" || key == "right" || key == "h" || key == "l" || key == " " || key == "enter" {
			if strings.EqualFold(m.cfg.Language, "english") {
				m.cfg.Language = "turkish"
			} else {
				m.cfg.Language = "english"
			}
			m.saveNow("Özet dili: " + m.cfg.Language)
		}
	case "batch_size":
		if key == "left" || key == "h" {
			if m.cfg.LLM.BatchSize > 1 {
				m.cfg.LLM.BatchSize--
				m.saveNow(fmt.Sprintf("Batch boyutu: %d", m.cfg.LLM.BatchSize))
			}
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			if m.cfg.LLM.BatchSize < 15 {
				m.cfg.LLM.BatchSize++
				m.saveNow(fmt.Sprintf("Batch boyutu: %d", m.cfg.LLM.BatchSize))
			}
		}
	case "max_repos":
		if key == "left" || key == "h" {
			m.cfg.LLM.MaxReposPerScan = maxInt(0, m.cfg.LLM.MaxReposPerScan-8)
			m.saveNow(fmt.Sprintf("Max repo/scan: %d", m.cfg.LLM.MaxReposPerScan))
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			m.cfg.LLM.MaxReposPerScan = minInt(320, m.cfg.LLM.MaxReposPerScan+8)
			m.saveNow(fmt.Sprintf("Max repo/scan: %d", m.cfg.LLM.MaxReposPerScan))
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
			m.saveNow(fmt.Sprintf("İstek gecikmesi: %dms", m.cfg.LLM.RequestDelayMs))
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			m.cfg.LLM.RequestDelayMs = minInt(10000, m.cfg.LLM.RequestDelayMs+200)
			m.saveNow(fmt.Sprintf("İstek gecikmesi: %dms", m.cfg.LLM.RequestDelayMs))
		}
	case "save_unscored":
		if key == " " || key == "enter" || key == "left" || key == "right" {
			m.cfg.LLM.SaveUnscoredOnFailure = !m.cfg.LLM.SaveUnscoredOnFailure
			m.saveNow(fmt.Sprintf("Sıfır kayıp puansız kayıt: %v", m.cfg.LLM.SaveUnscoredOnFailure))
		}
	case "fb_provider":
		fb := m.currentFallbackSlice()
		idx := indexOfStr(fb, row.provider)
		switch key {
		case " ", "enter":
			if idx >= 0 {
				fb = append(fb[:idx], fb[idx+1:]...)
			} else {
				fb = append(fb, row.provider)
			}
			m.cfg.LLM.FallbackProviders = fb
			m.saveNow("Yedek sağlayıcı listesi güncellendi")
		case "K", "shift+up":
			if idx > 0 {
				fb[idx], fb[idx-1] = fb[idx-1], fb[idx]
				m.cfg.LLM.FallbackProviders = fb
				m.cursor--
				m.saveNow(row.provider + " yukarı taşındı")
			}
		case "J", "shift+down":
			if idx >= 0 && idx < len(fb)-1 {
				fb[idx], fb[idx+1] = fb[idx+1], fb[idx]
				m.cfg.LLM.FallbackProviders = fb
				m.cursor++
				m.saveNow(row.provider + " aşağı taşındı")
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
		switch key {
		case " ", "enter":
			if idx >= 0 {
				if len(active) <= 1 {
					m.errMsg = "En az 1 aktif model kalmalıdır"
					return m, nil
				}
				active = append(active[:idx], active[idx+1:]...)
			} else {
				active = append(active, row.model)
			}
			_ = m.cfg.SetProviderModels(prov, active)
			m.saveNow(fmt.Sprintf("%s model zinciri güncellendi", prov))
		case "K", "shift+up":
			if idx > 0 {
				active[idx], active[idx-1] = active[idx-1], active[idx]
				_ = m.cfg.SetProviderModels(prov, active)
				m.cursor--
				m.saveNow(row.model + " önceliği yükseltildi")
			}
		case "J", "shift+down":
			if idx >= 0 && idx < len(active)-1 {
				active[idx], active[idx+1] = active[idx+1], active[idx]
				_ = m.cfg.SetProviderModels(prov, active)
				m.cursor++
				m.saveNow(row.model + " önceliği düşürüldü")
			}
		}
	case "add_custom_model":
		if key == "enter" || key == " " || key == "a" {
			prov := config.AllProviders()[m.modelProvIdx]
			cmd := m.openInput(promptAddCustomModel, prov, prov+" için özel model ID girin...", "", false)
			return m, cmd
		}
	}
	return m, nil
}

func (m SettingsModel) handleKeysTabRow(row settingsRow, key string) (tea.Model, tea.Cmd) {
	switch row.id {
	case "github_token":
		if key == "enter" || key == "a" || key == " " {
			cmd := m.openInput(promptSetGitHubToken, "", "ghp_... veya github_pat_...", "", true)
			return m, cmd
		} else if key == "x" || key == "d" || key == "delete" {
			m.cfg.GitHubToken = ""
			m.saveNow("Config'deki GitHub token temizlendi")
		}
	case "add_key":
		if key == "enter" || key == "a" || key == " " {
			cmd := m.openInput(promptAddProviderKey, row.provider, row.provider+" API anahtarını yapıştırın...", "", true)
			return m, cmd
		}
	case "stored_key":
		switch key {
		case "x", "d", "delete":
			if err := m.cfg.RemoveAPIKeyAt(row.provider, row.keyIdx); err != nil {
				m.errMsg = err.Error()
			} else {
				m.saveNow(fmt.Sprintf("%s Key #%d silindi", row.provider, row.keyIdx+1))
			}
		case "K", "shift+up":
			if m.cfg.MoveAPIKey(row.provider, row.keyIdx, -1) {
				m.cursor--
				m.saveNow("Anahtar rotasyon sırası güncellendi")
			}
		case "J", "shift+down":
			if m.cfg.MoveAPIKey(row.provider, row.keyIdx, 1) {
				m.cursor++
				m.saveNow("Anahtar rotasyon sırası güncellendi")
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
			cmd := m.openInput(promptNewRadarName, "", "yeni-radar-adi", "", false)
			return m, cmd
		}
	case "sync_presets":
		if key == "enter" || key == " " {
			added, updated, removed := m.cfg.SyncPresets(true)
			m.saveNow(fmt.Sprintf("6 dengeli preset senkronize edildi (+%d/~%d/-%d)", len(added), len(updated), len(removed)))
		}
	case "radar_row":
		r, ok := m.cfg.Radars[row.radar]
		if !ok {
			return m, nil
		}
		switch key {
		case " ":
			r.Enabled = !r.Enabled
			m.cfg.Radars[row.radar] = r
			m.saveNow(fmt.Sprintf("Radar %s -> aktif=%v", row.radar, r.Enabled))
		case "enter", "e":
			m.editingRadar = row.radar
			m.radarFieldIdx = 0
		case "x", "d", "delete":
			if len(m.cfg.Radars) <= 1 {
				m.errMsg = "En az 1 radar profili kalmalıdır"
				return m, nil
			}
			delete(m.cfg.Radars, row.radar)
			m.saveNow("Radar silindi: " + row.radar)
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
	case 0: // Enabled
		if key == " " || key == "enter" || key == "left" || key == "right" {
			r.Enabled = !r.Enabled
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(m.editingRadar + " durumu güncellendi")
		}
	case 1: // Description
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarDesc, "", "Radar açıklaması...", r.Description, false)
		}
	case 2: // Stars
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarStars, "", "15..450", r.Stars, false)
		}
	case 3: // Languages
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarLangs, "", "Go, Rust, TypeScript", strings.Join(r.Languages, ", "), false)
		}
	case 4: // Keywords
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarKeywords, "", "database, proxy, compiler", strings.Join(r.Keywords, ", "), false)
		}
	case 5: // ExcludeKeywords
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarExcludes, "", "mcp, agent, claude", strings.Join(r.ExcludeKeywords, ", "), false)
		}
	case 6: // Topics
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarTopics, "", "ebpf, wasm", strings.Join(r.Topics, ", "), false)
		}
	case 7: // PushedWithinDays
		if key == "left" || key == "h" {
			r.PushedWithinDays = maxInt(0, r.PushedWithinDays-2)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow("pushed_within_days güncellendi")
		} else if key == "right" || key == "l" {
			r.PushedWithinDays = minInt(365, r.PushedWithinDays+2)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow("pushed_within_days güncellendi")
		}
	case 8: // CreatedWithinDays
		if key == "left" || key == "h" {
			r.CreatedWithinDays = maxInt(0, r.CreatedWithinDays-15)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow("created_within_days güncellendi")
		} else if key == "right" || key == "l" {
			r.CreatedWithinDays = minInt(730, r.CreatedWithinDays+15)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow("created_within_days güncellendi")
		}
	case 9: // BatchSize
		if key == "left" || key == "h" {
			r.BatchSize = maxInt(5, r.EffectiveBatchSize()-5)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow("batch_size güncellendi")
		} else if key == "right" || key == "l" {
			r.BatchSize = minInt(100, r.EffectiveBatchSize()+5)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow("batch_size güncellendi")
		}
	case 10: // GoodFirstIssues
		if key == " " || key == "enter" || key == "left" || key == "right" {
			r.GoodFirstIssues = !r.GoodFirstIssues
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow("good_first_issues güncellendi")
		}
	case 11: // SearchSort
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
			m.saveNow("search_sort güncellendi")
		}
	case 12: // Prompt
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarPrompt, "", "Bu radara özel LLM puanlama kriteri...", r.Prompt, false)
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
				m.saveNow(fmt.Sprintf("Min puan: %d", m.cfg.Defaults.MinScore))
			}
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			if m.cfg.Defaults.MinScore < 10 {
				m.cfg.Defaults.MinScore++
				m.saveNow(fmt.Sprintf("Min puan: %d", m.cfg.Defaults.MinScore))
			}
		}
	case "min_readme":
		if key == "left" || key == "h" {
			m.cfg.Defaults.MinReadmeChars = maxInt(0, m.cfg.Defaults.MinReadmeChars-50)
			m.saveNow(fmt.Sprintf("Min README: %d kr", m.cfg.Defaults.MinReadmeChars))
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			m.cfg.Defaults.MinReadmeChars = minInt(2000, m.cfg.Defaults.MinReadmeChars+50)
			m.saveNow(fmt.Sprintf("Min README: %d kr", m.cfg.Defaults.MinReadmeChars))
		}
	case "max_readme":
		if key == "left" || key == "h" {
			m.cfg.Defaults.ReadmeMaxChars = maxInt(400, m.cfg.Defaults.ReadmeMaxChars-200)
			m.saveNow(fmt.Sprintf("Max README kırpma: %d kr", m.cfg.Defaults.ReadmeMaxChars))
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			m.cfg.Defaults.ReadmeMaxChars = minInt(12000, m.cfg.Defaults.ReadmeMaxChars+200)
			m.saveNow(fmt.Sprintf("Max README kırpma: %d kr", m.cfg.Defaults.ReadmeMaxChars))
		}
	case "req_license":
		if key == " " || key == "enter" || key == "left" || key == "right" {
			m.cfg.Defaults.RequireLicense = !m.cfg.Defaults.RequireLicense
			m.saveNow(fmt.Sprintf("Katı lisans şartı: %v", m.cfg.Defaults.RequireLicense))
		}
	case "req_ci":
		if key == " " || key == "enter" || key == "left" || key == "right" {
			m.cfg.Defaults.RequireCIOrRelease = !m.cfg.Defaults.RequireCIOrRelease
			m.saveNow(fmt.Sprintf("Katı CI/Release şartı: %v", m.cfg.Defaults.RequireCIOrRelease))
		}
	}
	return m, nil
}

func (m SettingsModel) currentFallbackSlice() []string {
	if m.cfg.LLM.FallbackProviders != nil {
		return append([]string{}, m.cfg.LLM.FallbackProviders...)
	}
	return config.DefaultFallbackProviders()
}

func (m SettingsModel) buildRows() []settingsRow {
	var rows []settingsRow

	switch m.tab {
	case settingsTabLLM:
		rows = append(rows,
			settingsRow{kind: itemAction, id: "primary_provider", label: "Birincil Sağlayıcı", value: "< " + m.cfg.LLM.Provider + " >"},
			settingsRow{kind: itemAction, id: "language", label: "LLM Özet Dili", value: "< " + m.cfg.Language + " >"},
			settingsRow{kind: itemAction, id: "batch_size", label: "RPD Paket Boyutu (batch_size)", value: fmt.Sprintf("< %d repo / tek HTTP isteği >", m.cfg.LLM.BatchSize)},
			settingsRow{kind: itemAction, id: "max_repos", label: "Tarama Başına Tavan (max_repos)", value: fmt.Sprintf("< %d repo >", m.cfg.LLM.MaxReposPerScan)},
			settingsRow{kind: itemAction, id: "concurrency", label: "Eşzamanlı Worker (concurrency)", value: fmt.Sprintf("< %d >", m.cfg.LLM.Concurrency)},
			settingsRow{kind: itemAction, id: "delay_ms", label: "İstek Arası Bekleme (RPM koruma)", value: fmt.Sprintf("< %d ms >", m.cfg.LLM.RequestDelayMs)},
			settingsRow{kind: itemAction, id: "save_unscored", label: "Sıfır Veri Kaybı ([--] Son Halka)", value: boolCheck(m.cfg.LLM.SaveUnscoredOnFailure)},
			settingsRow{kind: itemHeader, label: "── Yedek Sağlayıcı Sırası (Space: aç/kapa · K/J: sırala) ──"},
		)
		fb := m.currentFallbackSlice()
		// Enabled fallback providers first in their exact priority order
		for rankIdx, p := range fb {
			if p == m.cfg.LLM.Provider {
				continue
			}
			keyInfo := m.providerKeySummary(p)
			rows = append(rows, settingsRow{
				kind:     itemAction,
				id:       "fb_provider",
				provider: p,
				label:    fmt.Sprintf("[x] %d. %-10s", rankIdx+1, p),
				value:    keyInfo,
			})
		}
		// Disabled secondary providers
		for _, p := range config.AllProviders() {
			if p == m.cfg.LLM.Provider || indexOfStr(fb, p) >= 0 {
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
			settingsRow{kind: itemHeader, label: "── Sağlayıcı Model Zinciri (Space: aç/kapa · K/J: sırala · +: ekle) ──"},
			settingsRow{kind: itemAction, id: "model_provider_picker", label: "Düzenlenen Model Listesi", value: "< " + inspectedProv + " >"},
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
		for _, mdl := range config.KnownModelCatalog(inspectedProv) {
			if indexOfStr(activeModels, mdl) >= 0 {
				continue
			}
			rows = append(rows, settingsRow{
				kind:     itemAction,
				id:       "model_item",
				provider: inspectedProv,
				model:    mdl,
				label:    fmt.Sprintf("[ ] ·  %s", mdl),
				value:    config.ModelQuotaHint(inspectedProv, mdl),
			})
		}
		rows = append(rows, settingsRow{
			kind:  itemAction,
			id:    "add_custom_model",
			label: "[+ Özel Model Adı Yazarak Ekle]",
			value: inspectedProv,
		})

	case settingsTabKeys:
		ghVal := config.MaskSecret(m.cfg.EffectiveGitHubToken())
		if m.cfg.GitHubToken == "" && m.cfg.EffectiveGitHubToken() != "" {
			ghVal += " [ENV]"
		}
		rows = append(rows,
			settingsRow{kind: itemHeader, label: "── GitHub GraphQL Erişimi (Enter: düzenle · x: temizle) ──"},
			settingsRow{kind: itemAction, id: "github_token", label: "GitHub Token", value: ghVal},
			settingsRow{kind: itemHeader, label: "── Çoklu LLM API Anahtar Havuzları (Enter: ekle · K/J: sırala · x: sil) ──"},
		)
		for _, p := range []string{"gemini", "groq", "openai", "anthropic"} {
			allKeys := m.cfg.EffectiveAPIKeys(p)
			stored := m.cfg.ConfigStoredKeys(p)
			rows = append(rows, settingsRow{
				kind:     itemAction,
				id:       "add_key",
				provider: p,
				label:    fmt.Sprintf("[+ %s Yeni API Anahtarı Ekle]", strings.ToUpper(p)),
				value:    fmt.Sprintf("Aktif havuz: %d anahtar", len(allKeys)),
			})
			for _, ke := range allKeys {
				if ke.Source == "env" {
					rows = append(rows, settingsRow{
						kind:  itemHeader,
						label: fmt.Sprintf("    • %s  [ENV - salt okunur]", config.MaskSecret(ke.Key)),
					})
				}
			}
			for i, sk := range stored {
				rows = append(rows, settingsRow{
					kind:     itemAction,
					id:       "stored_key",
					provider: p,
					keyIdx:   i,
					label:    fmt.Sprintf("    Key #%d: %s", i+1, config.MaskSecret(sk)),
					value:    "[config.toml]",
				})
			}
		}
		rows = append(rows,
			settingsRow{kind: itemHeader, label: "── Özel API Uç Noktaları ──"},
			settingsRow{kind: itemAction, id: "openai_base_url", label: "OpenAI / OpenRouter Base URL", value: m.cfg.LLM.OpenAIBaseURL},
			settingsRow{kind: itemAction, id: "ollama_endpoint", label: "Lokal Ollama Endpoint", value: m.cfg.EffectiveOllamaEndpoint()},
		)

	case settingsTabRadars:
		rows = append(rows,
			settingsRow{kind: itemAction, id: "new_radar", label: "[+ Yeni Özel Radar Profili Oluştur]", value: "n"},
			settingsRow{kind: itemAction, id: "sync_presets", label: "[↻ 6 Dengeli Varsayılan Şablonu Senkronize Et]", value: "P"},
			settingsRow{kind: itemHeader, label: "── Kayıtlı Radarlar (Space: aç/kapa · Enter: düzenle · x: sil) ──"},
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
			settingsRow{kind: itemHeader, label: "── Global Kalite Barajları ve 0-Token Go Filtresi ──"},
			settingsRow{kind: itemAction, id: "min_score", label: "Minimum LLM Puan Barajı (min_score)", value: fmt.Sprintf("< %d / 10 >", m.cfg.Defaults.MinScore)},
			settingsRow{kind: itemAction, id: "min_readme", label: "Minimum README Uzunluğu", value: fmt.Sprintf("< %d karakter >", m.cfg.Defaults.MinReadmeChars)},
			settingsRow{kind: itemAction, id: "max_readme", label: "LLM Maksimum README Kırpma", value: fmt.Sprintf("< %d karakter >", m.cfg.Defaults.ReadmeMaxChars)},
			settingsRow{kind: itemAction, id: "req_license", label: "Gerçek Lisans Zorunluluğu (NOASSERTION hariç)", value: boolCheck(m.cfg.Defaults.RequireLicense)},
			settingsRow{kind: itemAction, id: "req_ci", label: "En Az 1 CI Workflow veya Release/Tag Şartı", value: boolCheck(m.cfg.Defaults.RequireCIOrRelease)},
		)
	}
	return rows
}

func (m SettingsModel) providerKeySummary(provider string) string {
	if provider == "ollama" {
		return "lokal uç nokta"
	}
	n := len(m.cfg.EffectiveAPIKeys(provider))
	if n == 0 {
		return "(anahtar yok — atlanır)"
	}
	return fmt.Sprintf("%d anahtar hazır", n)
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
	for i, title := range settingsTabTitles {
		if i == m.tab {
			tabs = append(tabs, tuiTabActive.Render(title))
		} else {
			tabs = append(tabs, tuiTabInactive.Render(title))
		}
	}
	b.WriteString(fmt.Sprintf("%s  %s\n", tuiHeaderStyle.Render("prestar ayarlar"), strings.Join(tabs, " ")))

	totalW := maxInt(74, m.width)
	leftW := totalW * 54 / 100
	rightW := totalW - leftW - 6
	paneH := maxInt(14, m.height-6)

	var leftContent string
	if m.tab == settingsTabRadars && m.editingRadar != "" {
		leftContent = m.renderRadarSubEditor(leftW-4, paneH)
	} else {
		leftContent = m.renderRowsPane(leftW-4, paneH)
	}
	rightContent := m.renderPreviewPane(rightW-4, paneH)

	leftPane := tuiPaneBorder.Width(leftW).Height(paneH).Render(leftContent)
	rightPane := tuiPaneBorder.Width(rightW).Height(paneH).Render(rightContent)
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane) + "\n")

	if m.promptMode != promptNone {
		b.WriteString("Değer girin: " + m.input.View() + "  " + tuiDim.Render("(Enter: kaydet · Esc: iptal)") + "\n")
	} else if m.errMsg != "" {
		b.WriteString(tuiErrStyle.Render("Hata: "+m.errMsg) + "\n")
	} else if m.toast != "" {
		b.WriteString(tuiToastStyle.Render(m.toast) + "\n")
	}

	backHint := "q/Esc: çık"
	if m.embedded {
		backHint = "q/Esc: repolara dön"
	}
	if m.tab == settingsTabRadars && m.editingRadar != "" {
		backHint = "Esc: radar listesine dön"
	}
	b.WriteString(tuiDim.Render("Tab/1-4: sekme · ↑/↓: gezin · Space/Enter/←/→: değiştir · K/J: öncelik taşı · " + backHint))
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
		text := row.label
		if row.value != "" {
			text = fmt.Sprintf("%-34s %s", row.label, tuiDim.Render(row.value))
		}
		if i == m.cursor {
			rawActive := row.label
			if row.value != "" {
				rawActive = fmt.Sprintf("%-34s %s", row.label, row.value)
			}
			lines = append(lines, tuiCursorArrow.Render("> ")+tuiActiveItem.Render(truncateRunes(rawActive, maxInt(12, maxW-2))))
		} else {
			lines = append(lines, "  "+text)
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
		{"Durum (Space)", boolCheck(r.Enabled)},
		{"Açıklama (Enter)", r.Description},
		{"Yıldız Aralığı (Enter)", r.Stars},
		{"Diller (Enter)", strings.Join(r.Languages, ", ")},
		{"Anahtar Kelimeler (Enter)", strings.Join(r.Keywords, ", ")},
		{"Negatif Filtre / Exclude (Enter)", strings.Join(r.ExcludeKeywords, ", ")},
		{"Topics (Enter)", strings.Join(r.Topics, ", ")},
		{"Son Commit Günü (←/→)", strconv.Itoa(r.PushedWithinDays) + " gün"},
		{"Maks. Repo Yaşı (←/→)", strconv.Itoa(r.CreatedWithinDays) + " gün (0=sınırsız)"},
		{"Batch Boyutu (←/→)", strconv.Itoa(r.EffectiveBatchSize()) + " repo"},
		{"Good First Issue (Space)", boolCheck(r.GoodFirstIssues)},
		{"Arama Sıralaması (Space)", "< " + sortLabel + " >"},
		{"LLM Özel Prompt (Enter)", truncateRunes(r.Prompt, 40)},
	}

	var lines []string
	lines = append(lines, tuiSectionHead.Render("Radar Düzenleyici: "+m.editingRadar+" (Esc: geri)"))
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
				b.WriteString(tuiSectionHead.Render("Canlı Radar & GraphQL Sorgu Önizlemesi") + "\n\n")
				b.WriteString(tuiActiveItem.Render(targetRadar) + "\n")
				b.WriteString(wrap.Render(r.Description) + "\n\n")
				queries := github.BuildSearchQueries(r, time.Now().UTC())
				b.WriteString(tuiScore8.Render(fmt.Sprintf("Üretilen GitHub Sorguları (%d parça):", len(queries))) + "\n")
				for idx, q := range queries {
					b.WriteString(wrap.Render(fmt.Sprintf("%d) %s", idx+1, q)) + "\n\n")
				}
				if len(r.ExcludeKeywords) > 0 {
					b.WriteString(tuiBadgeOK.Render("0-Token Go Negatif Filtre:") + "\n")
					b.WriteString(wrap.Render(strings.Join(r.ExcludeKeywords, ", ")) + "\n")
				}
				return b.String()
			}
		}
	}

	// Default right-pane view: Live 3D Quality-First Fallback Matrix!
	b.WriteString(tuiSectionHead.Render("Canlı 3D Fallback Matrisi (Kalite Öncelikli)") + "\n")
	if m.configPath != "" {
		b.WriteString(tuiDim.Render(truncateRunes(m.configPath, maxW)) + "\n")
	}
	b.WriteString("\n")

	if strings.EqualFold(m.cfg.LLM.Provider, "none") {
		b.WriteString(tuiScore9.Render("LLM devre dışı (none) — Sadece 0-RPD katı Go filtresi çalışır.") + "\n")
		return b.String()
	}

	chain := m.cfg.BuildFallbackChain()
	if len(chain) == 0 {
		b.WriteString(tuiErrStyle.Render("Aktif LLM hedefi yok! '2. API ANAHTARLARI' sekmesinden en az bir anahtar ekleyin.") + "\n")
		return b.String()
	}

	maxVisible := maxInt(6, maxH-8)
	for i, t := range chain {
		if i >= maxVisible {
			b.WriteString(tuiDim.Render(fmt.Sprintf("  ... +%d ek fallback adımı daha\n", len(chain)-maxVisible)))
			break
		}
		hint := config.ModelQuotaHint(t.Provider, t.Model)
		step := fmt.Sprintf("%2d. %s/%s [%s]", i+1, t.Provider, t.Model, t.MaskedKey())
		b.WriteString(truncateRunes(step, maxW) + "\n")
		b.WriteString("    " + tuiDim.Render(truncateRunes(hint+" · kaynak:"+t.KeySource, maxW-4)) + "\n")
	}

	b.WriteString("\n")
	if m.cfg.LLM.SaveUnscoredOnFailure {
		b.WriteString(tuiBadgeOK.Render("✓ Son Halka: Sıfır Veri Kaybı ([--] SQLite kaydı aktif)"))
	} else {
		b.WriteString(tuiDim.Render("· Son Halka: Puansız kayıt kapalı"))
	}
	return b.String()
}

func boolCheck(b bool) string {
	if b {
		return "[x] Aktif"
	}
	return "[ ] Kapalı"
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

// RunSettings launches the standalone 4-tab TUI Settings Studio.
func RunSettings(configPath string, cfg *config.Config) error {
	p := tea.NewProgram(NewSettingsModel(configPath, cfg, false), tea.WithAltScreen())
	_, err := p.Run()
	return err
}
