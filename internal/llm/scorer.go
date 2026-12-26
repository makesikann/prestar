package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// ScoreInput carries the repository metadata and cleaned README for LLM evaluation.
type ScoreInput struct {
	FullName      string
	Description   string
	Language      string
	LicenseSPDX   string
	Stars         int
	Topics        []string
	HasCI         bool
	HasRelease    bool
	GoodFirst     int
	CleanedReadme string
	RadarName     string
	RadarPrompt   string
	SummaryLang   string
}

// ScoreResult is the structured Anti-Slop JSON output returned by an LLM scorer.
type ScoreResult struct {
	Score      int      `json:"score"`
	Category   string   `json:"category"`
	Summary    string   `json:"summary"`
	WhyNotable string   `json:"why_notable"`
	Tags       []string `json:"tags"`
	IsNoise    bool     `json:"is_noise"`
}

// Scorer evaluates a repository candidate and returns a structured ScoreResult.
type Scorer interface {
	Name() string
	Score(ctx context.Context, in ScoreInput) (ScoreResult, error)
}

// NoopScorer skips LLM scoring (used for --no-llm or provider = "none").
type NoopScorer struct{}

func (NoopScorer) Name() string { return "none" }

func (NoopScorer) Score(_ context.Context, _ ScoreInput) (ScoreResult, error) {
	return ScoreResult{}, nil
}

// IsNoop reports whether the scorer is a NoopScorer.
func IsNoop(s Scorer) bool {
	if s == nil {
		return true
	}
	_, ok := s.(NoopScorer)
	if ok {
		return true
	}
	_, okPtr := s.(*NoopScorer)
	return okPtr
}

// ParseScoreJSON extracts and normalizes a ScoreResult from raw LLM text.
func ParseScoreJSON(raw string) (ScoreResult, error) {
	cleaned := strings.TrimSpace(raw)
	if strings.HasPrefix(cleaned, "```") {
		if idx := strings.Index(cleaned, "\n"); idx >= 0 {
			cleaned = cleaned[idx+1:]
		}
		if end := strings.LastIndex(cleaned, "```"); end >= 0 {
			cleaned = cleaned[:end]
		}
		cleaned = strings.TrimSpace(cleaned)
	}

	start := strings.Index(cleaned, "{")
	end := strings.LastIndex(cleaned, "}")
	if start < 0 || end <= start {
		return ScoreResult{}, fmt.Errorf("no JSON object found in LLM output")
	}
	cleaned = cleaned[start : end+1]

	var res ScoreResult
	if err := json.Unmarshal([]byte(cleaned), &res); err != nil {
		return ScoreResult{}, fmt.Errorf("unmarshal LLM score JSON: %w", err)
	}

	if res.Score < 1 {
		res.Score = 1
	} else if res.Score > 10 {
		res.Score = 10
	}

	res.Category = strings.TrimSpace(res.Category)
	if res.Category == "" {
		res.Category = "Other"
	}
	res.Summary = strings.TrimSpace(res.Summary)
	res.WhyNotable = strings.TrimSpace(res.WhyNotable)

	if len(res.Tags) > 4 {
		res.Tags = res.Tags[:4]
	}
	for i := range res.Tags {
		res.Tags[i] = strings.TrimSpace(res.Tags[i])
	}
	return res, nil
}
