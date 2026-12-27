package cli

import (
	"context"
	"fmt"
	"os/signal"
	"syscall"
	"time"

	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/llm"
	"github.com/makesikann/prestar/internal/scanner"
	"github.com/spf13/cobra"
)

func newWatchCmd() *cobra.Command {
	var intervalStr string
	var noLLM bool

	cmd := &cobra.Command{
		Use:   "watch [radar]",
		Short: "Belirlenen aralıklarla otomatik radar taraması çalıştırır",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			interval, err := time.ParseDuration(intervalStr)
			if err != nil || interval <= 0 {
				return fmt.Errorf("geçersiz interval %q (ör. 6h, 30m)", intervalStr)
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

			ghClient := github.NewClient(cfg.EffectiveGitHubToken())
			scorer, autoNoLLM, err := llm.NewScorerOrNoop(cfg, noLLM)
			if err != nil {
				return err
			}
			if autoNoLLM {
				fmt.Println("Sinyal ve ivme modu aktif (API anahtarı gerekmez). İsterseniz 'prestar config' ile AI özet ve puanlama ekleyebilirsiniz.")
			}

			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()

			runOnce := func() {
				fmt.Printf("[%s] Tarama başlatılıyor...\n", time.Now().Format("15:04:05"))
				rep, err := scanner.Run(ctx, cfg, st, ghClient, scorer, scanner.ScanOptions{
					RadarName: radarName,
					NoLLM:     noLLM || autoNoLLM,
				})
				if err != nil {
					fmt.Printf("Tarama hatası: %v\n", err)
					return
				}
				fmt.Printf("[%s] Tamamlandı: %d yeni nitelikli aday.\n", time.Now().Format("15:04:05"), len(rep.NewQualified))
			}

			runOnce()
			ticker := time.NewTicker(interval)
			defer ticker.Stop()

			for {
				select {
				case <-ctx.Done():
					fmt.Println("\nWatch modu durduruldu.")
					return nil
				case <-ticker.C:
					runOnce()
				}
			}
		},
	}

	cmd.Flags().StringVar(&intervalStr, "interval", "6h", "Tarama aralığı (ör. 1h, 6h, 30m)")
	cmd.Flags().BoolVar(&noLLM, "no-llm", false, "Yalnızca deterministik GitHub sinyalleri ve yıldız ivmesiyle tara")
	return cmd
}
