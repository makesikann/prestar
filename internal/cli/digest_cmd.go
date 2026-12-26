package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/makesikann/prestar/internal/digest"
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
		Short: "Belirtilen zaman aralığındaki en iyi adayları Markdown veya JSON olarak üretir",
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

			if minScore == 0 {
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
				return fmt.Errorf("desteklenmeyen format %q (md veya json kullanın)", format)
			}

			if outPath != "" {
				if err := os.WriteFile(outPath, content, 0o644); err != nil {
					return fmt.Errorf("dosyaya yazılamadı %q: %w", outPath, err)
				}
				fmt.Printf("Digest kaydedildi: %s (%d aday)\n", outPath, len(repos))
				return nil
			}
			fmt.Println(string(content))
			return nil
		},
	}

	cmd.Flags().StringVar(&sinceStr, "since", "7d", "Zaman aralığı (ör. 7d, 2w, 24h)")
	cmd.Flags().StringVar(&format, "format", "md", "Çıktı formatı: md | json")
	cmd.Flags().StringVarP(&outPath, "output", "o", "", "Çıktı dosya yolu (boşsa stdout)")
	cmd.Flags().StringVar(&radarName, "radar", "", "Radar adına göre filtrele")
	cmd.Flags().IntVar(&minScore, "min-score", 0, "Minimum LLM puanı")
	cmd.Flags().IntVar(&limit, "limit", 20, "Maksimum aday sayısı")
	cmd.Flags().StringVar(&status, "status", "all", "Durum filtresi: new | bookmarked | all")
	return cmd
}
