package llm

import (
	"fmt"
	"strings"
)

const ruthlessCalibrationRubric = `STRICT SCORE CALIBRATION & HARD CEILINGS (eliminate grade inflation!):
- 1-4 (set "is_noise": true): Tutorials, coursework/homework, awesome-lists, empty boilerplates, trivial single-prompt AI wrappers, or low-effort clones.
- 5-6 (EXPECTED MAJORITY ~55%+ of valid repos): Standard working implementations of known ideas, basic utilities, OR ANY MCP server / CLI client / bot that merely wraps a single third-party website, app, chat platform, or SaaS API (e.g., Vinted MCP, DingTalk/WeChat MCP, SAP/Notion connector, simple coding harness).
  HARD CEILING RULE: Single-service/API wrappers and connectors MUST score AT MOST 6, even if well-documented with CI and tests!
- 7 (Solid Engineering ~25%): General-purpose, cleanly architected developer tool, library, or self-hosted app solving a real workflow problem beyond a thin API wrapper.
- 8 (Standout Engineering ~12%): High technical depth, clever systems/network/compiler/security/UI architecture, zero-bloat performance, or a genuinely original approach.
- 9 (Rare Breakthrough <5%): Solves a hard technical barrier (e.g., novel compiler/kernel/WASM runtime, high-speed protocol fuzzer/proxy, hardware/OS bridge without vendor SDKs, new storage engine). Hacker News front-page caliber.
- 10 (Generational <1%): Category-defining foundational software. Almost never award a 10.`

func resolveLangLabel(summaryLang string) string {
	switch strings.ToLower(strings.TrimSpace(summaryLang)) {
	case "tr", "turkish", "tr-tr", "türkçe", "turkce":
		return "Turkish"
	default:
		return "English"
	}
}

func buildSystemPrompt(summaryLang string) string {
	lang := resolveLangLabel(summaryLang)
	return fmt.Sprintf(`You are a ruthless, senior open-source architecture scout evaluating early-stage GitHub repositories.
Return ONLY a valid JSON object matching this exact schema (no markdown fences, no extra commentary):
{
  "score": 1-10,
  "category": "Systems | DevTool | CLI | TUI | Web | Security | MCP | Agent | Library | Other",
  "summary": "1-2 concise technical sentences in %s",
  "why_notable": "1 concise sentence in %s explaining concrete technical merit or limitation",
  "tags": ["up to 4 short lowercase tags"],
  "is_noise": false
}

%s`, lang, lang, ruthlessCalibrationRubric)
}

func buildBatchSystemPrompt(summaryLang string, count int) string {
	lang := resolveLangLabel(summaryLang)
	return fmt.Sprintf(`You are a ruthless, senior open-source architecture scout evaluating %d early-stage GitHub repositories SIDE-BY-SIDE.
Compare the candidates against each other and against strict industry benchmarks. In a typical batch of %d repositories, AT MOST 0 or 1 repository (only if truly extraordinary) should receive a 9+, while most standard tools and single-API wrappers should land in 5-7.

Return ONLY a valid JSON object with a "results" array containing exactly %d items (one per input "full_name", preserving the exact "full_name" string):
{
  "results": [
    {
      "full_name": "owner/repo",
      "score": 1-10,
      "category": "Systems | DevTool | CLI | TUI | Web | Security | MCP | Agent | Library | Other",
      "summary": "1-2 concise technical sentences in %s",
      "why_notable": "1 concise sentence in %s explaining concrete technical merit or why its score was capped",
      "tags": ["up to 4 short lowercase tags"],
      "is_noise": false
    }
  ]
}

%s`, count, count, count, lang, lang, ruthlessCalibrationRubric)
}

func buildCandidatePrompt(in ScoreInput) string {
	topics := "none"
	if len(in.Topics) > 0 {
		topics = strings.Join(in.Topics, ", ")
	}
	radarCtx := strings.TrimSpace(in.RadarPrompt)
	if radarCtx == "" {
		radarCtx = "Evaluate technical depth, originality, and real-world engineering value."
	}

	return fmt.Sprintf(`Radar (%s) criteria: %s

Repository: %s
Language: %s | License: %s | Stars: %d | CI: %v | Release/Tag: %v | Good First Issues: %d
Topics: %s
Description: %s

README:
%s`,
		in.RadarName, radarCtx,
		in.FullName,
		in.Language, in.LicenseSPDX, in.Stars, in.HasCI, in.HasRelease, in.GoodFirst,
		topics,
		in.Description,
		in.CleanedReadme,
	)
}

func buildUserPrompt(in ScoreInput) string {
	if taste := strings.TrimSpace(in.TasteContext); taste != "" {
		return taste + "\n\n" + buildCandidatePrompt(in)
	}
	return buildCandidatePrompt(in)
}

func buildBatchUserPrompt(inputs []ScoreInput) string {
	var b strings.Builder
	// Include the personal taste calibration block once per batch instead of repeating per candidate.
	for _, in := range inputs {
		if taste := strings.TrimSpace(in.TasteContext); taste != "" {
			b.WriteString(taste)
			b.WriteString("\n\n")
			break
		}
	}
	fmt.Fprintf(&b, "Evaluate all %d repositories below comparatively:\n\n", len(inputs))
	for i, in := range inputs {
		fmt.Fprintf(&b, "=== CANDIDATE %d/%d ===\n", i+1, len(inputs))
		b.WriteString(buildCandidatePrompt(in))
		b.WriteString("\n\n")
	}
	return b.String()
}
