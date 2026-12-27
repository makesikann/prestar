# prestar

**prestar** is a **pure Go (`CGO_ENABLED=0`)** CLI and Bubble Tea TUI tool that discovers high-potential open-source GitHub repositories and contribution (`good first issue`) candidates before they hit X or Hacker News, runs them through a strict noise filter, tracks star velocity (`★/day`), and optionally scores them using **3D (`Provider × Model × API Key`) fallback and comparative batches** with low-cost LLM models.

## Highlights (v0.3)

1. **6 Balanced Technical Vertical Radars:** Prevents a single hype category from drowning the list by scanning `systems-infra`, `devtools-cli`, `web-selfhosted`, `security-net`, `early-ai`, and `oss-contrib` profiles (`exclude_keywords` keeps non-AI channels clean).
2. **3D (`Provider × Model × API Key`) Fallback & Circuit Breaker:**
   - **Quality-First Matrix:** When a model hits a quota/429 error, it tries the next API key on the same model first, then falls back to the next model on the same provider (`gemini-3.5-flash-lite` `500 RPD` → `gemini-3.1-flash-lite` `500 RPD` → `3.8-flash` → `3.6-flash` → `gemma-4-31b-it` `14.4K RPD`), and finally hands off to the next provider (`groq` → `openai` → `anthropic` → `ollama`).
   - **3-Level Circuit Breaker:** Disables a bad `401/403` key across all models, a `404` model across all keys, and a `429` exhausted target for the rest of the run.
   - **Zero Data Loss:** Even if the entire chain is exhausted, discovered repositories are saved unscored (`[--]`) in SQLite and can be scored later via `prestar rescore --unscored-only` (or `u` in the TUI).
3. **RPD-Friendly 8-Item Comparative LLM Scoring (~8x–10x RPD Savings):** Evaluates 8 repositories side by side in a single HTTP request (`llm.batch_size = 8`). Applies a **hard cap of 6** to routine single-service/API MCP wrappers, reserving `9` and `10` for genuinely rare engineering work.
4. **4-Tab Bubble Tea TUI Settings & Fallback Studio:** Edit the LLM chain, API key pools, radar profiles (with live GraphQL preview), and strict filter thresholds interactively via **`c`** inside `prestar` or via `prestar config`, with auto-save.

## Installation

```bash
go install github.com/makesikann/prestar/cmd/prestar@latest
```

Or build a single CGO-free binary from source:

```bash
CGO_ENABLED=0 go build -o prestar ./cmd/prestar
```

## Quickstart

No API key or login required to try it:

```bash
prestar scan
prestar
```

Runs out of the box using GitHub's anonymous REST search (~10 searches/min) plus `raw.githubusercontent.com` READMEs, deterministic engineering signals, and star velocity (`★/day`). Run `prestar auth login` (or use `Login with GitHub (OAuth)` inside `prestar config` → `3. API Keys`) anytime for 5,000 req/hr and CI/release signals, and optionally add an LLM key for summaries, noise filtering, and 1–10 scoring.

```bash
# Optional: Setup wizard or TUI Settings Studio
prestar init
prestar config

# Manage multi-key pools, inspect the fallback chain, and run live API probes
prestar config add-key gemini AIzaKey1...
prestar config chain
prestar config test --all

# Score previously discovered repos after adding an LLM key
prestar rescore --unscored-only
```

## Language Support

- **Default:** `english`
- **Turkish:** Switch anytime via `prestar config set language turkish`, environment variable `PRESTAR_LANG=tr`, or inside the `prestar config` TUI.

## CLI Commands

| Command | Description |
| :--- | :--- |
| `prestar` / `prestar tui` | Open the dual-pane interactive Bubble Tea inbox |
| `prestar auth login \| status \| logout` | Connect or inspect your GitHub account via OAuth Device Flow (`read:user`) |
| `prestar config` / `prestar config tui` | Open the 4-tab interactive **TUI Settings & Fallback Studio** |
| `prestar config test [--all]` | Live API probe for the GitHub token and active LLM/fallback targets |
| `prestar config models [provider]` | Discover live available models from a provider's `/models` endpoint |
| `prestar config chain` | List the active 3D (`Provider × Model × Key`) fallback matrix |
| `prestar config add-key <p> <key>` / `clear-keys <p>` | Manage multi-API-key pools for providers |
| `prestar config show \| set <k> <v>` | Show or update configuration values |
| `prestar init [--yes] [--local]` | Run the setup wizard or generate a default `config.toml` |
| `prestar scan [radar] [--no-llm]` | Scan active radars and score new candidates in batches of 8 |
| `prestar rescore [--unscored-only] [--radar X] [--limit N]` | Rescore saved (or only unscored `[--]`) repositories |
| `prestar watch [--interval 6h]` | Run `scan` automatically on a fixed interval |
| `prestar list [--radar X] [--sort balanced]` | Filter and list saved candidates (`balanced\|rank\|score\|velocity\|stars\|recent`) |
| `prestar digest [--since 7d] [-o out.md]` | Export top candidates from a time range as Markdown or JSON |
| `prestar radar list \| sync-presets \| add \| enable \| disable` | Manage radar profiles and sync presets |
| `prestar bookmark <owner/repo>` / `dismiss` | Quick CLI triage commands |

## TUI Shortcuts (`prestar tui`)

- `↑/k`, `↓/j`: Navigate the candidate list
- `Enter` / `o`: Open the selected repo in the browser (automatically marks `NEW` items as `seen`)
- `v`: Toggle a single repo between `seen` and `new`
- `A` (`Shift+A`): Mark all visible unread `NEW` items as `seen` in one keypress
- `b`: Toggle bookmark (`bookmarked`)
- `x` / `d`: Dismiss (`dismissed` — restores to `NEW` when pressed in the `DISMISSED` tab)
- `/`: Live search across name, language, summary, or tags (`Esc` to clear)
- `m`: Cycle minimum score threshold (`7+` → `8+` → `9+` → `6+` → `1+`)
- `Tab` / `1-4`: Switch inbox tab (`NEW` → `BOOKMARKED` → `ALL` → `DISMISSED`)
- `f`: Filter by radar vertical
- `s`: Cycle sort order (`balanced` → `rank` → `velocity` → `score` → `stars` → `recent`)
- `r`: Start a new scan in the background
- `u`: Score only unscored (`[--]`) items in the background
- `c`: Open the **4-Tab TUI Settings & Fallback Studio** (`Esc` to return live)
- `q` / `Esc`: Quit

### TUI Settings Studio Shortcuts (`prestar config` or `c`)

- `Tab` / `1-4`: Switch tab (`Radar Profiles` · `Filters & Thresholds` · `API Keys` · `LLM & Fallback`)
- `u` / `d` (or `[` / `]`): Move fallback providers, model chains, and API key priority order up/down
- `L` (`Shift+L`): Toggle UI & LLM summary language live (`[EN]` / `[TR]`)
- `f`: Fetch live available models from the selected provider's `/models` endpoint
- `t`: Live API probe for the selected API key, model, custom URL, or GitHub token
- `T`: End-to-end live probe of GitHub GraphQL + the full 3D fallback matrix
- `Space` / `Enter` / `←` / `→`: Toggle or edit the selected value (`x`: delete)

## License

[MIT](LICENSE)
