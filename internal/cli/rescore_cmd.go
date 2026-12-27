package cli

import (
	"context"
	"fmt"
	"sort"

	"github.com/makesikann/prestar/internal/github"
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
		Short: "Kayıtlı repoları güncel acımasız rubrik ve 3D fallback zinciriyle yeniden puanlar",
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

			rep, err := scanner.Rescore(context.Background(), cfg, st, ghClient, scorer, scanner.RescoreOptions{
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

			fmt.Printf("\nRescore tamamlandı (%s):\n", rep.Duration.Round(10000000))
			fmt.Printf("  Seçilen: %d | Yeniden Puanlanan: %d | Nitelikli (>=%d): %d | Çöp (is_noise): %d | Hata: %d\n",
				rep.TotalSelected, rep.Rescored, cfg.Defaults.MinScore, rep.Qualified, rep.NoiseCount, rep.Errors)
			fbInfo := ""
			if rep.FallbackSummary != "" {
				fbInfo = " [" + rep.FallbackSummary + "]"
			}
			fmt.Printf("  Harcanan LLM İsteği (RPD): %d%s | GitHub'dan Tamamlanan README: %d\n",
				rep.LLMRequests, fbInfo, rep.ReadmesFetched)

			if len(rep.ScoreHistogram) > 0 {
				var scores []int
				for sc := range rep.ScoreHistogram {
					scores = append(scores, sc)
				}
				sort.Sort(sort.Reverse(sort.IntSlice(scores)))
				fmt.Print("  Yeni Puan Dağılımı: ")
				for i, sc := range scores {
					if i > 0 {
						fmt.Print(" · ")
					}
					fmt.Printf("[%d/10]: %d repo", sc, rep.ScoreHistogram[sc])
				}
				fmt.Println()
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&radarName, "radar", "", "Sadece belirtilen radarın kayıtlarını yeniden puanla")
	cmd.Flags().IntVar(&limit, "limit", 0, "Maksimum yeniden puanlanacak repo sayısı (0 = tümü, en hızlı büyüyenler önce)")
	cmd.Flags().BoolVar(&includeDismissed, "include-dismissed", false, "Gizlenmiş (dismissed) kayıtları da dahil et")
	cmd.Flags().BoolVarP(&unscoredOnly, "unscored-only", "u", false, "Sadece puansız ([--] / no-llm) kalan kayıtları puanla")
	return cmd
}
