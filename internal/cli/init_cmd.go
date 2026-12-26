package cli

import (
	"fmt"
	"os"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/tui"
	"github.com/spf13/cobra"
)

func newInitCmd() *cobra.Command {
	var yes bool
	var local bool
	var force bool

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Başlangıç config.toml ve radar profillerini oluşturur",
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
				return fmt.Errorf("%q zaten mevcut (üzerine yazmak için --force kullanın)", targetPath)
			}

			baseCfg := config.DefaultConfig()
			if yes || !isInteractiveTTY() {
				if err := config.Save(targetPath, baseCfg); err != nil {
					return err
				}
				fmt.Printf("Konfigürasyon oluşturuldu: %s\n", targetPath)
				return nil
			}

			saved, err := tui.RunInitWizard(targetPath, baseCfg)
			if err != nil {
				return err
			}
			if saved {
				fmt.Printf("Konfigürasyon kaydedildi: %s\n", targetPath)
			} else {
				fmt.Println("Kurulum iptal edildi.")
			}
			return nil
		},
	}

	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Soru sormadan varsayılan config.toml üret")
	cmd.Flags().BoolVar(&local, "local", false, "Çalışma dizininde ./prestar.toml oluştur")
	cmd.Flags().BoolVar(&force, "force", false, "Mevcut config dosyasının üzerine yaz")
	return cmd
}
