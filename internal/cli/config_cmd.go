package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/i18n"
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
		i18n.ApplyFromConfig(cfg.Language)
		dbPath, _ := cfg.EffectiveDBPath()
		status := i18n.T("default (file not created yet)", "varsayılan (dosya henüz yok)")
		if exists {
			status = cfgPath
		}
		chain := cfg.BuildFallbackChain()
		fbText := i18n.T("(none)", "(yok)")
		if visFB := cfg.VisibleFallbackProviders(); len(visFB) > 0 {
			fbText = strings.Join(visFB, " -> ")
		}
		_, autoNoLLM, _ := llm.NewScorerOrNoop(cfg, false)
		modeLine := fmt.Sprintf(i18n.T("%d active steps (view with 'prestar config chain')", "%d aktif adım ('prestar config chain' ile görüntüleyin)"), len(chain))
		if autoNoLLM || strings.EqualFold(cfg.LLM.Provider, "none") {
			modeLine = i18n.T("signals mode (no API key required)", "signals modu (API anahtarı gerekmez)")
		}
		fmt.Printf(i18n.T("Config file      : %s\n", "Config dosyası   : %s\n"), status)
		fmt.Printf(i18n.T("Database         : %s\n", "Veritabanı       : %s\n"), dbPath)
		fmt.Printf(i18n.T("Language         : %s\n", "Dil              : %s\n"), cfg.Language)
		fmt.Printf("GitHub Token     : %s\n", config.MaskSecret(cfg.EffectiveGitHubToken()))
		fmt.Printf(i18n.T("LLM Provider     : %s (fallbacks: %s)\n", "LLM Sağlayıcı    : %s (yedekler: %s)\n"), cfg.LLM.Provider, fbText)
		fmt.Printf(i18n.T("Primary Model    : %s\n", "Birincil Model   : %s\n"), llm.ResolveModel(cfg.LLM.Provider, cfg.LLM.Model))
		fmt.Printf(i18n.T("Fallback Order   : %s\n", "Yedek Zinciri    : %s\n"), modeLine)
		fmt.Printf(i18n.T("Batch Size       : %d repos/request\n", "Paket Boyutu     : %d repo/istek\n"), cfg.LLM.BatchSize)
		fmt.Printf(i18n.T("Scan Limit       : %d\n", "Tarama Limiti    : %d\n"), cfg.LLM.MaxReposPerScan)
		fmt.Printf(i18n.T("Parallel / Delay : %d / %dms\n", "Eşzamanlı/Bekleme: %d / %dms\n"), cfg.LLM.Concurrency, cfg.LLM.RequestDelayMs)
		fmt.Printf(i18n.T("Save Unscored    : %v\n", "Puansız Kaydet   : %v\n"), cfg.LLM.SaveUnscoredOnFailure)
		fmt.Printf("Min Score        : %d\n", cfg.Defaults.MinScore)
		fmt.Printf(i18n.T("Strict License/CI: license=%v, ci_or_release=%v\n", "Katı Lisans/CI   : lisans=%v, ci_or_release=%v\n"), cfg.Defaults.RequireLicense, cfg.Defaults.RequireCIOrRelease)
		fmt.Printf(i18n.T("Saved Radars     : %d\n", "Kayıtlı Radarlar : %d\n"), len(cfg.Radars))
		return nil
	}

	openSettingsTUI := func() error {
		cfg, cfgPath, _, err := config.Load(flagConfigPath)
		if err != nil {
			return err
		}
		i18n.ApplyFromConfig(cfg.Language)
		return tui.RunSettings(cfgPath, cfg)
	}

	configCmd := &cobra.Command{
		Use:   "config",
		Short: i18n.T("Open interactive Settings or manage configuration", "Ayarları etkileşimli ekranda açar veya yapılandırmayı yönetir"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if isInteractiveTTY() {
				return openSettingsTUI()
			}
			return showRunner(cmd, args)
		},
	}

	tuiSubCmd := &cobra.Command{
		Use:   "tui",
		Short: i18n.T("Open interactive Settings", "Ayarları etkileşimli ekranda açar"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return openSettingsTUI()
		},
	}

	showCmd := &cobra.Command{
		Use:   "show",
		Short: i18n.T("Show active configuration with masked secrets", "Aktif konfigürasyonu maskeli anahtarlarla gösterir"),
		RunE:  showRunner,
	}

	chainCmd := &cobra.Command{
		Use:   "chain",
		Short: i18n.T("Show the active AI fallback order", "Aktif AI yedek sırasını listeler"),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			i18n.ApplyFromConfig(cfg.Language)
			if strings.EqualFold(cfg.LLM.Provider, "none") {
				fmt.Println(i18n.T("AI scoring is off (signals and velocity mode active).", "AI puanlama kapalı (sadece sinyal ve yıldız hızı aktif)."))
				return nil
			}
			chain := cfg.BuildFallbackChain()
			if len(chain) == 0 {
				fmt.Println(i18n.T("No active AI targets found. Add one with 'prestar config add-key <provider> <key>' or 'prestar config'.", "Aktif AI hedefi bulunamadı. 'prestar config add-key <provider> <key>' veya 'prestar config' ile ekleyin."))
				return nil
			}
			fmt.Printf(i18n.T("Active AI fallback order (%d steps):\n\n", "Aktif AI yedek sırası (%d adım):\n\n"), len(chain))
			for i, t := range chain {
				hint := config.ModelQuotaHint(t.Provider, t.Model)
				fmt.Printf("  %2d. %-10s / %-26s [key#%d: %-12s · %s]  — %s\n",
					i+1, t.Provider, t.Model, t.KeyIndex, t.MaskedKey(), t.KeySource, hint)
			}
			fmt.Printf(i18n.T("\n  If all fail: save unscored (%v)\n", "\n  Tümü başarısızsa: puansız kaydet (%v)\n"), cfg.LLM.SaveUnscoredOnFailure)
			return nil
		},
	}

	setCmd := &cobra.Command{
		Use:   "set <key> <value>",
		Short: i18n.T("Update a configuration setting (e.g. provider, model, fallback-providers, gemini-models)", "Bir konfigürasyon ayarını günceller (ör. provider, model, fallback-providers, gemini-models)"),
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, cfgPath, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			i18n.ApplyFromConfig(cfg.Language)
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
			displayVal := val
			switch strings.ToLower(strings.TrimSpace(key)) {
			case "github-token", "github_token",
				"api-key", "gemini-api-key", "gemini_api_key",
				"openai-api-key", "openai_api_key",
				"groq-api-key", "groq_api_key",
				"anthropic-api-key", "anthropic_api_key":
				displayVal = config.MaskSecret(val)
			}
			fmt.Printf(i18n.T("Updated (%s): %s = %s\n", "Güncellendi (%s): %s = %s\n"), cfgPath, key, displayVal)
			return nil
		},
	}

	addKeyCmd := &cobra.Command{
		Use:   "add-key <provider> <api-key>",
		Short: i18n.T("Add an API key to the specified provider pool (gemini|groq|openai|anthropic)", "Belirtilen sağlayıcının (gemini|groq|openai|anthropic) anahtar havuzuna yeni API anahtarı ekler"),
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, cfgPath, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			i18n.ApplyFromConfig(cfg.Language)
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
				fmt.Printf(i18n.T("Added new API key to %s pool (total active keys: %d).\n", "%s havuzuna yeni API anahtarı eklendi (toplam aktif anahtar: %d).\n"), prov, total)
			} else {
				fmt.Printf(i18n.T("This key already exists in the %s pool (total active keys: %d).\n", "Bu anahtar zaten %s havuzunda mevcut (toplam aktif anahtar: %d).\n"), prov, total)
			}
			return nil
		},
	}

	clearKeysCmd := &cobra.Command{
		Use:   "clear-keys <provider>",
		Short: i18n.T("Clear API keys for the specified provider from config.toml", "Belirtilen sağlayıcının config.toml içindeki API anahtarlarını temizler"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, cfgPath, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			i18n.ApplyFromConfig(cfg.Language)
			prov := strings.ToLower(strings.TrimSpace(args[0]))
			if err := cfg.ClearAPIKeys(prov); err != nil {
				return err
			}
			if err := config.Save(cfgPath, cfg); err != nil {
				return err
			}
			fmt.Printf(i18n.T("Cleared all saved API keys for %s.\n", "%s için kayıtlı tüm API anahtarları temizlendi.\n"), prov)
			return nil
		},
	}

	var testAll bool
	testCmd := &cobra.Command{
		Use:   "test",
		Short: i18n.T("Test GitHub token and active LLM/Fallback targets with live API calls", "GitHub token'ını ve aktif LLM/Fallback hedeflerini canlı API çağrısıyla test eder"),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			i18n.ApplyFromConfig(cfg.Language)

			ctx := context.Background()
			fmt.Println(i18n.T("1) GitHub Connection Test:", "1) GitHub Bağlantı Testi:"))
			ghTok := cfg.EffectiveGitHubToken()
			if ghTok == "" {
				fmt.Println(i18n.T("   · GitHub: anonymous mode active (REST · ~10 searches/min) — run 'prestar auth login' for 5,000 req/hr & CI/release signals", "   · GitHub: anonim mod aktif (REST · ~10 arama/dk) — 5.000 istek/saat ve CI/release sinyalleri için 'prestar auth login' çalıştırın"))
			} else {
				login, rem, lat, err := github.NewClient(ghTok).Ping(ctx)
				if err != nil {
					fmt.Printf(i18n.T("   ✗ ERROR (%dms): %v\n", "   ✗ HATA (%dms): %v\n"), lat.Milliseconds(), err)
				} else {
					fmt.Printf(i18n.T("   ✓ OK (%dms) — Account: @%s · Quota Left: %d\n", "   ✓ BAŞARILI (%dms) — Hesap: @%s · Kalan Kota: %d\n"), lat.Milliseconds(), login, rem)
				}
			}

			fmt.Println(i18n.T("\n2) LLM & Fallback API Test:", "\n2) LLM & Fallback API Testi:"))
			if strings.EqualFold(cfg.LLM.Provider, "none") {
				fmt.Println(i18n.T("   · signals mode active (no API key required)", "   · signals modu aktif (API anahtarı gerekmez)"))
				return nil
			}
			scorer, autoNoLLM, _ := llm.NewScorerOrNoop(cfg, false)
			if autoNoLLM {
				fmt.Println(i18n.T("   · signals mode active (no API key configured — add a key anytime in 'prestar config' for AI scoring)", "   · signals modu aktif (API anahtarı yok — AI puanlama için 'prestar config' üzerinden dilediğinizde ekleyebilirsiniz)"))
				return nil
			}
			var chain []config.FallbackTarget
			if fs, ok := scorer.(*llm.FallbackScorer); ok {
				chain = fs.Targets()
			} else {
				chain = cfg.BuildFallbackChain()
			}
			if len(chain) == 0 {
				fmt.Println(i18n.T("   · signals mode active (no active LLM targets)", "   · signals modu aktif (aktif LLM hedefi yok)"))
				return nil
			}
			targets := chain
			if !testAll && len(targets) > 1 {
				targets = targets[:1]
				fmt.Printf(i18n.T("   (Testing primary target; add --all to test all %d steps)\n", "   (Birincil hedef test ediliyor; tüm %d adımı test etmek için --all ekleyin)\n"), len(chain))
			}

			for i, t := range targets {
				pr := llm.ProbeTarget(ctx, t)
				if pr.OK {
					fmt.Printf(i18n.T("   ✓ [%d/%d] %-38s OK (%dms)\n", "   ✓ [%d/%d] %-38s yanıt OK (%dms)\n"),
						i+1, len(targets), t.Label()+" ("+t.BaseURL+")", pr.Latency.Milliseconds())
				} else {
					fmt.Printf(i18n.T("   ✗ [%d/%d] %-38s FAILED (%dms): %s\n", "   ✗ [%d/%d] %-38s BAŞARISIZ (%dms): %s\n"),
						i+1, len(targets), t.Label()+" ("+t.BaseURL+")", pr.Latency.Milliseconds(), pr.Error)
				}
			}
			return nil
		},
	}
	testCmd.Flags().BoolVar(&testAll, "all", false, i18n.T("Test all steps in the fallback matrix sequentially", "Fallback matrisindeki tüm adımları sırayla test et"))

	modelsCmd := &cobra.Command{
		Use:   "models [provider]",
		Short: i18n.T("Discover live available models from a provider's /models endpoint", "Sağlayıcının canlı /models uç noktasından kullanılabilir modelleri listeler"),
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			i18n.ApplyFromConfig(cfg.Language)
			prov := cfg.LLM.Provider
			if len(args) == 1 {
				prov = strings.ToLower(strings.TrimSpace(args[0]))
			}
			models, err := llm.DiscoverModels(context.Background(), cfg, prov)
			if err != nil {
				return err
			}
			if len(models) == 0 {
				fmt.Printf(i18n.T("No models returned by %s.\n", "%s tarafından model döndürülmedi.\n"), prov)
				return nil
			}
			active := cfg.EffectiveModels(prov)
			activeSet := make(map[string]bool, len(active))
			for _, m := range active {
				activeSet[strings.ToLower(m)] = true
			}
			fmt.Printf(i18n.T("Live models for %s (%d):\n", "%s için canlı modeller (%d):\n"), prov, len(models))
			for _, m := range models {
				mark := "  "
				if activeSet[strings.ToLower(m)] {
					mark = "* "
				}
				fmt.Printf("  %s%s\n", mark, m)
			}
			return nil
		},
	}

	configCmd.AddCommand(tuiSubCmd, showCmd, chainCmd, testCmd, modelsCmd, setCmd, addKeyCmd, clearKeysCmd)
	return configCmd
}
