package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/makesikann/prestar/internal/digest"
	"github.com/makesikann/prestar/internal/i18n"
	"github.com/makesikann/prestar/internal/store"
	"github.com/spf13/cobra"
)

func newDigestCmd() *cobra.Command {
	var sinceStr string
	var format string
	var outPath string
	var radarName string
	var minScore int
	var limit int
	var status string

	cmd := &cobra.Command{
		Use:   "digest",
		Short: i18n.T("Generate top candidates from a time window as Markdown or JSON", "Belirtilen zaman aralığındaki en iyi adayları Markdown veya JSON olarak üretir"),
		RunE: func(cmd *cobra.Command, args []string) error {
			dur, err := digest.ParseSinceDuration(sinceStr)
			if err != nil {
				return err
			}
			cfg, _, st, err := loadRuntime()
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()

			if !cmd.Flags().Changed("min-score") {
				minScore = cfg.Defaults.MinScore
			}
			sinceTime := time.Now().UTC().Add(-dur)
			repos, err := st.ListRepos(context.Background(), store.ListFilter{
				RadarName: radarName,
				Status:    status,
				MinScore:  minScore,
				Since:     &sinceTime,
				SortBy:    store.SortByBalanced,
				Limit:     limit,
			})
			if err != nil {
				return err
			}

			var content []byte
			switch strings.ToLower(strings.TrimSpace(format)) {
			case "json":
				content, err = digest.RenderJSON(repos)
				if err != nil {
					return err
				}
			case "md", "markdown":
				md := digest.RenderMarkdown(repos, digest.MarkdownOptions{
					SinceLabel:  sinceStr,
					GeneratedAt: time.Now().UTC(),
				})
				content = []byte(md)
			default:
				return fmt.Errorf(i18n.T("unsupported format %q (use md or json)", "desteklenmeyen format %q (md veya json kullanın)"), format)
			}

			if outPath != "" {
				if err := os.WriteFile(outPath, content, 0o644); err != nil {
					return fmt.Errorf(i18n.T("failed to write file %q: %w", "dosyaya yazılamadı %q: %w"), outPath, err)
				}
				fmt.Printf(i18n.T("Digest saved: %s (%d candidates)\n", "Digest kaydedildi: %s (%d aday)\n"), outPath, len(repos))
				return nil
			}
			fmt.Println(string(content))
			return nil
		},
	}

	cmd.Flags().StringVar(&sinceStr, "since", "7d", i18n.T("Time window (e.g. 7d, 2w, 24h)", "Zaman aralığı (ör. 7d, 2w, 24h)"))
	cmd.Flags().StringVar(&format, "format", "md", i18n.T("Output format: md | json", "Çıktı formatı: md | json"))
	cmd.Flags().StringVarP(&outPath, "output", "o", "", i18n.T("Output file path (stdout if empty)", "Çıktı dosya yolu (boşsa stdout)"))
	cmd.Flags().StringVar(&radarName, "radar", "", i18n.T("Filter by radar name", "Radar adına göre filtrele"))
	cmd.Flags().IntVar(&minScore, "min-score", 0, i18n.T("Minimum LLM score", "Minimum LLM puanı"))
	cmd.Flags().IntVar(&limit, "limit", 20, i18n.T("Maximum number of candidates", "Maksimum aday sayısı"))
	cmd.Flags().StringVar(&status, "status", "all", i18n.T("Status filter: new | bookmarked | all", "Durum filtresi: new | bookmarked | all"))
	return cmd
}
