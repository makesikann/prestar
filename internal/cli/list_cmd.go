package cli

import (
	"context"
	"fmt"

	"github.com/makesikann/prestar/internal/digest"
	"github.com/makesikann/prestar/internal/i18n"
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
		Short: i18n.T("Filter and list candidate repositories from the database", "Veritabanındaki aday repoları filtreleyip listeler"),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, st, err := loadRuntime()
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()

			if !cmd.Flags().Changed("min-score") {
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

	cmd.Flags().StringVar(&radarName, "radar", "", i18n.T("Filter by radar name", "Radar adına göre filtrele"))
	cmd.Flags().StringVar(&status, "status", "all", i18n.T("Status filter: new | seen | bookmarked | dismissed | all", "Durum filtresi: new | seen | bookmarked | dismissed | all"))
	cmd.Flags().IntVar(&minScore, "min-score", 0, i18n.T("Minimum LLM score (defaults to config value)", "Minimum LLM puanı (varsayılan config'den okunur)"))
	cmd.Flags().StringVar(&sortBy, "sort", store.SortByBalanced, i18n.T("Sort order: balanced | rank | score | velocity | stars | recent", "Sıralama: balanced | rank | score | velocity | stars | recent"))
	cmd.Flags().IntVar(&limit, "limit", 25, i18n.T("Maximum number of results", "Maksimum sonuç sayısı"))
	cmd.Flags().BoolVar(&asJSON, "json", false, i18n.T("Output in JSON format", "JSON formatında çıktı ver"))
	return cmd
}
