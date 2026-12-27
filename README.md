<p align="center">
  <img src="assets/banner.svg" alt="prestar — Find early, high-signal GitHub repos in your terminal" width="100%" />
</p>

<p align="center">
  <a href="https://go.dev/"><img src="https://img.shields.io/badge/Go-1.26-21262d?style=flat-square&amp;labelColor=0d1117" alt="Go 1.26" /></a>
  <img src="https://img.shields.io/badge/CGO-disabled-21262d?style=flat-square&amp;labelColor=0d1117" alt="CGO disabled" />
  <img src="https://img.shields.io/badge/Storage-SQLite-21262d?style=flat-square&amp;labelColor=0d1117" alt="SQLite local storage" />
  <img src="https://img.shields.io/badge/AI-Optional-21262d?style=flat-square&amp;labelColor=0d1117" alt="AI scoring optional" />
  <img src="https://img.shields.io/badge/Lang-EN%20%7C%20TR-21262d?style=flat-square&amp;labelColor=0d1117" alt="English and Turkish" />
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-21262d?style=flat-square&amp;labelColor=0d1117" alt="MIT License" /></a>
</p>

<p align="center">
  <a href="#quickstart">Quickstart</a> ·
  <a href="#how-it-works">How It Works</a> ·
  <a href="#the-6-radars">Radars</a> ·
  <a href="#optional-setup">Optional Setup</a> ·
  <a href="#shortcuts">Shortcuts</a> ·
  <a href="#cli-reference">CLI Reference</a>
</p>

<br />

<p align="center">
  <img src="assets/tui-preview.svg" alt="prestar split-pane terminal UI" width="100%" />
</p>
<p align="center">
  <sub>Illustrative sample data — layout of the <code>prestar</code> TUI (theme colors toned for readability).</sub>
</p>

---

## Quickstart

**Homebrew (macOS / Linux):**

```bash
brew install makesikann/tap/prestar
```

**Go:**

```bash
go install github.com/makesikann/prestar/cmd/prestar@latest
```

**Prebuilt binaries (Windows / macOS / Linux):** download from [Releases](https://github.com/makesikann/prestar/releases).

Then run:

```bash
prestar scan
prestar
```

**No API key or GitHub login required to try** (lower rate limit; run `prestar auth login` for 5,000/hr). `prestar` starts immediately using GitHub's anonymous REST search, fetches READMEs directly, and ranks candidates by engineering signals and star velocity in a local SQLite database.

---

## How It Works

<p align="center">
  <img src="assets/architecture.svg" alt="prestar progressive enhancement pipeline" width="100%" />
</p>

| Pillar | What It Does |
| :--- | :--- |
| **Balanced Discovery** | Scans 6 separate engineering domains so a single hype cycle never drowns out systems, CLI, or security tools. |
| **Signals Before Hype** | Tracks star velocity (`★/day`), CI workflows, releases, and licenses before surfacing a repository. |
| **Local-First History** | Stores snapshots and triage decisions (`bookmarked` / `dismissed`) in a pure-Go SQLite DB with no cloud account. |
| **Optional AI Layer** | Connects any provider to summarize and compare up to **8 repos per request**, with a resilient `key → model → provider` fallback chain. |

---

## The 6 Radars

| Radar | Focus | Languages | Stars |
| :--- | :--- | :--- | :---: |
| `systems-infra` | Databases, compilers, proxies, kernels, and runtimes | Go, Rust, Zig, C | `15..450` |
| `devtools-cli` | Terminal, TUI, Git, linter, profiler, and dev tools (no AI) | Go, Rust | `10..400` |
| `web-selfhosted` | Web frameworks, backend tooling, and self-hosted alternatives | TypeScript, Go, Rust | `15..450` |
| `security-net` | Fuzzing, network analysis, eBPF, scanning, and reverse engineering | Go, Rust, Python | `15..450` |
| `early-ai` | Isolated local inference, novel orchestration, and agent tooling | Go, Rust, TypeScript, Python | `15..350` |
| `oss-contrib` | Active, contributor-friendly repos (`good first issue`) | Go, TypeScript, Rust | `25..800` |

---

## Optional Setup

```bash
# Connect GitHub (read-only OAuth Device Flow) for higher quota, CI & release signals
prestar auth login

# Open interactive Settings (Radars, Filters, API Keys, AI & Fallback)
prestar config

# Score previously saved unscored repos after adding an AI key
prestar rescore --unscored-only
```

> **Language Support:** English is the default. Switch to Turkish anytime with `prestar config set language turkish`, `PRESTAR_LANG=tr`, or press `L` inside `prestar config`.

---

## Shortcuts

- `↑/↓` or `j/k`: Move · `o` / `Enter`: Open in browser (marks read)
- `b`: Bookmark · `x`: Dismiss · `/`: Search · `r`: Scan · `u`: Score unscored
- `c`: Open Settings · `q` / `Esc`: Quit

<details>
<summary>All Keyboard Shortcuts (Repo List &amp; Settings)</summary>

### Repo List (`prestar`)

- `↑/k`, `↓/j`: Navigate list
- `Enter` / `o`: Open selected repo in browser (marks `NEW` as read)
- `v`: Toggle read / unread
- `A` (`Shift+A`): Mark all visible `NEW` repos as read
- `b`: Toggle bookmark
- `x` / `d`: Dismiss (press again in `DISMISSED` tab to restore)
- `/`: Search name, language, summary, or tags (`Esc` to clear)
- `m`: Cycle min score (`7+` → `8+` → `9+` → `6+` → `1+`)
- `Tab` / `1-4`: Switch tab (`NEW` · `BOOKMARKED` · `ALL` · `DISMISSED`)
- `f`: Filter by radar
- `s`: Cycle sort order (`balanced` → `rank` → `velocity` → `score` → `stars` → `recent`)
- `r`: Start a scan in the background
- `u`: Score unscored repos in the background
- `c`: Open Settings (`Esc` to return)
- `q` / `Esc`: Quit

### Settings (`prestar config` or `c`)

- `Tab` / `1-4`: Switch tab (`Radars` · `Filters` · `API Keys` · `AI & Fallback`)
- `u` / `d` (or `[` / `]`): Reorder providers, models, and API keys
- `L` (`Shift+L`): Switch language (`[EN]` / `[TR]`)
- `f`: Refresh live models from the selected provider's `/models` endpoint
- `t`: Test selected key, model, endpoint, or GitHub connection
- `T`: Test GitHub and all configured AI providers
- `Space` / `Enter` / `←` / `→`: Toggle or edit value (`x`: delete)

</details>

---

## CLI Reference

<details>
<summary>Expand All Commands</summary>

| Command | Description |
| :--- | :--- |
| `prestar` / `prestar tui` | Open the interactive repo list |
| `prestar auth login \| status \| logout` | Connect or check your GitHub account (`read:user`) |
| `prestar config` / `prestar config tui` | Open interactive Settings |
| `prestar config test [--all]` | Test GitHub and configured AI providers |
| `prestar config models [provider]` | List live models from a provider's `/models` endpoint |
| `prestar config chain` | Show the active AI fallback order |
| `prestar config add-key <p> <key>` / `clear-keys <p>` | Add or clear AI API keys for a provider |
| `prestar config show \| set <k> <v>` | Show or update configuration values |
| `prestar init [--yes] [--local]` | Run quick setup or generate a default `config.toml` |
| `prestar scan [radar] [--no-llm]` | Scan active radars (or one radar) |
| `prestar rescore [--unscored-only] [--radar X] [--limit N]` | Rescore saved (or only unscored) repos |
| `prestar watch [--interval 6h]` | Run automatic scans on an interval |
| `prestar list [--radar X] [--sort balanced]` | Filter and list saved repos (`balanced\|rank\|score\|velocity\|stars\|recent`) |
| `prestar digest [--since 7d] [-o out.md]` | Export top repos as Markdown or JSON |
| `prestar radar list \| sync-presets \| add \| enable \| disable` | Manage radars and default presets |
| `prestar bookmark <owner/repo>` / `dismiss` | Quick CLI triage |

</details>

<details>
<summary>How AI Fallback &amp; Batch Scoring Work</summary>

- **Resilient fallback order:** On rate limits or errors, `prestar` tries the next API key for the same model, then the next model on the same provider (default Gemini seeds: `gemini-3.5-flash-lite` → `gemini-3.1-flash-lite` → `gemma-4-31b-it`), then the next provider (`groq` → `openai` → `anthropic` → `ollama`).
- **Smart skipping:** Invalid keys (`401/403`), missing models (`404`), and exhausted targets (`429`) are skipped for the rest of the run.
- **Unscored fallback:** If every AI target fails or runs out of quota, repos are saved unscored so you can score them later with `u` or `prestar rescore --unscored-only`.
- **Low-cost batches:** Compares up to 8 repos per AI request (`llm.batch_size = 8`) to stretch free daily quotas.

</details>

<details>
<summary>Build from Source</summary>

```bash
CGO_ENABLED=0 go build -o prestar ./cmd/prestar
```

</details>

---

## License

[MIT](LICENSE)
