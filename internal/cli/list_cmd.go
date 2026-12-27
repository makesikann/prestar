package cli

import (
	"context"
	"fmt"

	"github.com/makesikann/prestar/internal/digest"
	"github.com/makesikann/prestar/internal/store"
	"github.com/spf13/cobra"
)

func newListCmd() *cobra.Command {
	var radarName string
	var status string
	var minScore int
	var sortBy string
	var limit int
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "Veritabanındaki aday repoları filtreleyip listeler",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, st, err := loadRuntime()
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()

			if minScore == 0 {
				minScore = cfg.Defaults.MinScore
			}
			repos, err := st.ListRepos(context.Background(), store.ListFilter{
				RadarName: radarName,
				Status:    status,
				MinScore:  minScore,
				SortBy:    sortBy,
				Limit:     limit,
			})
			if err != nil {
				return err
			}

			if asJSON {
				b, err := digest.RenderJSON(repos)
				if err != nil {
					return err
				}
				fmt.Println(string(b))
				return nil
			}
			fmt.Print(digest.RenderTerminalList(repos))
			return nil
		},
	}

	cmd.Flags().StringVar(&radarName, "radar", "", "Radar adına göre filtrele")
	cmd.Flags().StringVar(&status, "status", "all", "Durum filtresi: new | seen | bookmarked | dismissed | all")
	cmd.Flags().IntVar(&minScore, "min-score", 0, "Minimum LLM puanı (varsayılan config'den okunur)")
	cmd.Flags().StringVar(&sortBy, "sort", store.SortByBalanced, "Sıralama: balanced | rank | score | velocity | stars | recent")
	cmd.Flags().IntVar(&limit, "limit", 25, "Maksimum sonuç sayısı")
	cmd.Flags().BoolVar(&asJSON, "json", false, "JSON formatında çıktı ver")
	return cmd
}
