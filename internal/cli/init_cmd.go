package cli

import (
	"fmt"
	"os"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/i18n"
	"github.com/makesikann/prestar/internal/tui"
	"github.com/spf13/cobra"
)

func newInitCmd() *cobra.Command {
	var yes bool
	var local bool
	var force bool

	cmd := &cobra.Command{
		Use:   "init",
		Short: i18n.T("Create initial config.toml and radar profiles", "Başlangıç config.toml ve radar profillerini oluşturur"),
		RunE: func(cmd *cobra.Command, args []string) error {
			targetPath := flagConfigPath
			if targetPath == "" {
				if local {
					targetPath = config.LocalConfigName
				} else {
					var err error
					targetPath, err = config.GlobalConfigPath()
					if err != nil {
						return err
					}
				}
			}

			if _, err := os.Stat(targetPath); err == nil && !force {
				return fmt.Errorf(i18n.T("%q already exists (use --force to overwrite)", "%q zaten mevcut (üzerine yazmak için --force kullanın)"), targetPath)
			}

			baseCfg := config.DefaultConfig()
			if yes || !isInteractiveTTY() {
				if err := config.Save(targetPath, baseCfg); err != nil {
					return err
				}
				fmt.Printf(i18n.T("Configuration created: %s\n", "Konfigürasyon oluşturuldu: %s\n"), targetPath)
				return nil
			}

			saved, err := tui.RunInitWizard(targetPath, baseCfg)
			if err != nil {
				return err
			}
			if saved {
				fmt.Printf(i18n.T("Configuration saved: %s\n", "Konfigürasyon kaydedildi: %s\n"), targetPath)
			} else {
				fmt.Println(i18n.T("Setup cancelled.", "Kurulum iptal edildi."))
			}
			return nil
		},
	}

	cmd.Flags().BoolVarP(&yes, "yes", "y", false, i18n.T("Generate default config.toml without prompts", "Soru sormadan varsayılan config.toml üret"))
	cmd.Flags().BoolVar(&local, "local", false, i18n.T("Create ./prestar.toml in the working directory", "Çalışma dizininde ./prestar.toml oluştur"))
	cmd.Flags().BoolVar(&force, "force", false, i18n.T("Overwrite existing config file", "Mevcut config dosyasının üzerine yaz"))
	return cmd
}
