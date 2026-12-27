package cli

import (
	"context"
	"fmt"

	"github.com/makesikann/prestar/internal/digest"
	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/llm"
	"github.com/makesikann/prestar/internal/scanner"
	"github.com/spf13/cobra"
)

func newScanCmd() *cobra.Command {
	var noLLM bool

	cmd := &cobra.Command{
		Use:   "scan [radar]",
		Short: "Aktif radarları (veya belirtilen radarı) tarar ve yeni adayları puanlar",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, st, err := loadRuntime()
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()

			radarName := ""
			if len(args) == 1 {
				radarName = args[0]
			}

			ghClient := github.NewClient(cfg.EffectiveGitHubToken())
			scorer, autoNoLLM, err := llm.NewScorerOrNoop(cfg, noLLM)
			if err != nil {
				return err
			}
			if autoNoLLM {
				fmt.Println("Not: LLM API anahtarı ayarlı değil — Katı Sinyal & İvme Modu (--no-llm) ile taranıyor (sonradan 'prestar config' ile LLM ekleyebilirsiniz).")
			}

			rep, err := scanner.Run(context.Background(), cfg, st, ghClient, scorer, scanner.ScanOptions{
				RadarName: radarName,
				NoLLM:     noLLM || autoNoLLM,
				OnProgress: func(msg string) {
					fmt.Println(msg)
				},
			})
			if err != nil {
				return err
			}

			for _, rr := range rep.Radars {
				budgetNote := ""
				if rr.SkippedByBudget > 0 {
					budgetNote += fmt.Sprintf(" | RPD-Ertelenen: %d", rr.SkippedByBudget)
				}
				if rr.SavedUnscored > 0 {
					budgetNote += fmt.Sprintf(" | Puansız-Korunan: %d", rr.SavedUnscored)
				}
				fmt.Printf("\n[%s] Çekilen: %d | Geçen: %d | Güncellenen: %d | Puanlanan: %d | Nitelikli: %d | Çöp: %d | Hata: %d%s (API Kalan: %d)",
					rr.RadarName, rr.Fetched, rr.Filter.Passed, rr.UpdatedKnown, rr.NewlyScored, rr.Qualified, rr.NoiseCount, rr.ScoreErrors, budgetNote, rr.RateLimit.Remaining)
			}
			fbInfo := ""
			if rep.FallbackSummary != "" {
				fbInfo = " [" + rep.FallbackSummary + "]"
			}
			fmt.Printf("\n\nTarama %s içinde tamamlandı (Harcanan LLM İsteği / RPD: %d%s).\n", rep.Duration.Round(10000000), rep.LLMRequests, fbInfo)
			if rep.SavedUnscored > 0 {
				fmt.Printf("Not: Tüm LLM zinciri tükendiği için %d yeni aday veri kaybı olmaması adına puansız ([--]) kaydedildi. Sonra 'prestar rescore --unscored-only' çalıştırabilirsiniz.\n", rep.SavedUnscored)
			}
			fmt.Println()
			if len(rep.NewQualified) > 0 {
				fmt.Print(digest.RenderTerminalList(rep.NewQualified))
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&noLLM, "no-llm", false, "LLM puanlaması olmadan sadece katı GitHub filtreleriyle tara")
	return cmd
}
