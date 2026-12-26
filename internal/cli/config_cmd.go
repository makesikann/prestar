package cli

import (
	"fmt"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/llm"
	"github.com/spf13/cobra"
)

func newConfigCmd() *cobra.Command {
	configCmd := &cobra.Command{
		Use:   "config",
		Short: "Konfigürasyonu görüntüler veya günceller",
	}

	showCmd := &cobra.Command{
		Use:   "show",
		Short: "Aktif konfigürasyonu maskeli anahtarlarla gösterir",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, cfgPath, exists, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			dbPath, _ := cfg.EffectiveDBPath()
			status := "varsayılan (dosya henüz yok)"
			if exists {
				status = cfgPath
			}
			fmt.Printf("Config dosyası : %s\n", status)
			fmt.Printf("Veritabanı     : %s\n", dbPath)
			fmt.Printf("Dil            : %s\n", cfg.Language)
			fmt.Printf("GitHub Token   : %s\n", maskSecret(cfg.EffectiveGitHubToken()))
			fmt.Printf("LLM Sağlayıcı  : %s\n", cfg.LLM.Provider)
			fmt.Printf("LLM Model      : %s\n", llm.ResolveModel(cfg.LLM.Provider, cfg.LLM.Model))
			fmt.Printf("LLM API Key    : %s\n", maskSecret(cfg.EffectiveAPIKey(cfg.LLM.Provider)))
			fmt.Printf("LLM Batch Size : %d repo/istek (RPD tasarrufu)\n", cfg.LLM.BatchSize)
			fmt.Printf("Max Repo/Scan  : %d\n", cfg.LLM.MaxReposPerScan)
			fmt.Printf("İstek Gecikmesi: %dms\n", cfg.LLM.RequestDelayMs)
			fmt.Printf("Min Score      : %d\n", cfg.Defaults.MinScore)
			fmt.Printf("Katı Lisans    : %v\n", cfg.Defaults.RequireLicense)
			fmt.Printf("Katı CI/Rel    : %v\n", cfg.Defaults.RequireCIOrRelease)
			fmt.Printf("Aktif Radarlar : %d\n", len(cfg.Radars))
			return nil
		},
	}

	setCmd := &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Bir konfigürasyon ayarını günceller (ör. provider, model, api-key, min-score)",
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

	configCmd.AddCommand(showCmd, setCmd)
	return configCmd
}

func maskSecret(s string) string {
	if s == "" {
		return "(ayarlanmadı)"
	}
	if len(s) <= 8 {
		return "****"
	}
	return s[:4] + "..." + s[len(s)-4:]
}
