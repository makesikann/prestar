package cli

import (
	"fmt"
	"os"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/store"
	"github.com/makesikann/prestar/internal/tui"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
)

var (
	flagConfigPath string
	appVersion     = "dev"
)

// SetVersion derleme sırasında enjekte edilen CLI sürüm metnini ayarlar.
func SetVersion(v string) {
	if v != "" {
		appVersion = v
	}
}

func isInteractiveTTY() bool {
	return isatty.IsTerminal(os.Stdin.Fd()) && isatty.IsTerminal(os.Stdout.Fd())
}

func loadRuntime() (*config.Config, string, *store.Store, error) {
	cfg, cfgPath, _, err := config.Load(flagConfigPath)
	if err != nil {
		return nil, cfgPath, nil, err
	}
	dbPath, err := cfg.EffectiveDBPath()
	if err != nil {
		return nil, cfgPath, nil, err
	}
	st, err := store.Open(dbPath)
	if err != nil {
		return nil, cfgPath, nil, err
	}
	return cfg, cfgPath, st, nil
}

// NewRootCmd kök Cobra komutunu ve tüm alt komutları oluşturur.
func NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "prestar",
		Short:         "GitHub erken trend ve açık kaynak radar CLI & TUI aracı",
		Long:          "prestar — Henüz popülerleşmemiş kaliteli GitHub repolarını GraphQL + katı gürültü filtresi + LLM ile yakalayan saf Go aracı.",
		Version:       appVersion,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !isInteractiveTTY() {
				return cmd.Help()
			}
			cfg, cfgPath, st, err := loadRuntime()
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			return tui.RunExploreWithPath(cfgPath, cfg, st)
		},
	}

	root.PersistentFlags().StringVar(&flagConfigPath, "config", "", "Özel config.toml dosya yolu")

	root.AddCommand(
		newInitCmd(),
		newScanCmd(),
		newRescoreCmd(),
		newWatchCmd(),
		newListCmd(),
		newDigestCmd(),
		newRadarCmd(),
		newConfigCmd(),
		newTUICmd(),
		newBookmarkCmd(),
		newDismissCmd(),
	)
	return root
}

// Execute kök CLI komutunu çalıştırır.
func Execute() error {
	return NewRootCmd().Execute()
}

func printErr(err error) {
	fmt.Fprintf(os.Stderr, "Hata: %v\n", err)
}
