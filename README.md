# prestar

Find early, high-signal GitHub repos in your terminal — before they hit GitHub Trending or X. **AI scoring is optional.**

## Quickstart

```bash
go install github.com/makesikann/prestar/cmd/prestar@latest
prestar scan
prestar
```

No API key or GitHub login required to try. Works right away with GitHub's anonymous search and your local history.

## How It Works

1. **6 focused radars:** Scans `systems-infra`, `devtools-cli`, `web-selfhosted`, `security-net`, `early-ai`, and `oss-contrib` so one hype cycle never drowns everything else.
2. **Real signals first:** Tracks star velocity (`★/day`), CI workflows, releases, and licenses before showing a repo.
3. **Optional AI scoring:** Add an API key anytime to summarize and score 8 repos per AI request. If a quota runs out, repos are still saved unscored so you can score them later.

## Optional Setup

```bash
# Connect GitHub for higher quota and CI/release signals (read-only)
prestar auth login

# Open interactive Settings (radars, thresholds, API keys, AI fallback)
prestar config

# Score previously saved unscored repos after adding an AI key
prestar rescore --unscored-only
```

## Language Support

- **Default:** English (`english`)
- **Turkish:** Run `prestar config set language turkish`, set `PRESTAR_LANG=tr`, or press `L` inside `prestar config`.

## Common Shortcuts

- `↑/↓` or `j/k`: Move · `o` / `Enter`: Open in browser (marks read)
- `b`: Bookmark · `x`: Dismiss · `/`: Search · `r`: Scan · `u`: Score unscored
- `c`: Open Settings · `q` / `Esc`: Quit

<details>
<summary>CLI Reference</summary>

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
<summary>All Keyboard Shortcuts (Repo List & Settings)</summary>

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

<details>
<summary>How AI Fallback & Batch Scoring Work</summary>

- **Resilient fallback order:** On rate limits or errors, prestar tries the next API key for the same model, then the next model on the same provider (default Gemini seeds: `gemini-3.5-flash-lite` → `gemini-3.1-flash-lite` → `gemma-4-31b-it`), then the next provider (`groq` → `openai` → `anthropic` → `ollama`).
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

## License

[MIT](LICENSE)
