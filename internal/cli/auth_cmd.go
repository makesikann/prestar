package cli

import (
	"context"
	"fmt"
	"os/signal"
	"syscall"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/i18n"
	"github.com/makesikann/prestar/internal/tui"
	"github.com/spf13/cobra"
)

func newAuthCmd() *cobra.Command {
	authCmd := &cobra.Command{
		Use:   "auth",
		Short: i18n.T("Connect or inspect your GitHub account via OAuth Device Flow", "GitHub hesabınızı OAuth Device Flow ile bağlayın veya kontrol edin"),
	}

	loginCmd := &cobra.Command{
		Use:   "login",
		Short: i18n.T("Sign in with GitHub in your browser (read-only read:user scope)", "Tarayıcı üzerinden GitHub ile giriş yapın (salt okunur read:user yetkisi)"),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, cfgPath, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			i18n.ApplyFromConfig(cfg.Language)

			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()

			clientID := github.ResolveOAuthClientID()
			dc, err := github.RequestDeviceCode(ctx, clientID)
			if err != nil {
				return err
			}

			fmt.Printf(i18n.T("\nOpen: %s\n", "\nAçın: %s\n"), dc.VerificationURI)
			fmt.Printf(i18n.T("Enter code: %s\n\n", "Kodu girin: %s\n\n"), dc.UserCode)
			_ = tui.OpenURL(dc.VerificationURI)
			fmt.Println(i18n.T("Waiting for authorization in browser (Ctrl+C to cancel)...", "Tarayıcıda onay bekleniyor (iptal için Ctrl+C)..."))

			token, err := github.PollDeviceToken(ctx, clientID, dc)
			if err != nil {
				return err
			}

			cfg.GitHubToken = token
			if err := config.Save(cfgPath, cfg); err != nil {
				return err
			}

			login, rem, lat, pingErr := github.NewClient(token).Ping(ctx)
			if pingErr == nil {
				fmt.Printf(i18n.T("Connected as @%s (%d GraphQL quota left · %dms). Saved to %s\n", "@%s olarak bağlandı (%d GraphQL kota kalan · %dms). Kaydedildi: %s\n"), login, rem, lat.Milliseconds(), cfgPath)
			} else {
				fmt.Printf(i18n.T("Token saved to %s (%s)\n", "Token kaydedildi: %s (%s)\n"), cfgPath, config.MaskSecret(token))
			}
			return nil
		},
	}

	statusCmd := &cobra.Command{
		Use:   "status",
		Short: i18n.T("Show GitHub authentication status and remaining quota", "GitHub oturum durumunu ve kalan kotayı gösterir"),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			i18n.ApplyFromConfig(cfg.Language)

			src := cfg.GitHubTokenSource()
			tok := cfg.EffectiveGitHubToken()
			if tok == "" {
				fmt.Println(i18n.T("GitHub: anonymous mode (REST · ~10 searches/min). Run 'prestar auth login' to connect.", "GitHub: anonim mod (REST · ~10 arama/dk). Bağlamak için 'prestar auth login' çalıştırın."))
				return nil
			}
			login, rem, lat, pingErr := github.NewClient(tok).Ping(context.Background())
			if pingErr != nil {
				fmt.Printf(i18n.T("GitHub [%s]: %s — ERROR: %v\n", "GitHub [%s]: %s — HATA: %v\n"), src, config.MaskSecret(tok), pingErr)
				return nil
			}
			fmt.Printf(i18n.T("GitHub [%s]: @%s (%s · %d GraphQL quota left · %dms)\n", "GitHub [%s]: @%s (%s · %d GraphQL kota kalan · %dms)\n"), src, login, config.MaskSecret(tok), rem, lat.Milliseconds())
			return nil
		},
	}

	logoutCmd := &cobra.Command{
		Use:   "logout",
		Short: i18n.T("Remove the saved GitHub token from config.toml", "config.toml içindeki kayıtlı GitHub token'ını siler"),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, cfgPath, _, err := config.Load(flagConfigPath)
			if err != nil {
				return err
			}
			i18n.ApplyFromConfig(cfg.Language)

			cfg.GitHubToken = ""
			if err := config.Save(cfgPath, cfg); err != nil {
				return err
			}
			fmt.Printf(i18n.T("Cleared saved GitHub token from %s.\n", "%s içindeki kayıtlı GitHub token temizlendi.\n"), cfgPath)
			if src := cfg.GitHubTokenSource(); src != "" {
				fmt.Printf(i18n.T("Note: another token is still active via [%s].\n", "Not: [%s] üzerinden başka bir token hâlâ aktif.\n"), src)
			}
			return nil
		},
	}

	authCmd.AddCommand(loginCmd, statusCmd, logoutCmd)
	return authCmd
}
