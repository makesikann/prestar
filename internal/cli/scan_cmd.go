package cli

import (
	"context"
	"fmt"
	"os/signal"
	"strings"
	"syscall"

	"github.com/makesikann/prestar/internal/digest"
	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/i18n"
	"github.com/makesikann/prestar/internal/llm"
	"github.com/makesikann/prestar/internal/scanner"
	"github.com/spf13/cobra"
)

func newScanCmd() *cobra.Command {
	var noLLM bool

	cmd := &cobra.Command{
		Use:   "scan [radar]",
		Short: i18n.T("Scan active radars (or the specified radar) and score new candidates", "Aktif radarları (veya belirtilen radarı) tarar ve yeni adayları puanlar"),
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
			if strings.TrimSpace(ghClient.Token) == "" {
				fmt.Println(i18n.T(
					"Anonymous GitHub mode active (no token required · ~10 searches/min). Connect your account ('gh auth login' or GITHUB_TOKEN) anytime for CI/release signals and higher quota.",
					"Anonim GitHub modu aktif (token gerekmez · ~10 arama/dk). CI/release sinyalleri ve daha yüksek kota için dilediğinizde 'gh auth login' veya GITHUB_TOKEN ile hesabınızı bağlayabilirsiniz.",
				))
			}
			scorer, autoNoLLM, err := llm.NewScorerOrNoop(cfg, noLLM)
			if err != nil {
				return err
			}
			if autoNoLLM {
				fmt.Println(i18n.T(
					"Signal & velocity mode active (no API key needed). Optionally run 'prestar config' to add AI summaries and scoring.",
					"Sinyal ve ivme modu aktif (API anahtarı gerekmez). İsterseniz 'prestar config' ile AI özet ve puanlama ekleyebilirsiniz.",
				))
			}

			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()

			rep, err := scanner.Run(ctx, cfg, st, ghClient, scorer, scanner.ScanOptions{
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
					budgetNote += fmt.Sprintf(i18n.T(" | RPD-Deferred: %d", " | RPD-Ertelenen: %d"), rr.SkippedByBudget)
				}
				if rr.SavedUnscored > 0 {
					budgetNote += fmt.Sprintf(i18n.T(" | Saved-Unscored: %d", " | Puansız-Korunan: %d"), rr.SavedUnscored)
				}
				fmt.Printf(i18n.T("\n[%s] Fetched: %d | Passed: %d | Updated: %d | Scored: %d | Qualified: %d | Noise: %d | Errors: %d%s (API Left: %d)", "\n[%s] Çekilen: %d | Geçen: %d | Güncellenen: %d | Puanlanan: %d | Nitelikli: %d | Çöp: %d | Hata: %d%s (API Kalan: %d)"),
					rr.RadarName, rr.Fetched, rr.Filter.Passed, rr.UpdatedKnown, rr.NewlyScored, rr.Qualified, rr.NoiseCount, rr.ScoreErrors, budgetNote, rr.RateLimit.Remaining)
			}
			fbInfo := ""
			if rep.FallbackSummary != "" {
				fbInfo = " [" + rep.FallbackSummary + "]"
			}
			fmt.Printf(i18n.T("\n\nScan completed in %s (LLM Requests / RPD: %d%s).\n", "\n\nTarama %s içinde tamamlandı (Harcanan LLM İsteği / RPD: %d%s).\n"), rep.Duration.Round(10000000), rep.LLMRequests, fbInfo)
			if rep.SavedUnscored > 0 {
				fmt.Printf(i18n.T("Note: %d new candidates were saved unscored ([--]) to prevent data loss. You can run 'prestar rescore --unscored-only' later.\n", "Not: %d yeni aday veri kaybı olmaması adına puansız ([--]) kaydedildi. Sonra 'prestar rescore --unscored-only' çalıştırabilirsiniz.\n"), rep.SavedUnscored)
			}
			if rep.FirstError != "" {
				fmt.Printf(i18n.T("First error: %s\n", "İlk hata: %s\n"), rep.FirstError)
			}
			if rep.DBErrors > 0 {
				fmt.Printf(i18n.T("Database write errors: %d\n", "Veritabanı yazma hatası: %d\n"), rep.DBErrors)
			}
			if rep.QuotaHint != "" {
				fmt.Printf(i18n.T("Note: %s\n", "Not: %s\n"), rep.QuotaHint)
			}
			fmt.Println()
			if len(rep.NewQualified) > 0 {
				fmt.Print(digest.RenderTerminalList(rep.NewQualified))
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&noLLM, "no-llm", false, i18n.T("Scan using only deterministic GitHub signals and star velocity", "Yalnızca deterministik GitHub sinyalleri ve yıldız ivmesiyle tara"))
	return cmd
}
