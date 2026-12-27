package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/llm"
	"github.com/makesikann/prestar/internal/tui"
	"github.com/spf13/cobra"
)

func newConfigCmd() *cobra.Command {
	showRunner := func(cmd *cobra.Command, args []string) error {
		cfg, cfgPath, exists, err := config.Load(flagConfigPath)
		if err != nil {
			return err
		}
		dbPath, _ := cfg.EffectiveDBPath()
		status := "varsayılan (dosya henüz yok)"
		if exists {
			status = cfgPath
		}
		chain := cfg.BuildFallbackChain()
		fbText := "(yok)"
		if visFB := cfg.VisibleFallbackProviders(); len(visFB) > 0 {
			fbText = strings.Join(visFB, " -> ")
		}
		fmt.Printf("Config dosyası   : %s\n", status)
		fmt.Printf("Veritabanı       : %s\n", dbPath)
		fmt.Printf("Dil              : %s\n", cfg.Language)
		fmt.Printf("GitHub Token     : %s\n", config.MaskSecret(cfg.EffectiveGitHubToken()))
		fmt.Printf("LLM Sağlayıcı    : %s (yedekler: %s)\n", cfg.LLM.Provider, fbText)
		fmt.Printf("Birincil Model   : %s\n", llm.ResolveModel(cfg.LLM.Provider, cfg.LLM.Model))
		fmt.Printf("Fallback Matrisi : %d aktif adım ('prestar config chain' ile görüntüleyin)\n", len(chain))
		fmt.Printf("LLM Batch Size   : %d repo/istek (RPD tasarrufu)\n", cfg.LLM.BatchSize)
		fmt.Printf("Max Repo/Scan    : %d\n", cfg.LLM.MaxReposPerScan)
		fmt.Printf("Concurrency/Delay: %d worker / %dms\n", cfg.LLM.Concurrency, cfg.LLM.RequestDelayMs)
		fmt.Printf("Sıfır Kayıp [--] : %v\n", cfg.LLM.SaveUnscoredOnFailure)
		fmt.Printf("Min Score        : %d\n", cfg.Defaults.MinScore)
		fmt.Printf("Katı Lisans/CI   : lisans=%v, ci_or_release=%v\n", cfg.Defaults.RequireLicense, cfg.Defaults.RequireCIOrRelease)
		fmt.Printf("Kayıtlı Radarlar : %d\n", len(cfg.Radars))
		return nil
	}

	openSettingsTUI := func() error {
		cfg, cfgPath, _, err := config.Load(flagConfigPath)
		if err != nil {
			return err
		}
		return tui.RunSettings(cfgPath, cfg)
	}

	configCmd := &cobra.Command{
		Use:   "config",
		Short: "İnteraktif TUI Ayarlar Stüdyosunu açar veya konfigürasyonu yönetir",
		RunE: func(cmd *cobra.Command, args []string) error {
			if isInteractiveTTY() {
				return openSettingsTUI()
			}
			return showRunner(cmd, args)
		},
	}

	tuiSubCmd := &cobra.Command{
		Use:   "tui",
		Short: "4 sekmeli interaktif TUI Ayarlar & Fallback Stüdyosunu açar",
		RunE: func(cmd *cobra.Command, args []string) error {
			return openSettingsTUI()
		},
	}

	showCmd := &cobra.Command{
		Use:   "show",
		Short: "Aktif konfigürasyonu maskeli anahtarlarla gösterir",
		RunE:  showRunner,
	}

	chainCmd := &cobra.Command{
		Use:   "chain",
		Short: "Aktif 3D (Provider x Model x API Key) kalite öncelikli fallback zincirini listeler",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			if strings.EqualFold(cfg.LLM.Provider, "none") {
				fmt.Println("LLM sağlayıcısı 'none' olarak ayarlı (sadece 0-RPD katı Go filtresi aktif).")
				return nil
			}
			chain := cfg.BuildFallbackChain()
			if len(chain) == 0 {
				fmt.Println("Aktif LLM hedefi bulunamadı. 'prestar config add-key <provider> <key>' veya 'prestar config' ile ekleyin.")
				return nil
			}
			fmt.Printf("Aktif 3D Fallback Matrisi (%d adım — Kalite Öncelikli):\n\n", len(chain))
			for i, t := range chain {
				hint := config.ModelQuotaHint(t.Provider, t.Model)
				fmt.Printf("  %2d. %-10s / %-26s [key#%d: %-12s · %s]  — %s\n",
					i+1, t.Provider, t.Model, t.KeyIndex, t.MaskedKey(), t.KeySource, hint)
			}
			fmt.Printf("\n  Son Halka: Sıfır Veri Kaybı (puansız [--] SQLite kaydı: %v)\n", cfg.LLM.SaveUnscoredOnFailure)
			return nil
		},
	}

	setCmd := &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Bir konfigürasyon ayarını günceller (ör. provider, model, fallback-providers, gemini-models)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, cfgPath, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			key, val := args[0], args[1]
			if err := cfg.SetValue(key, val); err != nil {
				return err
			}
			if key == "provider" {
				cfg.LLM.Model = llm.ResolveModel(cfg.LLM.Provider, cfg.LLM.Model)
			}
			if err := config.Save(cfgPath, cfg); err != nil {
				return err
			}
			fmt.Printf("Güncellendi (%s): %s = %s\n", cfgPath, key, val)
			return nil
		},
	}

	addKeyCmd := &cobra.Command{
		Use:   "add-key <provider> <api-key>",
		Short: "Belirtilen sağlayıcının (gemini|groq|openai|anthropic) anahtar havuzuna yeni API anahtarı ekler",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, cfgPath, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			prov := strings.ToLower(strings.TrimSpace(args[0]))
			added, err := cfg.AddAPIKey(prov, args[1])
			if err != nil {
				return err
			}
			if err := config.Save(cfgPath, cfg); err != nil {
				return err
			}
			total := len(cfg.EffectiveAPIKeys(prov))
			if added {
				fmt.Printf("%s havuzuna yeni API anahtarı eklendi (toplam aktif anahtar: %d).\n", prov, total)
			} else {
				fmt.Printf("Bu anahtar zaten %s havuzunda mevcut (toplam aktif anahtar: %d).\n", prov, total)
			}
			return nil
		},
	}

	clearKeysCmd := &cobra.Command{
		Use:   "clear-keys <provider>",
		Short: "Belirtilen sağlayıcının config.toml içindeki API anahtarlarını temizler",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, cfgPath, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			prov := strings.ToLower(strings.TrimSpace(args[0]))
			if err := cfg.ClearAPIKeys(prov); err != nil {
				return err
			}
			if err := config.Save(cfgPath, cfg); err != nil {
				return err
			}
			fmt.Printf("%s için kayıtlı tüm API anahtarları temizlendi.\n", prov)
			return nil
		},
	}

	var testAll bool
	testCmd := &cobra.Command{
		Use:   "test",
		Short: "GitHub token'ını ve aktif LLM/Fallback hedeflerini canlı API çağrısıyla test eder",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}

			ctx := context.Background()
			fmt.Println("1) GitHub GraphQL API Testi:")
			ghTok := cfg.EffectiveGitHubToken()
			if ghTok == "" {
				fmt.Println("   ✗ GitHub token ayarlanmadı")
			} else {
				login, rem, lat, err := github.NewClient(ghTok).Ping(ctx)
				if err != nil {
					fmt.Printf("   ✗ HATA (%dms): %v\n", lat.Milliseconds(), err)
				} else {
					fmt.Printf("   ✓ BAŞARILI (%dms) — Hesap: @%s · Kalan GraphQL Kota: %d\n", lat.Milliseconds(), login, rem)
				}
			}

			fmt.Println("\n2) LLM & Fallback API Testi:")
			if strings.EqualFold(cfg.LLM.Provider, "none") {
				fmt.Println("   · LLM devre dışı (provider = none)")
				return nil
			}
			chain := cfg.BuildFallbackChain()
			if len(chain) == 0 {
				fmt.Println("   ✗ Aktif LLM hedefi bulunamadı")
				return nil
			}
			targets := chain
			if !testAll && len(targets) > 1 {
				targets = targets[:1]
				fmt.Printf("   (Birincil hedef test ediliyor; tüm %d adımı test etmek için --all ekleyin)\n", len(chain))
			}

			for i, t := range targets {
				pr := llm.ProbeTarget(ctx, t)
				if pr.OK {
					fmt.Printf("   ✓ [%d/%d] %-38s BAŞARILI (%dms · JSON yanıt doğrulandı)\n",
						i+1, len(targets), t.Label()+" ("+t.BaseURL+")", pr.Latency.Milliseconds())
				} else {
					fmt.Printf("   ✗ [%d/%d] %-38s BAŞARISIZ (%dms): %s\n",
						i+1, len(targets), t.Label()+" ("+t.BaseURL+")", pr.Latency.Milliseconds(), pr.Error)
				}
			}
			return nil
		},
	}
	testCmd.Flags().BoolVar(&testAll, "all", false, "Fallback matrisindeki tüm adımları sırayla test et")

	configCmd.AddCommand(tuiSubCmd, showCmd, chainCmd, testCmd, setCmd, addKeyCmd, clearKeysCmd)
	return configCmd
}
