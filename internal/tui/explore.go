package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/i18n"
	"github.com/makesikann/prestar/internal/llm"
	"github.com/makesikann/prestar/internal/scanner"
	"github.com/makesikann/prestar/internal/store"
)

var (
	tuiHeaderStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205"))
	tuiTabActive   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("86")).Padding(0, 1)
	tuiTabInactive = lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Padding(0, 1)
	tuiPaneBorder  = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("238")).Padding(0, 1)
	tuiActiveItem  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("255"))
	tuiCursorArrow = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("86"))

	// Visual hierarchy score & velocity badges
	tuiScore10     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("46"))
	tuiScore9      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220"))
	tuiScore8      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("86"))
	tuiScore7      = lipgloss.NewStyle().Foreground(lipgloss.Color("250"))
	tuiScoreLow    = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	tuiVelHot      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("208"))
	tuiVelNorm     = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	tuiBadgeOK     = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	tuiBadgeGFI    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("213"))
	tuiSectionHead = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("86"))

	tuiDim        = lipgloss.NewStyle().Foreground(lipgloss.Color("243"))
	tuiToastStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	tuiErrStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
)

var (
	statusTabs = []string{store.StatusNew, store.StatusBookmarked, "all", store.StatusDismissed}
	sortModes  = []string{store.SortByBalanced, store.SortByRank, store.SortByVelocity, store.SortByScore, store.SortByStars, store.SortByRecent}
	minScores  = []int{7, 8, 9, 6, 1}
)

type reposLoadedMsg struct {
	repos []store.Repo
	err   error
}

type scanFinishedMsg struct {
	report    *scanner.ScanReport
	autoNoLLM bool
	err       error
}

type rescoreFinishedMsg struct {
	report *scanner.RescoreReport
	err    error
}

// ExploreModel repoları incelemek ve yönetmek için bölünmüş panelli Bubble Tea TUI arayüzüdür.
type ExploreModel struct {
	cfgPath     string
	cfg         *config.Config
	store       *store.Store
	inSettings  bool
	settings    SettingsModel
	allRepos    []store.Repo
	repos       []store.Repo
	cursor      int
	tabIdx      int
	sortIdx     int
	radarIdx    int
	radarNames  []string
	minScore    int
	searching   bool
	searchInput textinput.Model
	width       int
	height      int
	scanning    bool
	scanCancel  context.CancelFunc
	spinner     spinner.Model
	openURL     func(string) error
	toast       string
	errMsg      string
}

// NewExploreModel yeni bir bölünmüş panelli ExploreModel oluşturur.
func NewExploreModel(cfg *config.Config, st *store.Store) ExploreModel {
	return NewExploreModelWithPath("", cfg, st)
}

// NewExploreModelWithPath canlı 'c' ayar düzenlemesi için configPath'e bağlı bir ExploreModel oluşturur.
func NewExploreModelWithPath(cfgPath string, cfg *config.Config, st *store.Store) ExploreModel {
	sp := spinner.New()
	sp.Spinner = spinner.Dot

	ti := textinput.New()
	ti.Placeholder = i18n.T("search repo, language, summary or tag...", "repo, dil, özet veya etiket ara...")
	ti.CharLimit = 64
	ti.Width = 34

	radars := collectRadarList(cfg, st)
	initMin := 7
	if cfg != nil && cfg.Defaults.MinScore > 0 {
		initMin = cfg.Defaults.MinScore
	}

	return ExploreModel{
		cfgPath:     cfgPath,
		cfg:         cfg,
		store:       st,
		radarNames:  radars,
		minScore:    initMin,
		searchInput: ti,
		spinner:     sp,
		openURL:     OpenURL,
		width:       120,
		height:      32,
	}
}

func collectRadarList(cfg *config.Config, st *store.Store) []string {
	seenRadars := make(map[string]struct{})
	if cfg != nil {
		for name := range cfg.Radars {
			seenRadars[name] = struct{}{}
		}
	}
	if st != nil {
		if dbRadars, err := st.DistinctRadars(context.Background()); err == nil {
			for _, name := range dbRadars {
				seenRadars[name] = struct{}{}
			}
		}
	}
	var names []string
	for name := range seenRadars {
		names = append(names, name)
	}
	sort.Strings(names)
	return append([]string{""}, names...)
}

func (m ExploreModel) Init() tea.Cmd {
	return m.loadReposCmd()
}

const exploreQueryLimit = 300

func (m ExploreModel) loadReposCmd() tea.Cmd {
	tabStatus := statusTabs[m.tabIdx]
	effectiveMin := m.minScore
	if tabStatus == store.StatusBookmarked || tabStatus == store.StatusDismissed {
		effectiveMin = 0
	}
	f := store.ListFilter{
		Status:      tabStatus,
		RadarName:   m.radarNames[m.radarIdx],
		MinScore:    effectiveMin,
		SearchQuery: strings.TrimSpace(m.searchInput.Value()),
		SortBy:      sortModes[m.sortIdx],
		Limit:       exploreQueryLimit,
	}
	return func() tea.Msg {
		repos, err := m.store.ListRepos(context.Background(), f)
		return reposLoadedMsg{repos: repos, err: err}
	}
}

func (m *ExploreModel) applySearchFilter() {
	q := strings.ToLower(strings.TrimSpace(m.searchInput.Value()))
	if q == "" {
		m.repos = m.allRepos
	} else {
		filtered := make([]store.Repo, 0, len(m.allRepos))
		for _, r := range m.allRepos {
			hay := strings.ToLower(strings.Join([]string{
				r.FullName, r.Language, r.RadarName, r.LLMCategory,
				r.LLMSummary, r.LLMWhyNotable, r.Description,
				strings.Join(r.LLMTags, " "), strings.Join(r.Topics, " "),
			}, " "))
			if strings.Contains(hay, q) {
				filtered = append(filtered, r)
			}
		}
		m.repos = filtered
	}
	if m.cursor >= len(m.repos) {
		m.cursor = maxInt(0, len(m.repos)-1)
	}
}

func (m ExploreModel) runScanCmd(ctx context.Context) tea.Cmd {
	cfgSnap := m.cfg.Clone()
	radarName := m.radarNames[m.radarIdx]
	return func() tea.Msg {
		ghClient := github.NewClient(cfgSnap.EffectiveGitHubToken())
		scorer, autoNoLLM, err := llm.NewScorerOrNoop(cfgSnap, false)
		if err != nil {
			return scanFinishedMsg{err: err}
		}
		rep, err := scanner.Run(ctx, cfgSnap, m.store, ghClient, scorer, scanner.ScanOptions{
			RadarName: radarName,
			NoLLM:     autoNoLLM,
		})
		return scanFinishedMsg{report: rep, autoNoLLM: autoNoLLM, err: err}
	}
}

func (m ExploreModel) runUnscoredRescoreCmd(ctx context.Context) tea.Cmd {
	cfgSnap := m.cfg.Clone()
	radarName := m.radarNames[m.radarIdx]
	return func() tea.Msg {
		ghClient := github.NewClient(cfgSnap.EffectiveGitHubToken())
		scorer, err := llm.NewScorer(cfgSnap, false)
		if err != nil {
			return rescoreFinishedMsg{err: err}
		}
		rep, err := scanner.Rescore(ctx, cfgSnap, m.store, ghClient, scorer, scanner.RescoreOptions{
			RadarName:    radarName,
			OnlyUnscored: true,
		})
		return rescoreFinishedMsg{report: rep, err: err}
	}
}

func (m ExploreModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Always handle background scan/rescore completion even while Settings Studio is open,
	// so m.scanning never stays permanently locked.
	switch msg := msg.(type) {
	case scanFinishedMsg:
		m.scanning = false
		if m.scanCancel != nil {
			m.scanCancel()
			m.scanCancel = nil
		}
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			return m, nil
		}
		m.errMsg = ""
		if msg.report.FirstError != "" {
			m.errMsg = msg.report.FirstError
		}
		if msg.report.QuotaHint != "" {
			m.toast = msg.report.QuotaHint
		} else if msg.autoNoLLM {
			m.toast = fmt.Sprintf(i18n.T("Done: %d new (signals + velocity)", "Bitti: %d yeni (sinyal + hız)"), len(msg.report.NewQualified))
		} else {
			m.toast = fmt.Sprintf(i18n.T("Done: %d new (%d AI reqs)", "Bitti: %d yeni (%d AI isteği)"), len(msg.report.NewQualified), msg.report.LLMRequests)
		}
		if m.inSettings {
			return m, nil
		}
		return m, m.loadReposCmd()
	case rescoreFinishedMsg:
		m.scanning = false
		if m.scanCancel != nil {
			m.scanCancel()
			m.scanCancel = nil
		}
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			return m, nil
		}
		if msg.report.Rescored == 0 && msg.report.Errors > 0 && msg.report.FirstError != "" {
			m.errMsg = fmt.Sprintf(i18n.T("Rescore failed (0/%d): %s", "Yeniden puanlama başarısız (0/%d): %s"), msg.report.TotalSelected, msg.report.FirstError)
			m.toast = ""
		} else {
			m.errMsg = ""
			if msg.report.FirstError != "" {
				m.errMsg = msg.report.FirstError
			}
			m.toast = fmt.Sprintf(i18n.T("Scored %d/%d unscored (%d AI reqs)", "%d/%d puansız repo puanlandı (%d AI)"), msg.report.Rescored, msg.report.TotalSelected, msg.report.LLMRequests)
		}
		if m.inSettings {
			return m, nil
		}
		return m, m.loadReposCmd()
	}

	if m.inSettings {
		if ws, ok := msg.(tea.WindowSizeMsg); ok {
			m.width = ws.Width
			m.height = ws.Height
		}
		next, cmd := m.settings.Update(msg)
		m.settings = next.(SettingsModel)
		if m.settings.Done {
			m.inSettings = false
			m.cfg = m.settings.Config()
			i18n.SetLanguage(m.cfg.Language)
			m.minScore = m.cfg.Defaults.MinScore
			m.radarNames = collectRadarList(m.cfg, m.store)
			if m.radarIdx >= len(m.radarNames) {
				m.radarIdx = 0
			}
			m.toast = i18n.T("Settings updated and applied live", "Ayarlar güncellendi ve canlı uygulandı")
			return m, m.loadReposCmd()
		}
		return m, cmd
	}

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
		m.allRepos = msg.repos
		m.applySearchFilter()
	case tea.KeyMsg:
		if m.searching {
			switch msg.String() {
			case "ctrl+c":
				if m.scanCancel != nil {
					m.scanCancel()
					m.scanCancel = nil
				}
				return m, tea.Quit
			case "enter":
				m.searching = false
				m.searchInput.Blur()
				return m, m.loadReposCmd()
			case "esc":
				m.searching = false
				m.searchInput.SetValue("")
				m.searchInput.Blur()
				m.applySearchFilter()
				return m, m.loadReposCmd()
			default:
				var cmd tea.Cmd
				m.searchInput, cmd = m.searchInput.Update(msg)
				m.applySearchFilter()
				m.cursor = 0
				return m, tea.Batch(cmd, m.loadReposCmd())
			}
		}

		m.errMsg = ""
		switch msg.String() {
		case "ctrl+c", "q":
			if m.scanCancel != nil {
				m.scanCancel()
				m.scanCancel = nil
			}
			return m, tea.Quit
		case "esc":
			if m.searchInput.Value() != "" {
				m.searchInput.SetValue("")
				m.applySearchFilter()
				m.toast = i18n.T("Search filter cleared", "Arama filtresi temizlendi")
				return m, m.loadReposCmd()
			}
			if m.scanCancel != nil {
				m.scanCancel()
				m.scanCancel = nil
			}
			return m, tea.Quit
		case "/":
			m.searching = true
			m.toast = ""
			return m, m.searchInput.Focus()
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
		case "shift+tab":
			m.tabIdx = (m.tabIdx - 1 + len(statusTabs)) % len(statusTabs)
			m.cursor = 0
			return m, m.loadReposCmd()
		case "1", "2", "3", "4":
			idx := int(msg.String()[0] - '1')
			if idx < len(statusTabs) {
				m.tabIdx = idx
				m.cursor = 0
				return m, m.loadReposCmd()
			}
		case "s":
			m.sortIdx = (m.sortIdx + 1) % len(sortModes)
			m.cursor = 0
			m.toast = i18n.T("Sort: ", "Sıra: ") + sortModeLabel(sortModes[m.sortIdx])
			return m, m.loadReposCmd()
		case "f":
			m.radarIdx = (m.radarIdx + 1) % len(m.radarNames)
			m.cursor = 0
			return m, m.loadReposCmd()
		case "m":
			if m.isSignalsMode() && !m.hasScoredRepos() {
				m.toast = i18n.T("Min score disabled in signals mode", "Sinyal modunda puan barajı kapalı")
				return m, nil
			}
			nextMin := minScores[0]
			for i, v := range minScores {
				if v == m.minScore {
					nextMin = minScores[(i+1)%len(minScores)]
					break
				}
			}
			m.minScore = nextMin
			m.cursor = 0
			m.toast = fmt.Sprintf(i18n.T("Min score: %d+", "Baraj: %d+"), m.minScore)
			return m, m.loadReposCmd()
		case "b":
			if len(m.repos) > 0 {
				cur := m.repos[m.cursor]
				nextStatus := store.StatusBookmarked
				if cur.Status == store.StatusBookmarked {
					// Return unbookmarked repos to seen so they don't re-clutter the NEW inbox.
					nextStatus = store.StatusSeen
				}
				if err := m.store.UpdateStatus(context.Background(), cur.FullName, nextStatus); err != nil {
					m.errMsg = err.Error()
					return m, nil
				}
				m.toast = fmt.Sprintf("%s · %s", cur.FullName, statusActionLabel(nextStatus))
				return m, m.loadReposCmd()
			}
		case "x", "d":
			if len(m.repos) > 0 {
				cur := m.repos[m.cursor]
				nextStatus := store.StatusDismissed
				msgText := fmt.Sprintf(i18n.T("Dismissed: %s (in DISMISSED tab)", "Gizlendi: %s (GİZLİ sekmesinde)"), cur.FullName)
				if cur.Status == store.StatusDismissed {
					nextStatus = store.StatusNew
					msgText = fmt.Sprintf(i18n.T("Restored (NEW): %s", "Geri alındı (YENİ): %s"), cur.FullName)
				}
				if err := m.store.UpdateStatus(context.Background(), cur.FullName, nextStatus); err != nil {
					m.errMsg = err.Error()
					return m, nil
				}
				m.toast = msgText
				return m, m.loadReposCmd()
			}
		case "v":
			if len(m.repos) > 0 {
				cur := m.repos[m.cursor]
				var nextStatus, msgText string
				switch cur.Status {
				case store.StatusNew:
					nextStatus = store.StatusSeen
					msgText = fmt.Sprintf(i18n.T("Marked read: %s (in ALL tab)", "Okundu: %s (TÜMÜ sekmesinde)"), cur.FullName)
				case store.StatusSeen:
					nextStatus = store.StatusNew
					msgText = fmt.Sprintf(i18n.T("Marked unread (NEW): %s", "Okunmadı (YENİ): %s"), cur.FullName)
				case store.StatusDismissed:
					nextStatus = store.StatusNew
					msgText = fmt.Sprintf(i18n.T("Restored (NEW): %s", "Geri alındı (YENİ): %s"), cur.FullName)
				default:
					m.toast = i18n.T("Bookmarked repo — press 'b' to remove bookmark", "Favori repo — favoriden çıkarmak için 'b' kullanın")
					return m, nil
				}
				if err := m.store.UpdateStatus(context.Background(), cur.FullName, nextStatus); err != nil {
					m.errMsg = err.Error()
					return m, nil
				}
				m.toast = msgText
				return m, m.loadReposCmd()
			}
		case "A":
			var marked int64
			for _, r := range m.repos {
				if r.Status == store.StatusNew {
					if err := m.store.UpdateStatus(context.Background(), r.FullName, store.StatusSeen); err != nil {
						m.errMsg = err.Error()
						return m, nil
					}
					marked++
				}
			}
			if marked == 0 {
				m.toast = i18n.T("No unread new repos in current view", "Mevcut görünümde okunmamış yeni repo yok")
				return m, nil
			}
			m.toast = fmt.Sprintf(i18n.T("%d repos marked read (in ALL tab)", "%d repo okundu olarak işaretlendi (TÜMÜ sekmesinde)"), marked)
			return m, m.loadReposCmd()
		case "enter", "o":
			if len(m.repos) > 0 {
				cur := m.repos[m.cursor]
				opener := m.openURL
				if opener == nil {
					opener = OpenURL
				}
				if err := opener(cur.URL); err != nil {
					m.errMsg = err.Error()
					return m, nil
				}
				if cur.Status == store.StatusNew {
					if err := m.store.UpdateStatus(context.Background(), cur.FullName, store.StatusSeen); err != nil {
						m.errMsg = err.Error()
						return m, nil
					}
					m.toast = i18n.T("Opened in browser (read): ", "Tarayıcıda açıldı (okundu): ") + cur.FullName
					return m, m.loadReposCmd()
				}
				m.toast = i18n.T("Opened in browser: ", "Tarayıcıda açıldı: ") + cur.FullName
			}
		case "c":
			m.settings = NewSettingsModel(m.cfgPath, m.cfg, true)
			m.settings.width = m.width
			m.settings.height = m.height
			m.inSettings = true
			return m, nil
		case "u":
			if m.isSignalsMode() {
				m.toast = i18n.T("Add an LLM key in settings ('c') to enable AI scoring", "AI puanlama için ayarlardan ('c') bir LLM anahtarı ekleyin")
				return m, nil
			}
			if !m.scanning {
				ctx, cancel := context.WithCancel(context.Background())
				m.scanCancel = cancel
				m.scanning = true
				m.toast = i18n.T("Scoring unscored repos...", "Puansız repolar puanlanıyor...")
				return m, tea.Batch(m.spinner.Tick, m.runUnscoredRescoreCmd(ctx))
			}
		case "r":
			if !m.scanning {
				ctx, cancel := context.WithCancel(context.Background())
				m.scanCancel = cancel
				m.scanning = true
				m.toast = i18n.T("Scan started...", "Tarama başlatıldı...")
				return m, tea.Batch(m.spinner.Tick, m.runScanCmd(ctx))
			}
		}
	}
	return m, nil
}

func (m ExploreModel) View() string {
	if m.inSettings {
		return m.settings.View()
	}
	var b strings.Builder

	var tabs []string
	for i, t := range statusTabs {
		label := statusTabLabel(t)
		if i == m.tabIdx {
			tabs = append(tabs, tuiTabActive.Render(label))
		} else {
			tabs = append(tabs, tuiTabInactive.Render(label))
		}
	}
	radarLabel := i18n.T("all", "tümü")
	if m.radarNames[m.radarIdx] != "" {
		radarLabel = m.radarNames[m.radarIdx]
	}
	countLabel := fmt.Sprintf("(%d)", len(m.repos))
	if len(m.allRepos) >= exploreQueryLimit {
		countLabel = fmt.Sprintf("(%d+)", len(m.repos))
	}
	var metaBar string
	if m.isSignalsMode() {
		metaBar = fmt.Sprintf(i18n.T("radar:%s · sort:%s · signals · %s", "radar:%s · sıra:%s · sinyal · %s"), radarLabel, sortModeLabel(sortModes[m.sortIdx]), countLabel)
	} else {
		metaBar = fmt.Sprintf(i18n.T("radar:%s · sort:%s · min:%d+ · %s", "radar:%s · sıra:%s · baraj:%d+ · %s"), radarLabel, sortModeLabel(sortModes[m.sortIdx]), m.minScore, countLabel)
	}
	if !m.searching && m.searchInput.Value() != "" {
		metaBar += fmt.Sprintf(i18n.T(" · search:%q", " · ara:%q"), m.searchInput.Value())
	}
	header := fmt.Sprintf("%s  %s  %s",
		tuiHeaderStyle.Render("prestar"),
		strings.Join(tabs, " "),
		tuiDim.Render(metaBar),
	)
	b.WriteString(header + "\n")

	totalW := m.width
	if totalW <= 0 {
		totalW = 120
	}
	if totalW < 36 {
		totalW = 36
	}
	leftW := totalW * 44 / 100
	rightW := totalW - leftW - 6
	if leftW < 16 {
		leftW = 16
	}
	if rightW < 16 {
		rightW = 16
	}
	paneH := maxInt(6, m.height-6)

	leftContent := m.renderLeftPane(maxInt(12, leftW-4), paneH)
	rightContent := clipLines(m.renderRightPane(maxInt(12, rightW-4)), paneH)

	leftPane := tuiPaneBorder.Width(leftW).Height(paneH).MaxHeight(paneH + 2).Render(leftContent)
	rightPane := tuiPaneBorder.Width(rightW).Height(paneH).MaxHeight(paneH + 2).Render(rightContent)
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane) + "\n")

	if m.searching {
		b.WriteString("/ " + m.searchInput.View() + "  " + tuiDim.Render(i18n.T("(Enter: apply · Esc: clear)", "(Enter: uygula · Esc: temizle)")) + "\n")
	} else if m.scanning {
		b.WriteString(m.spinner.View() + " " + i18n.T("Scanning...", "Tarama çalışıyor...") + "\n")
	} else if m.errMsg != "" {
		b.WriteString(tuiErrStyle.Render(i18n.T("Error: ", "Hata: ")+m.errMsg) + "\n")
	} else if m.toast != "" {
		b.WriteString(tuiToastStyle.Render(m.toast) + "\n")
	}
	b.WriteString(tuiDim.Render(i18n.T(
		"↑/↓ · 1-4:tab · o:open · v:read · A:all read · b:save · x:hide · /:find · m:min · f:radar · s:sort · r:scan · u:score · c:cfg · q:quit",
		"↑/↓ · 1-4:sekme · o:aç · v:okundu · A:hepsi · b:favori · x:gizle · /:ara · m:baraj · f:radar · s:sıra · r:tara · u:puan · c:ayar · q:çık",
	)))
	return b.String()
}

func formatScorePill(r store.Repo) string {
	if r.ScoredAt == nil {
		return tuiScoreLow.Render("[--]")
	}
	raw := fmt.Sprintf("[%2d]", r.LLMScore)
	switch {
	case r.LLMScore >= 10:
		return tuiScore10.Render(raw)
	case r.LLMScore == 9:
		return tuiScore9.Render(raw)
	case r.LLMScore == 8:
		return tuiScore8.Render(raw)
	case r.LLMScore == 7:
		return tuiScore7.Render(raw)
	default:
		return tuiScoreLow.Render(raw)
	}
}

func formatVelocityTag(vel float64) string {
	raw := fmt.Sprintf("(+%.1f/%s)", vel, i18n.T("d", "g"))
	if vel >= 10.0 {
		return tuiVelHot.Render(raw)
	}
	return tuiVelNorm.Render(raw)
}

func (m ExploreModel) renderLeftPane(maxW, maxH int) string {
	if len(m.repos) == 0 {
		if m.searchInput.Value() != "" {
			return tuiDim.Render(fmt.Sprintf(i18n.T(
				"No candidates matching %q.\nPress Esc to clear the filter.",
				"%q aramasıyla eşleşen aday yok.\nEsc ile filtreyi temizleyebilirsiniz.",
			), m.searchInput.Value()))
		}
		tabStatus := statusTabs[m.tabIdx]
		if m.isSignalsMode() || tabStatus == store.StatusBookmarked || tabStatus == store.StatusDismissed {
			return tuiDim.Render(i18n.T(
				"No candidates found.\nPress 'r' to start a scan or 'c' for settings.",
				"Aday bulunamadı.\n'r' ile tarama başlatabilir veya 'c' ile ayarları açabilirsiniz.",
			))
		}
		return tuiDim.Render(fmt.Sprintf(i18n.T(
			"Nothing matches (%d+).\n'm' lower min · 'r' scan",
			"%d+ için repo yok.\n'm' baraj düşür · 'r' tara",
		), m.minScore))
	}
	start := 0
	if m.cursor >= maxH {
		start = m.cursor - maxH + 1
	}

	signalsMode := m.isSignalsMode()

	var lines []string
	for i := start; i < len(m.repos) && len(lines) < maxH; i++ {
		r := m.repos[i]
		mark := " "
		switch r.Status {
		case store.StatusBookmarked:
			mark = tuiScore9.Render("★")
		case store.StatusNew:
			if statusTabs[m.tabIdx] == "all" {
				mark = tuiBadgeOK.Render("•")
			}
		case store.StatusDismissed:
			mark = tuiDim.Render("x")
		}
		vel := formatVelocityTag(r.VelocityPerDay)
		showPill := r.ScoredAt != nil || !signalsMode
		nameBudget := maxInt(14, maxW-19)
		if !showPill {
			nameBudget = maxInt(14, maxW-14)
		}

		name := r.FullName
		if nameRunes := []rune(name); len(nameRunes) > nameBudget {
			name = string(nameRunes[:nameBudget-1]) + "…"
		}

		if showPill {
			pill := formatScorePill(r)
			if i == m.cursor {
				lines = append(lines, fmt.Sprintf("%s %s %s %s %s", tuiCursorArrow.Render(">"), mark, pill, tuiActiveItem.Render(name), vel))
			} else {
				lines = append(lines, fmt.Sprintf("  %s %s %s %s", mark, pill, name, vel))
			}
		} else {
			if i == m.cursor {
				lines = append(lines, fmt.Sprintf("%s %s %s %s", tuiCursorArrow.Render(">"), mark, tuiActiveItem.Render(name), vel))
			} else {
				lines = append(lines, fmt.Sprintf("  %s %s %s", mark, name, vel))
			}
		}
	}
	return strings.Join(lines, "\n")
}

func (m ExploreModel) renderRightPane(maxW int) string {
	if len(m.repos) == 0 || m.cursor >= len(m.repos) {
		return tuiDim.Render(i18n.T("Select a repo to view details.", "Detayları görmek için bir repo seçin."))
	}
	r := m.repos[m.cursor]
	wrapW := maxInt(32, maxW)
	wrapStyle := lipgloss.NewStyle().Width(wrapW)

	var b strings.Builder
	title := r.FullName
	if r.LLMCategory != "" {
		title += "  [" + r.LLMCategory + "]"
	}
	b.WriteString(tuiActiveItem.Render(title) + "\n")
	b.WriteString(tuiDim.Render(r.URL) + "\n\n")

	signalsMode := m.isSignalsMode()
	lang := r.Language
	if lang == "" {
		lang = "-"
	}
	lic := r.LicenseSPDX
	if lic == "" {
		lic = "-"
	}
	if r.ScoredAt == nil && signalsMode {
		b.WriteString(fmt.Sprintf("★ %d %s · %s · %s\n",
			r.Stars, formatVelocityTag(r.VelocityPerDay), lang, lic))
	} else {
		scoreBadge := formatScorePill(r)
		b.WriteString(fmt.Sprintf(i18n.T("Score: %s · ★ %d %s · %s · %s\n", "Puan: %s · ★ %d %s · %s · %s\n"),
			scoreBadge, r.Stars, formatVelocityTag(r.VelocityPerDay), lang, lic))
	}

	var sigs []string
	if r.HasCI {
		sigs = append(sigs, tuiBadgeOK.Render("✓ CI"))
	} else {
		sigs = append(sigs, tuiDim.Render(i18n.T("· no CI", "· CI yok")))
	}
	if r.HasRelease {
		sigs = append(sigs, tuiBadgeOK.Render("✓ Release/Tag"))
	} else {
		sigs = append(sigs, tuiDim.Render(i18n.T("· no release", "· Release yok")))
	}
	if r.GoodFirstIssues > 0 {
		sigs = append(sigs, tuiBadgeGFI.Render(fmt.Sprintf("★ GFI: %d", r.GoodFirstIssues)))
	}
	sigs = append(sigs, tuiDim.Render("radar:"+r.RadarName))
	switch r.Status {
	case store.StatusSeen:
		sigs = append(sigs, tuiDim.Render(i18n.T("read", "okundu")))
	case store.StatusBookmarked:
		sigs = append(sigs, tuiScore9.Render(i18n.T("bookmarked", "favori")))
	case store.StatusDismissed:
		sigs = append(sigs, tuiErrStyle.Render(i18n.T("dismissed", "gizli")))
	}
	b.WriteString(strings.Join(sigs, "  ") + "\n")
	if r.ScoredAt == nil {
		pushed := "-"
		if !r.RepoPushedAt.IsZero() {
			pushed = r.RepoPushedAt.Format("2006-01-02")
		}
		b.WriteString(tuiDim.Render(fmt.Sprintf(i18n.T("Forks: %d · Open Issues: %d · Last Push: %s", "Fork: %d · Açık Issue: %d · Son Commit: %s"), r.Forks, r.OpenIssues, pushed)) + "\n")
	}
	b.WriteString("\n")

	if r.LLMSummary != "" {
		b.WriteString(tuiSectionHead.Render(i18n.T("Summary:", "Özet:")) + "\n" + wrapStyle.Render(r.LLMSummary) + "\n\n")
	} else if r.Description != "" {
		b.WriteString(tuiSectionHead.Render(i18n.T("Description:", "Açıklama:")) + "\n" + wrapStyle.Render(r.Description) + "\n\n")
	}
	if r.LLMWhyNotable != "" {
		b.WriteString(tuiSectionHead.Render(i18n.T("Why Notable:", "Neden Önemli:")) + "\n" + wrapStyle.Render(r.LLMWhyNotable) + "\n\n")
	}
	if r.ScoredAt == nil && strings.TrimSpace(r.ReadmeExcerpt) != "" {
		if preview := previewReadmeLines(r.ReadmeExcerpt, 10, 620); preview != "" {
			b.WriteString(tuiSectionHead.Render(i18n.T("README Preview:", "README Önizlemesi:")) + "\n" + wrapStyle.Render(preview) + "\n\n")
		}
	}
	if len(r.LLMTags) > 0 {
		b.WriteString(tuiDim.Render(i18n.T("Tags: ", "Etiketler: ") + strings.Join(r.LLMTags, ", ")))
	} else if r.ScoredAt == nil && len(r.Topics) > 0 {
		b.WriteString(tuiDim.Render(i18n.T("Topics: ", "Konular: ")+strings.Join(r.Topics, ", ")) + "\n")
	}
	if r.ScoredAt == nil && !signalsMode {
		b.WriteString("\n" + tuiDim.Render(i18n.T("Tip: Press 'u' to score this candidate.", "İpucu: Bu adayı puanlamak için 'u' kullanabilirsiniz.")))
	}
	return b.String()
}

func (m ExploreModel) hasScoredRepos() bool {
	for _, r := range m.allRepos {
		if r.ScoredAt != nil {
			return true
		}
	}
	return false
}

func (m ExploreModel) isSignalsMode() bool {
	if m.cfg == nil {
		return false
	}
	prov := strings.ToLower(strings.TrimSpace(m.cfg.LLM.Provider))
	if prov == "" || prov == "none" {
		return true
	}
	chain := m.cfg.BuildFallbackChain()
	if len(chain) == 0 {
		return true
	}
	// Match CLI NewScorerOrNoop parity: secondary ollama alone should not make TUI claim AI mode.
	if prov == "ollama" {
		return false
	}
	for _, t := range chain {
		if t.Provider != "ollama" {
			return false
		}
	}
	return true
}

func previewReadmeLines(raw string, maxLines, maxRunes int) string {
	var kept []string
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		kept = append(kept, trimmed)
		if len(kept) >= maxLines {
			break
		}
	}
	joined := strings.Join(kept, "\n")
	runes := []rune(joined)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes-1]) + "…"
	}
	return joined
}

func clipLines(s string, maxLines int) string {
	if maxLines <= 0 {
		return ""
	}
	lines := strings.Split(s, "\n")
	if len(lines) <= maxLines {
		return s
	}
	return strings.Join(lines[:maxLines], "\n")
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func sortModeLabel(mode string) string {
	switch mode {
	case store.SortByBalanced:
		return i18n.T("balanced", "dengeli")
	case store.SortByRank:
		return i18n.T("rank", "sıralı")
	case store.SortByVelocity:
		return i18n.T("velocity", "hız")
	case store.SortByScore:
		return i18n.T("score", "puan")
	case store.SortByStars:
		return i18n.T("stars", "yıldız")
	case store.SortByRecent:
		return i18n.T("recent", "yeni")
	default:
		return mode
	}
}

func statusActionLabel(status string) string {
	switch status {
	case store.StatusBookmarked:
		return i18n.T("bookmarked", "favoriye eklendi")
	case store.StatusSeen:
		return i18n.T("read", "okundu")
	case store.StatusDismissed:
		return i18n.T("dismissed", "gizlendi")
	case store.StatusNew:
		return i18n.T("new", "yeni")
	default:
		return status
	}
}

func statusTabLabel(status string) string {
	switch status {
	case store.StatusNew:
		return i18n.T("NEW", "YENİ")
	case store.StatusBookmarked:
		return i18n.T("BOOKMARKED", "FAVORİ")
	case "all":
		return i18n.T("ALL", "TÜMÜ")
	case store.StatusDismissed:
		return i18n.T("DISMISSED", "GİZLİ")
	default:
		return strings.ToUpper(status)
	}
}

// RunExplore etkileşimli bölünmüş panelli Bubble Tea TUI arayüzünü başlatır.
func RunExplore(cfg *config.Config, st *store.Store) error {
	cfgPath, _, _ := config.ResolvePath("")
	return RunExploreWithPath(cfgPath, cfg, st)
}

// RunExploreWithPath belirtilen config.toml dosyasına bağlı etkileşimli bölünmüş panelli TUI arayüzünü başlatır.
func RunExploreWithPath(cfgPath string, cfg *config.Config, st *store.Store) error {
	p := tea.NewProgram(NewExploreModelWithPath(cfgPath, cfg, st), tea.WithAltScreen())
	_, err := p.Run()
	return err
}
