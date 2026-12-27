package config

import "github.com/makesikann/prestar/internal/i18n"

// PresetOrder returns the deterministic display order of the built-in balanced v0.2 radars.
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

// LegacyPresetNames returns old v0.1 preset names replaced by the balanced v0.2 set.
func LegacyPresetNames() []string {
	return []string{"early-ai-cli", "devtools-watch"}
}

// PresetDescription returns a localized description for built-in radar presets, falling back to fallbackDesc for custom radars.
func PresetDescription(name, fallbackDesc string) string {
	switch name {
	case "systems-infra":
		return i18n.T(
			"Databases, compilers, proxies, kernels, and high-performance systems infrastructure",
			"Veritabanları, derleyiciler, proxy'ler, çekirdek ve yüksek performanslı sistem altyapıları",
		)
	case "devtools-cli":
		return i18n.T(
			"Pure terminal, TUI, Git, linter, profiler, and developer productivity tools (no AI)",
			"Saf terminal, TUI, Git, linter, profiler ve geliştirici üretkenlik araçları (AI hariç)",
		)
	case "web-selfhosted":
		return i18n.T(
			"Modern web frameworks, backend tooling, and self-hosted open-source SaaS alternatives",
			"Modern web çatıları, backend araçları ve self-hosted açık kaynak alternatifler",
		)
	case "security-net":
		return i18n.T(
			"Cybersecurity, fuzzing, network analysis, static scanning, and reverse engineering tools",
			"Güvenlik, fuzzing, ağ analizi, statik tarama ve tersine mühendislik araçları",
		)
	case "early-ai":
		return i18n.T(
			"Isolated next-gen AI infrastructure, local model runners, and original agent tooling",
			"Ayrılmış AI altyapıları, lokal model çalıştırıcılar ve özgün ajan araçları",
		)
	case "oss-contrib":
		return i18n.T(
			"Active open-source projects friendly to contributors (good first issue)",
			"Katkı dostu aktif açık kaynak projeler (good first issue)",
		)
	default:
		return fallbackDesc
	}
}

// Presets returns 6 balanced built-in radar profiles spanning diverse engineering domains.
func Presets() map[string]RadarConfig {
	return map[string]RadarConfig{
		"systems-infra": {
			Enabled:           true,
			Description:       "Databases, compilers, proxies, kernels, and high-performance systems infrastructure",
			Keywords:          []string{"database", "proxy", "compiler", "kernel", "runtime", "storage"},
			ExcludeKeywords:   []string{"mcp", "agent", "claude", "chatgpt", "langchain", "openai"},
			Languages:         []string{"Go", "Rust", "Zig", "C"},
			Stars:             "15..450",
			PushedWithinDays:  14,
			CreatedWithinDays: 90,
			BatchSize:         20,
			Prompt:            "Score 8-9 for deep technical projects solving real systems engineering, database engine, compiler, networking/proxy, or runtime problems. Score <=6 for simple wrappers or clones.",
		},
		"devtools-cli": {
			Enabled:           true,
			Description:       "Pure terminal, TUI, Git, linter, profiler, and developer productivity tools (no AI)",
			Keywords:          []string{"tui", "terminal", "linter", "profiler", "git", "debugger"},
			ExcludeKeywords:   []string{"mcp", "agent", "claude", "chatgpt", "langchain"},
			Languages:         []string{"Go", "Rust"},
			Stars:             "10..400",
			PushedWithinDays:  14,
			CreatedWithinDays: 90,
			BatchSize:         20,
			Prompt:            "Highlight fast, original CLI/TUI tools that improve developer terminal, code analysis, debugging, or Git workflows. Score <=6 for generic templates or simple scripts.",
		},
		"web-selfhosted": {
			Enabled:           true,
			Description:       "Modern web frameworks, backend tooling, and self-hosted open-source SaaS alternatives",
			Keywords:          []string{"self-hosted", "framework", "auth", "realtime", "dashboard", "wasm"},
			ExcludeKeywords:   []string{"mcp", "agent", "claude", "chatgpt"},
			Languages:         []string{"TypeScript", "Go", "Rust"},
			Stars:             "15..450",
			PushedWithinDays:  14,
			CreatedWithinDays: 90,
			BatchSize:         20,
			Prompt:            "Score highly for genuine self-hosted product alternatives or high-quality web/WASM infrastructure libraries. Score <=5 for basic CRUD/boilerplate templates.",
		},
		"security-net": {
			Enabled:           true,
			Description:       "Cybersecurity, fuzzing, network analysis, static scanning, and reverse engineering tools",
			Keywords:          []string{"security", "scanner", "fuzzing", "pentest", "wireguard", "ebpf"},
			ExcludeKeywords:   []string{"mcp", "agent", "claude", "chatgpt"},
			Languages:         []string{"Go", "Rust", "Python"},
			Stars:             "15..450",
			PushedWithinDays:  14,
			CreatedWithinDays: 90,
			BatchSize:         20,
			Prompt:            "Score highly for tools with serious technical depth in network security, high-speed fuzzing, eBPF observability, vulnerability analysis, or reverse engineering.",
		},
		"early-ai": {
			Enabled:           true,
			Description:       "Isolated next-gen AI infrastructure, local model runners, and original agent tooling",
			Keywords:          []string{"mcp", "ollama", "agent", "inference", "rag"},
			Languages:         []string{"Go", "Rust", "TypeScript", "Python"},
			Stars:             "15..350",
			PushedWithinDays:  10,
			CreatedWithinDays: 75,
			BatchSize:         20,
			Prompt:            "CAUTION: Score AT MOST 6 for standard MCP servers targeting a single third-party site/app/API or thin AI API wrappers. Only score 7+ for original local inference, novel protocol/orchestration, or AI engineering tools solving hard systems problems.",
		},
		"oss-contrib": {
			Enabled:          true,
			Description:      "Active open-source projects friendly to contributors (good first issue)",
			Keywords:         []string{},
			Languages:        []string{"Go", "TypeScript", "Rust"},
			Stars:            "25..800",
			PushedWithinDays: 14,
			GoodFirstIssues:  true,
			SearchSort:       "updated",
			BatchSize:        20,
			Prompt:           "Score highly for active projects with strong code quality signals, clean architecture, clear documentation, and genuine openness to external open-source contributions.",
		},
	}
}
