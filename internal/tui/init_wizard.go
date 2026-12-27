package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/i18n"
	"github.com/makesikann/prestar/internal/llm"
)

var (
	wizTitle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205"))
	wizSubtitle = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	wizSelected = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("86"))
	wizBadge    = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	wizDim      = lipgloss.NewStyle().Foreground(lipgloss.Color("242"))
)

type initStep int

const (
	stepLanguage initStep = iota
	stepProvider
	stepRadars
)

// InitWizardModel is the 3-step Bubble Tea setup wizard for `prestar init`.
type InitWizardModel struct {
	step      initStep
	cursor    int
	languages []string
	providers []string
	radars    []string
	selected  map[string]bool
	cfg       *config.Config
	Saved     bool
	Cancelled bool
}

// NewInitWizardModel creates the setup wizard with default preset profiles.
func NewInitWizardModel(baseCfg *config.Config) InitWizardModel {
	if baseCfg == nil {
		baseCfg = config.DefaultConfig()
	}
	sel := make(map[string]bool)
	for _, name := range config.PresetOrder() {
		if r, ok := baseCfg.Radars[name]; ok && r.Enabled {
			sel[name] = true
		}
	}
	return InitWizardModel{
		step:      stepLanguage,
		languages: []string{"english", "turkish"},
		providers: []string{"gemini", "openai", "groq", "ollama", "anthropic", "none"},
		radars:    config.PresetOrder(),
		selected:  sel,
		cfg:       baseCfg,
	}
}

func (m InitWizardModel) Init() tea.Cmd { return nil }

func (m InitWizardModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q", "esc":
			m.Cancelled = true
			return m, tea.Quit
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			max := m.stepLen() - 1
			if m.cursor < max {
				m.cursor++
			}
		case " ":
			if m.step == stepRadars {
				name := m.radars[m.cursor]
				m.selected[name] = !m.selected[name]
			}
		case "enter":
			switch m.step {
			case stepLanguage:
				m.cfg.Language = m.languages[m.cursor]
				i18n.SetLanguage(m.cfg.Language)
				m.step = stepProvider
				m.cursor = m.defaultProviderCursor()
			case stepProvider:
				p := m.providers[m.cursor]
				m.cfg.SetPrimaryProvider(p)
				if p != "none" {
					m.cfg.LLM.Model = llm.ResolveModel(p, m.cfg.LLM.Model)
				}
				m.step = stepRadars
				m.cursor = 0
			case stepRadars:
				presets := config.Presets()
				for _, name := range m.radars {
					r := presets[name]
					r.Enabled = m.selected[name]
					m.cfg.Radars[name] = r
				}
				m.Saved = true
				return m, tea.Quit
			}
		}
	}
	return m, nil
}

func (m InitWizardModel) stepLen() int {
	switch m.step {
	case stepLanguage:
		return len(m.languages)
	case stepProvider:
		return len(m.providers)
	default:
		return len(m.radars)
	}
}

func (m InitWizardModel) View() string {
	var b strings.Builder
	b.WriteString(wizTitle.Render(i18n.T("prestar — First-Time Setup Wizard", "prestar — İlk Kurulum Sihirbazı")) + "\n")

	switch m.cfg.GitHubTokenSource() {
	case "gh-cli":
		b.WriteString(wizBadge.Render(i18n.T("[✓ GitHub CLI (gh auth token) detected]", "[✓ GitHub CLI (gh auth token) algılandı]")) + "\n\n")
	case "env", "config":
		b.WriteString(wizBadge.Render(i18n.T("[✓ GITHUB_TOKEN detected]", "[✓ GITHUB_TOKEN algılandı]")) + "\n\n")
	default:
		b.WriteString(wizDim.Render(i18n.T("[!] GITHUB_TOKEN env var not found (can be configured later)", "[!] GITHUB_TOKEN ortam değişkeni bulunamadı (sonra ayarlanabilir)")) + "\n\n")
	}

	switch m.step {
	case stepLanguage:
		b.WriteString(wizSubtitle.Render(i18n.T("1/3 · Select UI & LLM summary language:", "1/3 · Arayüz ve LLM özet dilini seçin:")) + "\n\n")
		for i, l := range m.languages {
			prefix := "  "
			line := l
			if i == m.cursor {
				prefix = "> "
				line = wizSelected.Render(l)
			}
			b.WriteString(prefix + line + "\n")
		}
	case stepProvider:
		b.WriteString(wizSubtitle.Render(i18n.T("2/3 · Select LLM provider:", "2/3 · LLM sağlayıcısını seçin:")) + "\n\n")
		for i, p := range m.providers {
			prefix := "  "
			badge := ""
			if p != "ollama" && p != "none" && m.cfg.EffectiveAPIKey(p) != "" {
				badge = " " + wizBadge.Render(i18n.T("[✓ ENV VAR DETECTED]", "[✓ ORTAM DEĞİŞKENİ ALGILANDI]"))
			}
			line := providerWizardLabel(p)
			if i == m.cursor {
				prefix = "> "
				line = wizSelected.Render(line)
			}
			b.WriteString(prefix + line + badge + "\n")
		}
	case stepRadars:
		b.WriteString(wizSubtitle.Render(i18n.T("3/3 · Select starter radar profiles (Space: toggle, Enter: save):", "3/3 · Başlangıç radar profillerini seçin (Space: aç/kapa, Enter: kaydet):")) + "\n\n")
		presets := config.Presets()
		for i, name := range m.radars {
			check := "[ ]"
			if m.selected[name] {
				check = "[x]"
			}
			prefix := "  "
			label := fmt.Sprintf("%s %s — %s", check, name, presets[name].Description)
			if i == m.cursor {
				prefix = "> "
				label = wizSelected.Render(label)
			}
			b.WriteString(prefix + label + "\n")
		}
	}

	b.WriteString("\n" + wizDim.Render(i18n.T("↑/↓: move · Enter: continue · q/Esc: cancel", "↑/↓: gezin · Enter: devam · q/Esc: iptal")) + "\n")
	return b.String()
}

// Config returns the resulting configuration from the wizard.
func (m InitWizardModel) Config() *config.Config {
	return m.cfg
}

func (m InitWizardModel) defaultProviderCursor() int {
	for i, p := range m.providers {
		if p != "ollama" && p != "none" && m.cfg.EffectiveAPIKey(p) != "" {
			return i
		}
	}
	for i, p := range m.providers {
		if p == "none" {
			return i
		}
	}
	return 0
}

func providerWizardLabel(p string) string {
	switch p {
	case "none":
		return i18n.T(
			"signals — Deterministic filters & star velocity (no API key needed)",
			"signals — Deterministik filtreler ve yıldız ivmesi (API anahtarı gerekmez)",
		)
	case "gemini":
		return i18n.T(
			"gemini — Google AI Studio (500 RPD free quota, recommended)",
			"gemini — Google AI Studio (500 RPD ücretsiz kota, önerilen)",
		)
	case "groq":
		return i18n.T(
			"groq — Fast Llama 3.3",
			"groq — Hızlı Llama 3.3",
		)
	case "openai":
		return i18n.T(
			"openai — OpenAI / Custom Proxy Base URL",
			"openai — OpenAI / Özel Proxy Base URL",
		)
	case "anthropic":
		return "anthropic — Claude Haiku"
	case "ollama":
		return i18n.T(
			"ollama — Local model (no quota)",
			"ollama — Lokal model (kota yok)",
		)
	default:
		return p
	}
}

// RunInitWizard launches the interactive setup wizard and saves the result to configPath.
func RunInitWizard(configPath string, baseCfg *config.Config) (bool, error) {
	p := tea.NewProgram(NewInitWizardModel(baseCfg))
	finalModel, err := p.Run()
	if err != nil {
		return false, err
	}
	wm, ok := finalModel.(InitWizardModel)
	if !ok || !wm.Saved || wm.Cancelled {
		return false, nil
	}
	if err := config.Save(configPath, wm.Config()); err != nil {
		return false, err
	}
	return true, nil
}
