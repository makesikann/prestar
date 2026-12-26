package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/llm"
	"github.com/makesikann/prestar/internal/scanner"
	"github.com/makesikann/prestar/internal/store"
)

var (
	tuiHeaderStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205"))
	tuiTabActive   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("86")).Padding(0, 1)
	tuiTabInactive = lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Padding(0, 1)
	tuiPaneBorder  = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("238")).Padding(0, 1)
	tuiActiveItem  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("86"))
	tuiScoreBadge  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220"))
	tuiDim         = lipgloss.NewStyle().Foreground(lipgloss.Color("243"))
	tuiToastStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	tuiErrStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
)

var (
	statusTabs = []string{store.StatusNew, store.StatusBookmarked, "all"}
	sortModes  = []string{store.SortByRank, store.SortByVelocity, store.SortByScore, store.SortByStars, store.SortByRecent}
)

type reposLoadedMsg struct {
	repos []store.Repo
	err   error
}

type scanFinishedMsg struct {
	report *scanner.ScanReport
	err    error
}

// ExploreModel is the split-pane Bubble Tea TUI for reviewing and triaging repos.
type ExploreModel struct {
	cfg        *config.Config
	store      *store.Store
	repos      []store.Repo
	cursor     int
	tabIdx     int
	sortIdx    int
	radarIdx   int
	radarNames []string
	width      int
	height     int
	scanning   bool
	spinner    spinner.Model
	toast      string
	errMsg     string
}

// NewExploreModel creates a new split-pane ExploreModel.
func NewExploreModel(cfg *config.Config, st *store.Store) ExploreModel {
	sp := spinner.New()
	sp.Spinner = spinner.Dot

	radars := []string{""}
	if cfg != nil {
		var names []string
		for name := range cfg.Radars {
			names = append(names, name)
		}
		sort.Strings(names)
		radars = append(radars, names...)
	}

	return ExploreModel{
		cfg:        cfg,
		store:      st,
		radarNames: radars,
		spinner:    sp,
		width:      110,
		height:     30,
	}
}

func (m ExploreModel) Init() tea.Cmd {
	return m.loadReposCmd()
}

func (m ExploreModel) loadReposCmd() tea.Cmd {
	f := store.ListFilter{
		Status:    statusTabs[m.tabIdx],
		RadarName: m.radarNames[m.radarIdx],
		SortBy:    sortModes[m.sortIdx],
		Limit:     100,
	}
	return func() tea.Msg {
		repos, err := m.store.ListRepos(context.Background(), f)
		return reposLoadedMsg{repos: repos, err: err}
	}
}

func (m ExploreModel) runScanCmd() tea.Cmd {
	return func() tea.Msg {
		ghClient := github.NewClient(m.cfg.EffectiveGitHubToken())
		scorer, err := llm.NewScorer(m.cfg, false)
		if err != nil {
			return scanFinishedMsg{err: err}
		}
		rep, err := scanner.Run(context.Background(), m.cfg, m.store, ghClient, scorer, scanner.ScanOptions{
			RadarName: m.radarNames[m.radarIdx],
		})
		return scanFinishedMsg{report: rep, err: err}
	}
}

func (m ExploreModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case spinner.TickMsg:
		if m.scanning {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
	case reposLoadedMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			return m, nil
		}
		m.repos = msg.repos
		if m.cursor >= len(m.repos) {
			m.cursor = maxInt(0, len(m.repos)-1)
		}
	case scanFinishedMsg:
		m.scanning = false
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			return m, nil
		}
		m.errMsg = ""
		m.toast = fmt.Sprintf("Tarama tamamlandı: %d yeni nitelikli aday", len(msg.report.NewQualified))
		return m, m.loadReposCmd()
	case tea.KeyMsg:
		m.errMsg = ""
		switch msg.String() {
		case "ctrl+c", "q", "esc":
			return m, tea.Quit
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.repos)-1 {
				m.cursor++
			}
		case "tab":
			m.tabIdx = (m.tabIdx + 1) % len(statusTabs)
			m.cursor = 0
			return m, m.loadReposCmd()
		case "s":
			m.sortIdx = (m.sortIdx + 1) % len(sortModes)
			m.cursor = 0
			return m, m.loadReposCmd()
		case "f":
			m.radarIdx = (m.radarIdx + 1) % len(m.radarNames)
			m.cursor = 0
			return m, m.loadReposCmd()
		case "b":
			if len(m.repos) > 0 {
				cur := m.repos[m.cursor]
				nextStatus := store.StatusBookmarked
				if cur.Status == store.StatusBookmarked {
					nextStatus = store.StatusNew
				}
				if err := m.store.UpdateStatus(context.Background(), cur.FullName, nextStatus); err != nil {
					m.errMsg = err.Error()
					return m, nil
				}
				m.toast = fmt.Sprintf("%s -> %s", cur.FullName, nextStatus)
				return m, m.loadReposCmd()
			}
		case "x", "d":
			if len(m.repos) > 0 {
				cur := m.repos[m.cursor]
				if err := m.store.UpdateStatus(context.Background(), cur.FullName, store.StatusDismissed); err != nil {
					m.errMsg = err.Error()
					return m, nil
				}
				m.toast = fmt.Sprintf("Gizlendi: %s", cur.FullName)
				return m, m.loadReposCmd()
			}
		case "enter", "o":
			if len(m.repos) > 0 {
				cur := m.repos[m.cursor]
				if err := OpenURL(cur.URL); err != nil {
					m.errMsg = err.Error()
				} else {
					m.toast = "Tarayıcıda açıldı: " + cur.FullName
				}
			}
		case "r":
			if !m.scanning {
				m.scanning = true
				m.toast = "Tarama başlatıldı..."
				return m, tea.Batch(m.spinner.Tick, m.runScanCmd())
			}
		}
	}
	return m, nil
}

func (m ExploreModel) View() string {
	var b strings.Builder

	// Top bar
	var tabs []string
	for i, t := range statusTabs {
		if i == m.tabIdx {
			tabs = append(tabs, tuiTabActive.Render(strings.ToUpper(t)))
		} else {
			tabs = append(tabs, tuiTabInactive.Render(strings.ToUpper(t)))
		}
	}
	radarLabel := "all"
	if m.radarNames[m.radarIdx] != "" {
		radarLabel = m.radarNames[m.radarIdx]
	}
	header := fmt.Sprintf("%s  %s  %s",
		tuiHeaderStyle.Render("prestar"),
		strings.Join(tabs, " "),
		tuiDim.Render(fmt.Sprintf("radar:%s · sort:%s · (%d)", radarLabel, sortModes[m.sortIdx], len(m.repos))),
	)
	b.WriteString(header + "\n")

	// Split panes
	totalW := maxInt(60, m.width)
	leftW := totalW * 42 / 100
	rightW := totalW - leftW - 6
	paneH := maxInt(12, m.height-6)

	leftContent := m.renderLeftPane(leftW-4, paneH)
	rightContent := m.renderRightPane(rightW-4)

	leftPane := tuiPaneBorder.Width(leftW).Height(paneH).Render(leftContent)
	rightPane := tuiPaneBorder.Width(rightW).Height(paneH).Render(rightContent)
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane) + "\n")

	// Bottom status/help bar
	if m.scanning {
		b.WriteString(m.spinner.View() + " Tarama çalışıyor... ")
	} else if m.errMsg != "" {
		b.WriteString(tuiErrStyle.Render("Hata: "+m.errMsg) + "\n")
	} else if m.toast != "" {
		b.WriteString(tuiToastStyle.Render(m.toast) + "\n")
	}
	b.WriteString(tuiDim.Render("↑/↓: gezin · o/Enter: aç · b: favori · x: gizle · Tab: sekme · f: radar · s: sırala · r: tara · q: çık"))
	return b.String()
}

func (m ExploreModel) renderLeftPane(maxW, maxH int) string {
	if len(m.repos) == 0 {
		return tuiDim.Render("Aday bulunamadı.\n'r' tuşuyla tarama başlatabilirsiniz.")
	}
	start := 0
	if m.cursor >= maxH {
		start = m.cursor - maxH + 1
	}
	var lines []string
	for i := start; i < len(m.repos) && len(lines) < maxH; i++ {
		r := m.repos[i]
		mark := " "
		if r.Status == store.StatusBookmarked {
			mark = "★"
		}
		score := fmt.Sprintf("%2d", r.LLMScore)
		if r.ScoredAt == nil {
			score = "--"
		}
		line := fmt.Sprintf("%s [%s] %s (+%.1f/g)", mark, score, r.FullName, r.VelocityPerDay)
		if len([]rune(line)) > maxW && maxW > 3 {
			runes := []rune(line)
			line = string(runes[:maxW-1]) + "…"
		}
		if i == m.cursor {
			lines = append(lines, tuiActiveItem.Render("> "+line))
		} else {
			lines = append(lines, "  "+line)
		}
	}
	return strings.Join(lines, "\n")
}

func (m ExploreModel) renderRightPane(maxW int) string {
	if len(m.repos) == 0 || m.cursor >= len(m.repos) {
		return tuiDim.Render("Detayları görmek için bir repo seçin.")
	}
	r := m.repos[m.cursor]
	var b strings.Builder
	b.WriteString(tuiActiveItem.Render(r.FullName) + "\n")
	b.WriteString(tuiDim.Render(r.URL) + "\n\n")

	scoreText := fmt.Sprintf("%d/10", r.LLMScore)
	if r.ScoredAt == nil {
		scoreText = "no-llm"
	}
	b.WriteString(fmt.Sprintf("%s · ★ %d (+%.1f/gün, %s) · %s · %s\n",
		tuiScoreBadge.Render("Puan: "+scoreText), r.Stars, r.VelocityPerDay, r.VelocitySource, r.Language, r.LicenseSPDX))
	b.WriteString(fmt.Sprintf("CI: %v · Release/Tag: %v · Good First Issue: %d · Radar: %s\n\n",
		r.HasCI, r.HasRelease, r.GoodFirstIssues, r.RadarName))

	if r.LLMSummary != "" {
		b.WriteString("Özet:\n" + r.LLMSummary + "\n\n")
	} else if r.Description != "" {
		b.WriteString("Açıklama:\n" + r.Description + "\n\n")
	}
	if r.LLMWhyNotable != "" {
		b.WriteString("Neden Önemli:\n" + r.LLMWhyNotable + "\n\n")
	}
	if len(r.LLMTags) > 0 {
		b.WriteString(tuiDim.Render("Etiketler: " + strings.Join(r.LLMTags, ", ")))
	}
	_ = maxW
	return b.String()
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// RunExplore launches the interactive split-pane Bubble Tea TUI.
func RunExplore(cfg *config.Config, st *store.Store) error {
	p := tea.NewProgram(NewExploreModel(cfg, st), tea.WithAltScreen())
	_, err := p.Run()
	return err
}
