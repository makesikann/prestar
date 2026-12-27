package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/makesikann/prestar/internal/config"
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

// InitWizardModel `prestar init` için 3 adımlı Bubble Tea kurulum sihirbazıdır.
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

// NewInitWizardModel kurulum sihirbazını başlangıç profilleriyle oluşturur.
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
		languages: []string{"turkish", "english"},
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
				m.step = stepProvider
				m.cursor = m.defaultProviderCursor()
			case stepProvider:
				p := m.providers[m.cursor]
				m.cfg.LLM.Provider = p
				m.cfg.LLM.Model = llm.ResolveModel(p, "")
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
	b.WriteString(wizTitle.Render("prestar — İlk Kurulum Sihirbazı") + "\n")

	switch m.cfg.GitHubTokenSource() {
	case "gh-cli":
		b.WriteString(wizBadge.Render("[✓ GitHub CLI (gh auth token) algılandı]") + "\n\n")
	case "env", "config":
		b.WriteString(wizBadge.Render("[✓ GITHUB_TOKEN algılandı]") + "\n\n")
	default:
		b.WriteString(wizDim.Render("[!] GITHUB_TOKEN ortam değişkeni bulunamadı (sonra ayarlanabilir)") + "\n\n")
	}

	switch m.step {
	case stepLanguage:
		b.WriteString(wizSubtitle.Render("1/3 · LLM özet dilini seçin:") + "\n\n")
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
		b.WriteString(wizSubtitle.Render("2/3 · LLM sağlayıcısını seçin:") + "\n\n")
		for i, p := range m.providers {
			prefix := "  "
			badge := ""
			if p != "ollama" && p != "none" && m.cfg.EffectiveAPIKey(p) != "" {
				badge = " " + wizBadge.Render("[✓ ORTAM DEĞİŞKENİ ALGILANDI]")
			}
			line := providerWizardLabel(p)
			if i == m.cursor {
				prefix = "> "
				line = wizSelected.Render(line)
			}
			b.WriteString(prefix + line + badge + "\n")
		}
	case stepRadars:
		b.WriteString(wizSubtitle.Render("3/3 · Başlangıç radar profillerini seçin (Space: aç/kapa, Enter: kaydet):") + "\n\n")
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

	b.WriteString("\n" + wizDim.Render("↑/↓: gezin · Enter: devam · q/Esc: iptal") + "\n")
	return b.String()
}

// Config sihirbaz sonucunda oluşan yapılandırmayı döndürür.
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
		return "sinyal — Deterministik filtreler ve yıldız ivmesi (API anahtarı gerekmez)"
	case "gemini":
		return "gemini — Google AI Studio (500 RPD ücretsiz kota, önerilen)"
	case "groq":
		return "groq — Hızlı Llama 3.3"
	case "openai":
		return "openai — OpenAI / Özel Proxy Base URL"
	case "anthropic":
		return "anthropic — Claude Haiku"
	case "ollama":
		return "ollama — Lokal model (kota yok)"
	default:
		return p
	}
}

// RunInitWizard etkileşimli kurulum sihirbazını başlatır ve tamamlandığında configPath dosyasına kaydeder.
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
