package cli

import (
	"fmt"
	"sort"
	"strings"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/i18n"
	"github.com/spf13/cobra"
)

func newRadarCmd() *cobra.Command {
	radarCmd := &cobra.Command{
		Use:   "radar",
		Short: i18n.T("List, add, or toggle radar profiles", "Radar profillerini listeler, ekler veya açıp kapatır"),
	}

	listCmd := &cobra.Command{
		Use:   "list",
		Short: i18n.T("List configured radar profiles", "Tanımlı radar profillerini listeler"),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			i18n.ApplyFromConfig(cfg.Language)
			names := make([]string, 0, len(cfg.Radars))
			for name := range cfg.Radars {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				r := cfg.Radars[name]
				state := i18n.T("off", "kapalı")
				if r.Enabled {
					state = i18n.T("on", "aktif")
				}
				fmt.Printf("- %-16s [%s] stars:%s pushed:%dd — %s\n", name, state, r.Stars, r.PushedWithinDays, config.PresetDescription(name, r.Description))
			}
			return nil
		},
	}

	var presetName string
	addCmd := &cobra.Command{
		Use:   "add <name>",
		Short: i18n.T("Add a new radar from a preset or defaults", "Hazır bir şablondan veya varsayılanlardan yeni radar ekler"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := strings.TrimSpace(args[0])
			cfg, cfgPath, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			i18n.ApplyFromConfig(cfg.Language)
			if _, exists := cfg.Radars[name]; exists {
				return fmt.Errorf(i18n.T("radar %q already exists", "radar %q zaten mevcut"), name)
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
					Description:      i18n.T("Custom radar: ", "Özel radar: ") + name,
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
			fmt.Printf(i18n.T("Radar added: %s (%s)\n", "Radar eklendi: %s (%s)\n"), name, cfgPath)
			return nil
		},
	}
	addCmd.Flags().StringVar(&presetName, "preset", "", i18n.T("Preset template name to copy from", "Kopyalanacak hazır şablon adı"))

	enableCmd := &cobra.Command{
		Use:   "enable <name>",
		Short: i18n.T("Enable a radar profile", "Bir radar profilini aktifleştirir"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return toggleRadar(args[0], true)
		},
	}

	disableCmd := &cobra.Command{
		Use:   "disable <name>",
		Short: i18n.T("Disable a radar profile", "Bir radar profilini devre dışı bırakır"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return toggleRadar(args[0], false)
		},
	}

	var replaceLegacy bool
	syncCmd := &cobra.Command{
		Use:   "sync-presets",
		Short: i18n.T("Sync the 6 default radar presets into config.toml", "6 varsayılan radar şablonunu config.toml dosyasına senkronize eder"),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, cfgPath, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			i18n.ApplyFromConfig(cfg.Language)
			added, updated, removed := cfg.SyncPresets(replaceLegacy)
			if err := config.Save(cfgPath, cfg); err != nil {
				return err
			}
			fmt.Printf(i18n.T("Radar presets updated (%s): +%d added, ~%d refreshed, -%d legacy removed.\n", "Radar şablonları güncellendi (%s): +%d eklendi, ~%d yenilendi, -%d eski şablon kaldırıldı.\n"),
				cfgPath, len(added), len(updated), len(removed))
			return nil
		},
	}
	syncCmd.Flags().BoolVar(&replaceLegacy, "replace", false, i18n.T("Overwrite existing presets with defaults and remove legacy ones", "Mevcut şablonları varsayılanlarla ez ve eski varsayılanları kaldır"))

	radarCmd.AddCommand(listCmd, addCmd, enableCmd, disableCmd, syncCmd)
	return radarCmd
}

func toggleRadar(name string, enabled bool) error {
	cfg, cfgPath, _, err := config.Load(flagConfigPath)
	if err != nil {
		return err
	}
	i18n.ApplyFromConfig(cfg.Language)
	r, ok := cfg.Radars[name]
	if !ok {
		return fmt.Errorf(i18n.T("unknown radar: %q", "bilinmeyen radar: %q"), name)
	}
	r.Enabled = enabled
	cfg.Radars[name] = r
	if err := config.Save(cfgPath, cfg); err != nil {
		return err
	}
	state := i18n.T("off", "kapalı")
	if enabled {
		state = i18n.T("on", "açık")
	}
	fmt.Printf(i18n.T("Radar %q: %s\n", "Radar %q: %s\n"), name, state)
	return nil
}
