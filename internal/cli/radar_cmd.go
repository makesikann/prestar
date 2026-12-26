package cli

import (
	"fmt"
	"sort"
	"strings"

	"github.com/makesikann/prestar/internal/config"
	"github.com/spf13/cobra"
)

func newRadarCmd() *cobra.Command {
	radarCmd := &cobra.Command{
		Use:   "radar",
		Short: "Radar profillerini listeler, ekler veya açıp kapatır",
	}

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "Tanımlı radar profillerini listeler",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			names := make([]string, 0, len(cfg.Radars))
			for name := range cfg.Radars {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				r := cfg.Radars[name]
				state := "kapalı"
				if r.Enabled {
					state = "aktif"
				}
				fmt.Printf("- %-16s [%s] stars:%s pushed:%dd — %s\n", name, state, r.Stars, r.PushedWithinDays, r.Description)
			}
			return nil
		},
	}

	var presetName string
	addCmd := &cobra.Command{
		Use:   "add <name>",
		Short: "Hazır bir şablondan veya varsayılanlardan yeni radar ekler",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := strings.TrimSpace(args[0])
			cfg, cfgPath, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			if _, exists := cfg.Radars[name]; exists {
				return fmt.Errorf("radar %q zaten mevcut", name)
			}

			presets := config.Presets()
			key := presetName
			if key == "" {
				key = name
			}
			r, ok := presets[key]
			if !ok {
				r = config.RadarConfig{
					Enabled:          true,
					Description:      "Özel radar: " + name,
					Keywords:         []string{"cli"},
					Languages:        []string{"Go"},
					Stars:            "5..250",
					PushedWithinDays: 14,
					BatchSize:        50,
				}
			} else {
				r.Enabled = true
			}
			cfg.Radars[name] = r
			if err := config.Save(cfgPath, cfg); err != nil {
				return err
			}
			fmt.Printf("Radar eklendi: %s (%s)\n", name, cfgPath)
			return nil
		},
	}
	addCmd.Flags().StringVar(&presetName, "preset", "", "Kopyalanacak hazır şablon adı")

	enableCmd := &cobra.Command{
		Use:   "enable <name>",
		Short: "Bir radar profilini aktifleştirir",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return toggleRadar(args[0], true)
		},
	}

	disableCmd := &cobra.Command{
		Use:   "disable <name>",
		Short: "Bir radar profilini devre dışı bırakır",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return toggleRadar(args[0], false)
		},
	}

	var replaceLegacy bool
	syncCmd := &cobra.Command{
		Use:   "sync-presets",
		Short: "6 dengeli v0.2 radar şablonunu mevcut config.toml dosyasına senkronize eder",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, cfgPath, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			added, updated, removed := cfg.SyncPresets(replaceLegacy)
			if err := config.Save(cfgPath, cfg); err != nil {
				return err
			}
			fmt.Printf("Radar şablonları güncellendi (%s): +%d eklendi, ~%d yenilendi, -%d eski şablon kaldırıldı.\n",
				cfgPath, len(added), len(updated), len(removed))
			return nil
		},
	}
	syncCmd.Flags().BoolVar(&replaceLegacy, "replace", false, "Mevcut preset'leri güncel varsayılanlarla ez ve eski v0.1 şablonlarını kaldır")

	radarCmd.AddCommand(listCmd, addCmd, enableCmd, disableCmd, syncCmd)
	return radarCmd
}

func toggleRadar(name string, enabled bool) error {
	cfg, cfgPath, _, err := config.Load(flagConfigPath)
	if err != nil {
		return err
	}
	r, ok := cfg.Radars[name]
	if !ok {
		return fmt.Errorf("bilinmeyen radar: %q", name)
	}
	r.Enabled = enabled
	cfg.Radars[name] = r
	if err := config.Save(cfgPath, cfg); err != nil {
		return err
	}
	fmt.Printf("Radar %q -> enabled=%v\n", name, enabled)
	return nil
}
