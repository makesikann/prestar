package config

// PresetOrder, yerleşik dengeli v0.2 radarlarının deterministik gösterim sırasını döndürür.
func PresetOrder() []string {
	return []string{
		"systems-infra",
		"devtools-cli",
		"web-selfhosted",
		"security-net",
		"early-ai",
		"oss-contrib",
	}
}

// LegacyPresetNames, dengeli v0.2 setiyle değiştirilen eski v0.1 ön ayar adlarını döndürür.
func LegacyPresetNames() []string {
	return []string{"early-ai-cli", "devtools-watch"}
}

// Presets, farklı mühendislik alanlarına yayılmış 6 dengeli yerleşik radar profilini döndürür.
func Presets() map[string]RadarConfig {
	return map[string]RadarConfig{
		"systems-infra": {
			Enabled:           true,
			Description:       "Veritabanı, derleyici, proxy, kernel ve yüksek performanslı sistem altyapısı",
			Keywords:          []string{"database", "proxy", "compiler", "kernel", "runtime", "storage"},
			ExcludeKeywords:   []string{"mcp", "agent", "claude", "chatgpt", "langchain", "openai"},
			Languages:         []string{"Go", "Rust", "Zig", "C"},
			Stars:             "15..450",
			PushedWithinDays:  14,
			CreatedWithinDays: 90,
			BatchSize:         20,
			Prompt:            "Gerçek sistem mühendisliği, veritabanı motoru, derleyici, ağ/proxy veya çalışma zamanı (runtime) problemlerini çözen derin teknik projelere 8-9 puan ver. Basit sarmalayıcı veya kopya projelere <=6 ver.",
		},
		"devtools-cli": {
			Enabled:           true,
			Description:       "Saf terminal, TUI, Git, linter, profiler ve geliştirici verimliliği araçları (AI hariç)",
			Keywords:          []string{"tui", "terminal", "linter", "profiler", "git", "debugger"},
			ExcludeKeywords:   []string{"mcp", "agent", "claude", "chatgpt", "langchain"},
			Languages:         []string{"Go", "Rust"},
			Stars:             "10..400",
			PushedWithinDays:  14,
			CreatedWithinDays: 90,
			BatchSize:         20,
			Prompt:            "Geliştiricilerin terminal, kod analizi, hata ayıklama veya Git iş akışını hızlandıran saf, hızlı ve özgün CLI/TUI araçlarını öne çıkar. Sıradan şablon veya basit betiklere <=6 ver.",
		},
		"web-selfhosted": {
			Enabled:           true,
			Description:       "Modern web çatıları, backend araçları ve self-hosted açık kaynak SaaS alternatifleri",
			Keywords:          []string{"self-hosted", "framework", "auth", "realtime", "dashboard", "wasm"},
			ExcludeKeywords:   []string{"mcp", "agent", "claude", "chatgpt"},
			Languages:         []string{"TypeScript", "Go", "Rust"},
			Stars:             "15..450",
			PushedWithinDays:  14,
			CreatedWithinDays: 90,
			BatchSize:         20,
			Prompt:            "Kendi sunucunda barındırılabilir (self-hosted) gerçek ürün alternatiflerine veya yüksek kaliteli web/WASM altyapı kütüphanelerine yüksek puan ver. Basit CRUD/boilerplate şablonlarına <=5 ver.",
		},
		"security-net": {
			Enabled:           true,
			Description:       "Siber güvenlik, fuzzing, ağ analizi, statik tarama ve tersine mühendislik araçları",
			Keywords:          []string{"security", "scanner", "fuzzing", "pentest", "wireguard", "ebpf"},
			ExcludeKeywords:   []string{"mcp", "agent", "claude", "chatgpt"},
			Languages:         []string{"Go", "Rust", "Python"},
			Stars:             "15..450",
			PushedWithinDays:  14,
			CreatedWithinDays: 90,
			BatchSize:         20,
			Prompt:            "Ağ güvenliği, yüksek hızlı fuzzing, eBPF gözlemlenebilirliği, zafiyet analizi veya tersine mühendislik alanında ciddi teknik derinliği olan araçlara yüksek puan ver.",
		},
		"early-ai": {
			Enabled:           true,
			Description:       "İzole yeni nesil AI altyapısı, lokal model çalıştırıcılar ve özgün ajan araçları",
			Keywords:          []string{"mcp", "ollama", "agent", "inference", "rag"},
			Languages:         []string{"Go", "Rust", "TypeScript", "Python"},
			Stars:             "15..350",
			PushedWithinDays:  10,
			CreatedWithinDays: 75,
			BatchSize:         20,
			Prompt:            "DİKKAT: Tek bir üçüncü parti site, uygulama veya API için yazılmış standart MCP sunucularına ve ince AI API sarmalayıcılarına EN FAZLA 6 puan ver. Yalnızca özgün yerel çıkarım (inference), yeni protokol/orkestrasyon veya zor bir sistem problemini çözen AI mühendisliği araçlarına 7+ puan ver.",
		},
		"oss-contrib": {
			Enabled:          true,
			Description:      "Katkı yapmaya uygun (good first issue) aktif açık kaynak projeler",
			Keywords:         []string{},
			Languages:        []string{"Go", "TypeScript", "Rust"},
			Stars:            "25..800",
			PushedWithinDays: 14,
			GoodFirstIssues:  true,
			SearchSort:       "updated",
			BatchSize:        20,
			Prompt:           "Kod kalitesi sinyalleri güçlü, mimarisi temiz, dokümantasyonu anlaşılır ve dışarıdan açık kaynak katkı yapmaya gerçekten uygun aktif projelere yüksek puan ver.",
		},
	}
}
