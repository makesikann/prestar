package config

// PresetOrder returns the deterministic display order of built-in starter radars.
func PresetOrder() []string {
	return []string{"early-ai-cli", "oss-contrib", "devtools-watch"}
}

// Presets returns the built-in starter radar profiles.
func Presets() map[string]RadarConfig {
	return map[string]RadarConfig{
		"early-ai-cli": {
			Enabled:           true,
			Description:       "Henüz patlamamış yeni CLI, MCP ve lokal AI geliştirici araçları",
			Keywords:          []string{"cli", "mcp", "ollama", "agent", "tui"},
			Languages:         []string{"Go", "Rust", "TypeScript", "Python"},
			Stars:             "5..250",
			PushedWithinDays:  10,
			CreatedWithinDays: 90,
			BatchSize:         50,
			Prompt:            "Geliştiriciler için gerçek bir problemi çözen, özgün CLI/MCP/AI araçlarına yüksek puan ver. Basit API wrapper, klon veya ödev projelerini is_noise=true olarak işaretle.",
		},
		"oss-contrib": {
			Enabled:          true,
			Description:      "Katkı yapmaya uygun aktif Go ve TypeScript açık kaynak projeleri",
			Keywords:         []string{},
			Languages:        []string{"Go", "TypeScript"},
			Stars:            "20..600",
			PushedWithinDays: 14,
			GoodFirstIssues:  true,
			HelpWantedIssues: false,
			BatchSize:        50,
			Prompt:           "Kod kalitesi sinyalleri güçlü, dokümantasyonu net ve yeni katkıcı kabul etmeye uygun açık kaynak projelere yüksek puan ver.",
		},
		"devtools-watch": {
			Enabled:          false,
			Description:      "Git, commit, terminal ve geliştirici verimliliği araçları takibi",
			Keywords:         []string{"git", "commit", "dotfiles", "terminal", "linter"},
			Languages:        []string{"Go", "Rust"},
			Stars:            "5..300",
			PushedWithinDays: 14,
			BatchSize:        50,
			Prompt:           "Geliştirici iş akışını hızlandıran pratik araçları öne çıkar.",
		},
	}
}
