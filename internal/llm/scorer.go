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
	FullName   string   `json:"full_name,omitempty"`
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

// MultiScorer evaluates multiple repositories in a single HTTP request to save RPD quota
// and enforce side-by-side comparative score calibration.
type MultiScorer interface {
	Scorer
	ScoreMulti(ctx context.Context, inputs []ScoreInput) (map[string]ScoreResult, error)
}

// NoopScorer skips LLM scoring (used for --no-llm or provider = "none").
type NoopScorer struct{}

func (NoopScorer) Name() string { return "none" }

func (NoopScorer) Score(_ context.Context, _ ScoreInput) (ScoreResult, error) {
	return ScoreResult{}, nil
}

func (NoopScorer) ScoreMulti(_ context.Context, inputs []ScoreInput) (map[string]ScoreResult, error) {
	out := make(map[string]ScoreResult, len(inputs))
	for _, in := range inputs {
		out[in.FullName] = ScoreResult{FullName: in.FullName}
	}
	return out, nil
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

func stripCodeFences(raw string) string {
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
	return cleaned
}

func normalizeResult(res ScoreResult) ScoreResult {
	if res.Score < 1 {
		res.Score = 1
	} else if res.Score > 10 {
		res.Score = 10
	}
	res.FullName = strings.TrimSpace(res.FullName)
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
	return res
}

// ParseScoreJSON extracts and normalizes a single ScoreResult from raw LLM text.
func ParseScoreJSON(raw string) (ScoreResult, error) {
	cleaned := stripCodeFences(raw)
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
	return normalizeResult(res), nil
}

// ParseMultiScoreJSON extracts a batch of ScoreResults mapped back to canonical input FullName keys.
func ParseMultiScoreJSON(raw string, expected []ScoreInput) (map[string]ScoreResult, error) {
	cleaned := stripCodeFences(raw)

	var items []ScoreResult

	// Accept either {"results": [...]} or direct [...] array.
	objStart := strings.Index(cleaned, "{")
	arrStart := strings.Index(cleaned, "[")

	if arrStart >= 0 && (objStart < 0 || arrStart < objStart) {
		arrEnd := strings.LastIndex(cleaned, "]")
		if arrEnd > arrStart {
			if err := json.Unmarshal([]byte(cleaned[arrStart:arrEnd+1]), &items); err != nil {
				return nil, fmt.Errorf("unmarshal LLM batch array: %w", err)
			}
		}
	} else if objStart >= 0 {
		objEnd := strings.LastIndex(cleaned, "}")
		if objEnd > objStart {
			var wrapper struct {
				Results []ScoreResult `json:"results"`
			}
			if err := json.Unmarshal([]byte(cleaned[objStart:objEnd+1]), &wrapper); err != nil {
				return nil, fmt.Errorf("unmarshal LLM batch object: %w", err)
			}
			items = wrapper.Results
		}
	}

	if len(items) == 0 {
		return nil, fmt.Errorf("no batch results found in LLM output")
	}

	canonical := make(map[string]string, len(expected))
	for _, in := range expected {
		canonical[strings.ToLower(strings.TrimSpace(in.FullName))] = in.FullName
	}

	out := make(map[string]ScoreResult, len(items))
	for i, item := range items {
		norm := normalizeResult(item)
		keyLower := strings.ToLower(norm.FullName)
		if exact, ok := canonical[keyLower]; ok {
			norm.FullName = exact
			out[exact] = norm
		} else if len(items) == len(expected) && i < len(expected) {
			// Positional fallback if model mangled full_name casing/prefix
			exactName := expected[i].FullName
			norm.FullName = exactName
			out[exactName] = norm
		}
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("batch response did not match any expected repository names")
	}
	return out, nil
}
