package cli

import (
	"context"
	"errors"
	"fmt"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/i18n"
	"github.com/makesikann/prestar/internal/llm"
	"github.com/makesikann/prestar/internal/scanner"
	"github.com/spf13/cobra"
)

func newWatchCmd() *cobra.Command {
	var intervalStr string
	var noLLM bool

	cmd := &cobra.Command{
		Use:   "watch [radar]",
		Short: i18n.T("Run automatic radar scans at a fixed interval", "Belirlenen aralıklarla otomatik radar taraması çalıştırır"),
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			interval, err := time.ParseDuration(intervalStr)
			if err != nil || interval <= 0 {
				return fmt.Errorf(i18n.T("invalid interval %q (e.g. 6h, 30m)", "geçersiz interval %q (ör. 6h, 30m)"), intervalStr)
			}

			cfg, _, st, err := loadRuntime()
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()

			radarName := ""
			if len(args) == 1 {
				radarName = args[0]
			}

			initGH := github.NewClient(cfg.EffectiveGitHubToken())
			if strings.TrimSpace(initGH.Token) == "" {
				return errors.New(i18n.T(
					"GitHub token not found: run 'gh auth login', set GITHUB_TOKEN, or run 'prestar config set github-token <TOKEN>'",
					"GitHub token bulunamadı: 'gh auth login' çalıştırın, GITHUB_TOKEN ayarlayın veya 'prestar config set github-token <TOKEN>' komutunu kullanın",
				))
			}
			if _, autoNoLLM, err := llm.NewScorerOrNoop(cfg, noLLM); err != nil {
				return err
			} else if autoNoLLM {
				fmt.Println(i18n.T(
					"Signal & velocity mode active (no API key needed). Optionally run 'prestar config' to add AI summaries and scoring.",
					"Sinyal ve ivme modu aktif (API anahtarı gerekmez). İsterseniz 'prestar config' ile AI özet ve puanlama ekleyebilirsiniz.",
				))
			}

			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()

			firstRun := true
			runOnce := func() {
				curCfg := cfg
				if !firstRun {
					if reloaded, _, _, err := config.Load(flagConfigPath); err == nil {
						curCfg = reloaded
						i18n.ApplyFromConfig(curCfg.Language)
					} else {
						fmt.Printf(i18n.T("[%s] Config reload error (using previous config): %v\n", "[%s] Config yenileme hatası (önceki config kullanılıyor): %v\n"), time.Now().Format("15:04:05"), err)
					}
				}
				firstRun = false

				curGH := github.NewClient(curCfg.EffectiveGitHubToken())
				if strings.TrimSpace(curGH.Token) == "" {
					fmt.Printf(i18n.T("[%s] Scan skipped: GitHub token not found.\n", "[%s] Tarama atlandı: GitHub token bulunamadı.\n"), time.Now().Format("15:04:05"))
					return
				}
				curScorer, curAutoNoLLM, err := llm.NewScorerOrNoop(curCfg, noLLM)
				if err != nil {
					fmt.Printf(i18n.T("[%s] Scorer init error: %v\n", "[%s] Puanlayıcı başlatma hatası: %v\n"), time.Now().Format("15:04:05"), err)
					return
				}

				fmt.Printf(i18n.T("[%s] Starting scan...\n", "[%s] Tarama başlatılıyor...\n"), time.Now().Format("15:04:05"))
				rep, err := scanner.Run(ctx, curCfg, st, curGH, curScorer, scanner.ScanOptions{
					RadarName: radarName,
					NoLLM:     noLLM || curAutoNoLLM,
				})
				if err != nil {
					fmt.Printf(i18n.T("Scan error: %v\n", "Tarama hatası: %v\n"), err)
					return
				}
				fmt.Printf(i18n.T("[%s] Completed: %d new qualified candidates.\n", "[%s] Tamamlandı: %d yeni nitelikli aday.\n"), time.Now().Format("15:04:05"), len(rep.NewQualified))
				if rep.FirstError != "" {
					fmt.Printf(i18n.T("  First error: %s\n", "  İlk hata: %s\n"), rep.FirstError)
				}
			}

			runOnce()
			ticker := time.NewTicker(interval)
			defer ticker.Stop()

			for {
				select {
				case <-ctx.Done():
					fmt.Println(i18n.T("\nWatch mode stopped.", "\nWatch modu durduruldu."))
					return nil
				case <-ticker.C:
					runOnce()
				}
			}
		},
	}

	cmd.Flags().StringVar(&intervalStr, "interval", "6h", i18n.T("Scan interval (e.g. 1h, 6h, 30m)", "Tarama aralığı (ör. 1h, 6h, 30m)"))
	cmd.Flags().BoolVar(&noLLM, "no-llm", false, i18n.T("Scan using only deterministic GitHub signals and star velocity", "Yalnızca deterministik GitHub sinyalleri ve yıldız ivmesiyle tara"))
	return cmd
}
