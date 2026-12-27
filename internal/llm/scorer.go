package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// ScoreInput LLM değerlendirmesi için depo meta verilerini ve temizlenmiş README içeriğini taşır.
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

// ScoreResult bir LLM puanlayıcısı tarafından döndürülen yapılandırılmış Anti-Slop JSON çıktısıdır.
type ScoreResult struct {
	FullName   string   `json:"full_name,omitempty"`
	Score      int      `json:"score"`
	Category   string   `json:"category"`
	Summary    string   `json:"summary"`
	WhyNotable string   `json:"why_notable"`
	Tags       []string `json:"tags"`
	IsNoise    bool     `json:"is_noise"`
}

// Scorer bir depo adayını değerlendirir ve yapılandırılmış bir ScoreResult döndürür.
type Scorer interface {
	Name() string
	Score(ctx context.Context, in ScoreInput) (ScoreResult, error)
}

// MultiScorer RPD kotasından tasarruf etmek ve yan yana karşılaştırmalı puan kalibrasyonu sağlamak için
// tek bir HTTP isteğinde birden fazla depoyu değerlendirir.
type MultiScorer interface {
	Scorer
	ScoreMulti(ctx context.Context, inputs []ScoreInput) (map[string]ScoreResult, error)
}

// NoopScorer LLM puanlamasını atlar (--no-llm veya provider = "none" için kullanılır).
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

// IsNoop puanlayıcının bir NoopScorer olup olmadığını bildirir.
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

// ParseScoreJSON ham LLM metninden tek bir ScoreResult çıkarır ve normalleştirir.
func ParseScoreJSON(raw string) (ScoreResult, error) {
	cleaned := stripCodeFences(raw)
	start := strings.Index(cleaned, "{")
	end := strings.LastIndex(cleaned, "}")
	if start < 0 || end <= start {
		return ScoreResult{}, fmt.Errorf("LLM çıktısında JSON nesnesi bulunamadı")
	}
	cleaned = cleaned[start : end+1]

	var res ScoreResult
	if err := json.Unmarshal([]byte(cleaned), &res); err != nil {
		return ScoreResult{}, fmt.Errorf("LLM puan JSON'u çözümlenemedi: %w", err)
	}
	return normalizeResult(res), nil
}

// ParseMultiScoreJSON bir ScoreResult topluluğunu çıkarır ve kanonik FullName anahtarlarına eşler.
func ParseMultiScoreJSON(raw string, expected []ScoreInput) (map[string]ScoreResult, error) {
	cleaned := stripCodeFences(raw)

	var items []ScoreResult

	// Hem {"results": [...]} hem de doğrudan [...] dizisini kabul et.
	objStart := strings.Index(cleaned, "{")
	arrStart := strings.Index(cleaned, "[")

	if arrStart >= 0 && (objStart < 0 || arrStart < objStart) {
		arrEnd := strings.LastIndex(cleaned, "]")
		if arrEnd > arrStart {
			if err := json.Unmarshal([]byte(cleaned[arrStart:arrEnd+1]), &items); err != nil {
				return nil, fmt.Errorf("LLM toplu dizisi çözümlenemedi: %w", err)
			}
		}
	} else if objStart >= 0 {
		objEnd := strings.LastIndex(cleaned, "}")
		if objEnd > objStart {
			var wrapper struct {
				Results []ScoreResult `json:"results"`
			}
			if err := json.Unmarshal([]byte(cleaned[objStart:objEnd+1]), &wrapper); err != nil {
				return nil, fmt.Errorf("LLM toplu nesnesi çözümlenemedi: %w", err)
			}
			items = wrapper.Results
		}
	}

	if len(items) == 0 {
		return nil, fmt.Errorf("LLM çıktısında toplu sonuç bulunamadı")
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
			// Model full_name büyük/küçük harfini veya önekini bozduysa konumsal fallback uygula
			exactName := expected[i].FullName
			norm.FullName = exactName
			out[exactName] = norm
		}
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("toplu yanıt beklenen depo adlarının hiçbiriyle eşleşmedi")
	}
	return out, nil
}
