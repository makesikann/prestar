package digest

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/makesikann/prestar/internal/i18n"
	"github.com/makesikann/prestar/internal/store"
)

// MarkdownOptions Markdown özet üretimini yapılandırır.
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

// RenderTerminalList depoları Lipgloss kullanarak terminal çıktısı için biçimlendirir.
func RenderTerminalList(repos []store.Repo) string {
	if len(repos) == 0 {
		return styleMeta.Render(i18n.T("No matching candidates yet. Run 'prestar scan' to start scanning.", "Henüz eşleşen aday yok. 'prestar scan' ile tarama başlatabilirsiniz.")) + "\n"
	}

	var b strings.Builder
	b.WriteString(styleHeader.Render(fmt.Sprintf(i18n.T("prestar — Showing %d Candidates", "prestar — %d Aday Listeleniyor"), len(repos))))
	b.WriteString("\n\n")

	for i, r := range repos {
		bookmark := ""
		if r.Status == store.StatusBookmarked {
			bookmark = " ★"
		}
		scoreBadge := fmt.Sprintf("[%d/10]", r.LLMScore)
		if r.ScoredAt == nil {
			scoreBadge = "[signal]"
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
		dayUnit := i18n.T("d", "gün")
		meta := fmt.Sprintf("    ★ %d (+%.1f/%s) · %s · %s · radar:%s", r.Stars, r.VelocityPerDay, dayUnit, lang, lic, r.RadarName)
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

// RenderMarkdown depoları temiz bir Markdown özeti olarak biçimlendirir.
func RenderMarkdown(repos []store.Repo, opts MarkdownOptions) string {
	genAt := opts.GeneratedAt.UTC()
	if genAt.IsZero() {
		genAt = time.Now().UTC()
	}
	title := strings.TrimSpace(opts.Title)
	if title == "" {
		title = i18n.T("prestar — Open-Source Radar Digest", "prestar — Açık Kaynak Radar Özeti")
	}

	var b strings.Builder
	b.WriteString("# " + title + "\n\n")
	if opts.SinceLabel != "" {
		b.WriteString(fmt.Sprintf(i18n.T(
			"> Generated: %s · Range: `%s` · Total Candidates: **%d**\n\n",
			"> Oluşturulma: %s · Aralık: `%s` · Toplam Aday: **%d**\n\n",
		), genAt.Format("2006-01-02 15:04 UTC"), opts.SinceLabel, len(repos)))
	} else {
		b.WriteString(fmt.Sprintf(i18n.T(
			"> Generated: %s · Total Candidates: **%d**\n\n",
			"> Oluşturulma: %s · Toplam Aday: **%d**\n\n",
		), genAt.Format("2006-01-02 15:04 UTC"), len(repos)))
	}

	if len(repos) == 0 {
		b.WriteString(i18n.T("_No new candidates matched these criteria._\n", "_Bu kriterlere uyan yeni aday bulunamadı._\n"))
		return b.String()
	}

	dayUnit := i18n.T("d", "gün")
	for i, r := range repos {
		scoreText := fmt.Sprintf("%d/10", r.LLMScore)
		if r.ScoredAt == nil {
			scoreText = "signal"
		}
		b.WriteString(fmt.Sprintf("## %d. [%s](%s) (`%s` · ★ %d · `+%.1f/%s`)\n\n", i+1, r.FullName, r.URL, scoreText, r.Stars, r.VelocityPerDay, dayUnit))

		var badges []string
		if r.Language != "" {
			badges = append(badges, i18n.T("Lang: **", "Dil: **")+r.Language+"**")
		}
		if r.LicenseSPDX != "" {
			badges = append(badges, i18n.T("License: `", "Lisans: `")+r.LicenseSPDX+"`")
		}
		if r.HasCI {
			badges = append(badges, i18n.T("CI: Yes", "CI: Var"))
		}
		if r.GoodFirstIssues > 0 {
			badges = append(badges, fmt.Sprintf("Good First Issue: **%d**", r.GoodFirstIssues))
		}
		badges = append(badges, "Radar: `"+r.RadarName+"`")
		b.WriteString("- " + strings.Join(badges, " · ") + "\n")

		if r.LLMSummary != "" {
			b.WriteString(i18n.T("- **Summary:** ", "- **Özet:** ") + r.LLMSummary + "\n")
		} else if r.Description != "" {
			b.WriteString(i18n.T("- **Description:** ", "- **Açıklama:** ") + r.Description + "\n")
		}
		if r.LLMWhyNotable != "" {
			b.WriteString(i18n.T("- **Why Notable:** ", "- **Neden Önemli:** ") + r.LLMWhyNotable + "\n")
		}
		if len(r.LLMTags) > 0 {
			quoted := make([]string, 0, len(r.LLMTags))
			for _, t := range r.LLMTags {
				if t != "" {
					quoted = append(quoted, "`"+t+"`")
				}
			}
			if len(quoted) > 0 {
				b.WriteString(i18n.T("- **Tags:** ", "- **Etiketler:** ") + strings.Join(quoted, " ") + "\n")
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

// RenderJSON depoları okunaklı JSON olarak serileştirir (boşsa [] döndürür).
func RenderJSON(repos []store.Repo) ([]byte, error) {
	if repos == nil {
		repos = []store.Repo{}
	}
	return json.MarshalIndent(repos, "", "  ")
}

// ParseSinceDuration "7d", "2w" gibi insan tarafından okunabilir süreleri veya standart Go sürelerini ("24h") ayrıştırır.
func ParseSinceDuration(s string) (time.Duration, error) {
	v := strings.ToLower(strings.TrimSpace(s))
	if v == "" {
		return 7 * 24 * time.Hour, nil
	}
	if strings.HasSuffix(v, "d") {
		n, err := strconv.Atoi(strings.TrimSuffix(v, "d"))
		if err != nil || n <= 0 {
			return 0, fmt.Errorf(i18n.T("invalid day duration: %q", "geçersiz gün süresi: %q"), s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	if strings.HasSuffix(v, "w") {
		n, err := strconv.Atoi(strings.TrimSuffix(v, "w"))
		if err != nil || n <= 0 {
			return 0, fmt.Errorf(i18n.T("invalid week duration: %q", "geçersiz hafta süresi: %q"), s)
		}
		return time.Duration(n) * 7 * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf(i18n.T("invalid duration: %q", "geçersiz süre: %q"), s)
	}
	return d, nil
}
