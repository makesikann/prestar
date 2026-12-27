package cli

import (
	"context"
	"fmt"
	"os/signal"
	"sort"
	"syscall"

	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/i18n"
	"github.com/makesikann/prestar/internal/llm"
	"github.com/makesikann/prestar/internal/scanner"
	"github.com/spf13/cobra"
)

func newRescoreCmd() *cobra.Command {
	var radarName string
	var limit int
	var includeDismissed bool
	var unscoredOnly bool

	cmd := &cobra.Command{
		Use:   "rescore",
		Short: i18n.T("Rescore stored repositories using the strict rubric and 3D fallback chain", "Kayıtlı repoları güncel acımasız rubrik ve 3D fallback zinciriyle yeniden puanlar"),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, st, err := loadRuntime()
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()

			scorer, err := llm.NewScorer(cfg, false)
			if err != nil {
				return err
			}
			ghClient := github.NewClient(cfg.EffectiveGitHubToken())

			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()

			rep, err := scanner.Rescore(ctx, cfg, st, ghClient, scorer, scanner.RescoreOptions{
				RadarName:        radarName,
				Limit:            limit,
				IncludeDismissed: includeDismissed,
				OnlyUnscored:     unscoredOnly,
				OnProgress: func(msg string) {
					fmt.Println(msg)
				},
			})
			if err != nil {
				return err
			}

			fmt.Printf(i18n.T("\nRescore completed (%s):\n", "\nRescore tamamlandı (%s):\n"), rep.Duration.Round(10000000))
			fmt.Printf(i18n.T("  Selected: %d | Rescored: %d | Qualified (>=%d): %d | Noise (is_noise): %d | Errors: %d\n", "  Seçilen: %d | Yeniden Puanlanan: %d | Nitelikli (>=%d): %d | Çöp (is_noise): %d | Hata: %d\n"),
				rep.TotalSelected, rep.Rescored, cfg.Defaults.MinScore, rep.Qualified, rep.NoiseCount, rep.Errors)
			fbInfo := ""
			if rep.FallbackSummary != "" {
				fbInfo = " [" + rep.FallbackSummary + "]"
			}
			fmt.Printf(i18n.T("  LLM Requests (RPD): %d%s | READMEs fetched from GitHub: %d\n", "  Harcanan LLM İsteği (RPD): %d%s | GitHub'dan Tamamlanan README: %d\n"),
				rep.LLMRequests, fbInfo, rep.ReadmesFetched)
			if rep.FirstError != "" {
				fmt.Printf(i18n.T("  First error: %s\n", "  İlk hata: %s\n"), rep.FirstError)
			}
			if rep.DBErrors > 0 {
				fmt.Printf(i18n.T("  Database write errors: %d\n", "  Veritabanı yazma hatası: %d\n"), rep.DBErrors)
			}

			if len(rep.ScoreHistogram) > 0 {
				var scores []int
				for sc := range rep.ScoreHistogram {
					scores = append(scores, sc)
				}
				sort.Sort(sort.Reverse(sort.IntSlice(scores)))
				fmt.Print(i18n.T("  New Score Distribution: ", "  Yeni Puan Dağılımı: "))
				for i, sc := range scores {
					if i > 0 {
						fmt.Print(" · ")
					}
					fmt.Printf(i18n.T("[%d/10]: %d repos", "[%d/10]: %d repo"), sc, rep.ScoreHistogram[sc])
				}
				fmt.Println()
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&radarName, "radar", "", i18n.T("Only rescore repositories from the specified radar", "Sadece belirtilen radarın kayıtlarını yeniden puanla"))
	cmd.Flags().IntVar(&limit, "limit", 0, i18n.T("Maximum number of repositories to rescore (0 = all, fastest-growing first)", "Maksimum yeniden puanlanacak repo sayısı (0 = tümü, en hızlı büyüyenler önce)"))
	cmd.Flags().BoolVar(&includeDismissed, "include-dismissed", false, i18n.T("Include dismissed repositories", "Gizlenmiş (dismissed) kayıtları da dahil et"))
	cmd.Flags().BoolVarP(&unscoredOnly, "unscored-only", "u", false, i18n.T("Only score repositories that are unscored ([--] / no-llm)", "Sadece puansız ([--] / no-llm) kalan kayıtları puanla"))
	return cmd
}
