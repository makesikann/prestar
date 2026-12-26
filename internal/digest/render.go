package digest

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/makesikann/prestar/internal/store"
)

// MarkdownOptions configures Markdown digest generation.
type MarkdownOptions struct {
	Title       string
	SinceLabel  string
	GeneratedAt time.Time
}

var (
	styleHeader   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205"))
	styleRepoName = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("86"))
	styleScore    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220"))
	styleMeta     = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	styleSummary  = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
)

// RenderTerminalList formats repositories for terminal output using Lipgloss.
func RenderTerminalList(repos []store.Repo) string {
	if len(repos) == 0 {
		return styleMeta.Render("Henüz eşleşen aday yok. 'prestar scan' ile tarama başlatabilirsiniz.") + "\n"
	}

	var b strings.Builder
	b.WriteString(styleHeader.Render(fmt.Sprintf("prestar — %d Aday Listeleniyor", len(repos))))
	b.WriteString("\n\n")

	for i, r := range repos {
		bookmark := ""
		if r.Status == store.StatusBookmarked {
			bookmark = " ★"
		}
		scoreBadge := fmt.Sprintf("[%d/10]", r.LLMScore)
		if r.ScoredAt == nil {
			scoreBadge = "[no-llm]"
		}

		line := fmt.Sprintf("%2d. %s %s%s", i+1, styleScore.Render(scoreBadge), styleRepoName.Render(r.FullName), bookmark)
		b.WriteString(line + "\n")

		lang := r.Language
		if lang == "" {
			lang = "-"
		}
		lic := r.LicenseSPDX
		if lic == "" {
			lic = "-"
		}
		meta := fmt.Sprintf("    ★ %d (+%.1f/gün) · %s · %s · radar:%s", r.Stars, r.VelocityPerDay, lang, lic, r.RadarName)
		if r.GoodFirstIssues > 0 {
			meta += fmt.Sprintf(" · gfi:%d", r.GoodFirstIssues)
		}
		b.WriteString(styleMeta.Render(meta) + "\n")

		summary := r.LLMSummary
		if summary == "" {
			summary = r.Description
		}
		if summary != "" {
			b.WriteString("    " + styleSummary.Render(summary) + "\n")
		}
		b.WriteString("    " + styleMeta.Render(r.URL) + "\n\n")
	}
	return b.String()
}

// RenderMarkdown formats repositories as a clean Markdown digest.
func RenderMarkdown(repos []store.Repo, opts MarkdownOptions) string {
	genAt := opts.GeneratedAt.UTC()
	if genAt.IsZero() {
		genAt = time.Now().UTC()
	}
	title := strings.TrimSpace(opts.Title)
	if title == "" {
		title = "prestar — Açık Kaynak Radar Özeti"
	}

	var b strings.Builder
	b.WriteString("# " + title + "\n\n")
	if opts.SinceLabel != "" {
		b.WriteString(fmt.Sprintf("> Oluşturulma: %s · Aralık: `%s` · Toplam Aday: **%d**\n\n", genAt.Format("2006-01-02 15:04 UTC"), opts.SinceLabel, len(repos)))
	} else {
		b.WriteString(fmt.Sprintf("> Oluşturulma: %s · Toplam Aday: **%d**\n\n", genAt.Format("2006-01-02 15:04 UTC"), len(repos)))
	}

	if len(repos) == 0 {
		b.WriteString("_Bu kriterlere uyan yeni aday bulunamadı._\n")
		return b.String()
	}

	for i, r := range repos {
		scoreText := fmt.Sprintf("%d/10", r.LLMScore)
		if r.ScoredAt == nil {
			scoreText = "no-llm"
		}
		b.WriteString(fmt.Sprintf("## %d. [%s](%s) (`%s` · ★ %d · `+%.1f/gün`)\n\n", i+1, r.FullName, r.URL, scoreText, r.Stars, r.VelocityPerDay))

		var badges []string
		if r.Language != "" {
			badges = append(badges, "Dil: **"+r.Language+"**")
		}
		if r.LicenseSPDX != "" {
			badges = append(badges, "Lisans: `"+r.LicenseSPDX+"`")
		}
		if r.HasCI {
			badges = append(badges, "CI: Var")
		}
		if r.GoodFirstIssues > 0 {
			badges = append(badges, fmt.Sprintf("Good First Issue: **%d**", r.GoodFirstIssues))
		}
		badges = append(badges, "Radar: `"+r.RadarName+"`")
		b.WriteString("- " + strings.Join(badges, " · ") + "\n")

		if r.LLMSummary != "" {
			b.WriteString("- **Özet:** " + r.LLMSummary + "\n")
		} else if r.Description != "" {
			b.WriteString("- **Açıklama:** " + r.Description + "\n")
		}
		if r.LLMWhyNotable != "" {
			b.WriteString("- **Neden Önemli:** " + r.LLMWhyNotable + "\n")
		}
		if len(r.LLMTags) > 0 {
			quoted := make([]string, 0, len(r.LLMTags))
			for _, t := range r.LLMTags {
				if t != "" {
					quoted = append(quoted, "`"+t+"`")
				}
			}
			if len(quoted) > 0 {
				b.WriteString("- **Etiketler:** " + strings.Join(quoted, " ") + "\n")
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

// RenderJSON serializes repositories as pretty-printed JSON (returning [] when empty).
func RenderJSON(repos []store.Repo) ([]byte, error) {
	if repos == nil {
		repos = []store.Repo{}
	}
	return json.MarshalIndent(repos, "", "  ")
}

// ParseSinceDuration parses human durations like "7d", "2w", or standard Go durations ("24h").
func ParseSinceDuration(s string) (time.Duration, error) {
	v := strings.ToLower(strings.TrimSpace(s))
	if v == "" {
		return 7 * 24 * time.Hour, nil
	}
	if strings.HasSuffix(v, "d") {
		n, err := strconv.Atoi(strings.TrimSuffix(v, "d"))
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("geçersiz gün süresi: %q", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	if strings.HasSuffix(v, "w") {
		n, err := strconv.Atoi(strings.TrimSuffix(v, "w"))
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("geçersiz hafta süresi: %q", s)
		}
		return time.Duration(n) * 7 * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("geçersiz süre: %q", s)
	}
	return d, nil
}
