package llm

import (
	"fmt"
	"strings"
)

func buildSystemPrompt(summaryLang string) string {
	lang := "Turkish"
	if strings.EqualFold(strings.TrimSpace(summaryLang), "english") || strings.EqualFold(strings.TrimSpace(summaryLang), "en") {
		lang = "English"
	}

	return fmt.Sprintf(`You are an expert open-source software scout evaluating early-stage GitHub repositories.
Return ONLY a valid JSON object matching this exact schema (no markdown fences, no extra text):
{
  "score": 1-10,
  "category": "CLI | MCP | Agent | Library | DevTool | TUI | Infra | Other",
  "summary": "1-2 concise technical sentences in %s",
  "why_notable": "1 concise sentence in %s explaining what problem it solves or why it stands out",
  "tags": ["up to 4 short lowercase tags"],
  "is_noise": false
}

Scoring rules:
- Set "is_noise": true and score <= 4 for tutorials, homework/coursework, awesome-lists, empty AI API wrappers, or low-effort clones.
- Reward genuine engineering, clear problem-solving, original developer tooling, and strong documentation.`, lang, lang)
}

func buildUserPrompt(in ScoreInput) string {
	topics := "none"
	if len(in.Topics) > 0 {
		topics = strings.Join(in.Topics, ", ")
	}
	radarCtx := strings.TrimSpace(in.RadarPrompt)
	if radarCtx == "" {
		radarCtx = "Evaluate general technical quality and usefulness."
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
