package cli

import (
	"context"
	"fmt"

	"github.com/makesikann/prestar/internal/store"
	"github.com/makesikann/prestar/internal/tui"
	"github.com/spf13/cobra"
)

func newTUICmd() *cobra.Command {
	return &cobra.Command{
		Use:   "tui",
		Short: "İnteraktif Bubble Tea repo inceleme ekranını açar",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, cfgPath, st, err := loadRuntime()
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			return tui.RunExploreWithPath(cfgPath, cfg, st)
		},
	}
}

func newBookmarkCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "bookmark <owner/repo>",
		Short: "Bir repoyu favorilere (bookmarked) ekler",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, _, st, err := loadRuntime()
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			if err := st.UpdateStatus(context.Background(), args[0], store.StatusBookmarked); err != nil {
				return err
			}
			fmt.Printf("Favorilere eklendi: %s\n", args[0])
			return nil
		},
	}
}

func newDismissCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "dismiss <owner/repo>",
		Short: "Bir repoyu gizler (dismissed)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, _, st, err := loadRuntime()
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			if err := st.UpdateStatus(context.Background(), args[0], store.StatusDismissed); err != nil {
				return err
			}
			fmt.Printf("Gizlendi: %s\n", args[0])
			return nil
		},
	}
}
