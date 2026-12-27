package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

const (
	maxTasteSamples    = 5
	maxTasteLangWeight = 6.0
	maxTasteTagWeight  = 4.0
	maxTasteTotalAdj   = 12.0
)

// TasteSample is a compact representation of a bookmarked or dismissed repository
// used for few-shot LLM scoring calibration.
type TasteSample struct {
	FullName string
	Language string
	Category string
	Tags     []string
	Summary  string
	Status   string
}

// TasteProfile summarizes a user's local bookmark and dismiss signals.
type TasteProfile struct {
	Liked          []TasteSample
	Disliked       []TasteSample
	LanguageScores map[string]float64
	TopicScores    map[string]float64
	TotalBookmarks int
	TotalDismissed int
}

// HasSignals reports whether any bookmark or dismiss history is present.
func (p TasteProfile) HasSignals() bool {
	return p.TotalBookmarks > 0 || p.TotalDismissed > 0
}

// ScoreAdjustment returns a bounded rank/balanced adjustment in [-12, +12]
// derived from the user's past bookmark and dismiss decisions.
func (p TasteProfile) ScoreAdjustment(lang string, topics, llmTags []string) float64 {
	if !p.HasSignals() {
		return 0
	}
	var adj float64
	if l := strings.ToLower(strings.TrimSpace(lang)); l != "" {
		adj += p.LanguageScores[l]
	}
	seen := make(map[string]struct{}, len(topics)+len(llmTags))
	addTag := func(raw string) {
		t := strings.ToLower(strings.TrimSpace(raw))
		if t == "" {
			return
		}
		if _, dup := seen[t]; dup {
			return
		}
		seen[t] = struct{}{}
		adj += p.TopicScores[t]
	}
	for _, t := range topics {
		addTag(t)
	}
	for _, t := range llmTags {
		addTag(t)
	}
	return clampFloat(adj, -maxTasteTotalAdj, maxTasteTotalAdj)
}

// PromptBlock formats recent liked and dismissed examples as a compact few-shot calibration block.
func (p TasteProfile) PromptBlock() string {
	if len(p.Liked) == 0 && len(p.Disliked) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("PERSONAL TASTE CALIBRATION (learned locally from the user's bookmarks & dismissals):\n")
	if len(p.Liked) > 0 {
		b.WriteString("Liked (bookmarked):\n")
		for _, s := range p.Liked {
			b.WriteString(formatTasteLine(s))
		}
	}
	if len(p.Disliked) > 0 {
		b.WriteString("Passed on (dismissed):\n")
		for _, s := range p.Disliked {
			b.WriteString(formatTasteLine(s))
		}
	}
	b.WriteString("Use these examples to subtly calibrate relevance (+/-1 point when clearly aligned or mismatched), while still honoring the strict rubric ceilings and rewarding extraordinary novelty.\n")
	return b.String()
}

func formatTasteLine(s TasteSample) string {
	meta := s.Language
	if s.Category != "" {
		if meta != "" {
			meta += "/" + s.Category
		} else {
			meta = s.Category
		}
	}
	if meta == "" {
		meta = "Other"
	}
	line := fmt.Sprintf("- %s [%s]", s.FullName, meta)
	if len(s.Tags) > 0 {
		line += " (" + strings.Join(s.Tags, ", ") + ")"
	}
	if sum := strings.TrimSpace(s.Summary); sum != "" {
		if r := []rune(sum); len(r) > 90 {
			sum = string(r[:89]) + "…"
		}
		line += ": " + sum
	}
	return line + "\n"
}

// LoadTasteProfile builds a local TasteProfile from recent bookmarked and dismissed repositories.
func (s *Store) LoadTasteProfile(ctx context.Context) (TasteProfile, error) {
	const q = `
SELECT full_name, language, llm_category, llm_summary, description,
       topics_json, llm_tags_json, status
FROM repos
WHERE is_noise = 0 AND status IN (?, ?)
ORDER BY last_seen_at DESC
LIMIT 1000`

	rows, err := s.db.QueryContext(ctx, q, StatusBookmarked, StatusDismissed)
	if err != nil {
		return TasteProfile{}, fmt.Errorf("failed to load taste profile: %w", err)
	}
	defer func() { _ = rows.Close() }()

	prof := TasteProfile{
		LanguageScores: make(map[string]float64),
		TopicScores:    make(map[string]float64),
	}

	for rows.Next() {
		var fullName, lang, cat, summary, desc, topicsJSON, tagsJSON, status string
		if err := rows.Scan(&fullName, &lang, &cat, &summary, &desc, &topicsJSON, &tagsJSON, &status); err != nil {
			return TasteProfile{}, fmt.Errorf("failed to scan taste row: %w", err)
		}

		var topics, llmTags []string
		_ = json.Unmarshal([]byte(topicsJSON), &topics)
		_ = json.Unmarshal([]byte(tagsJSON), &llmTags)

		langDelta := 1.5
		tagDelta := 1.0
		if status == StatusDismissed {
			langDelta = -1.5
			tagDelta = -1.0
			prof.TotalDismissed++
		} else {
			prof.TotalBookmarks++
		}

		if l := strings.ToLower(strings.TrimSpace(lang)); l != "" {
			prof.LanguageScores[l] = clampFloat(prof.LanguageScores[l]+langDelta, -maxTasteLangWeight, maxTasteLangWeight)
		}
		seen := make(map[string]struct{}, len(topics)+len(llmTags))
		for _, list := range [][]string{topics, llmTags} {
			for _, raw := range list {
				t := strings.ToLower(strings.TrimSpace(raw))
				if t == "" {
					continue
				}
				if _, dup := seen[t]; dup {
					continue
				}
				seen[t] = struct{}{}
				prof.TopicScores[t] = clampFloat(prof.TopicScores[t]+tagDelta, -maxTasteTagWeight, maxTasteTagWeight)
			}
		}

		sampleSummary := strings.TrimSpace(summary)
		if sampleSummary == "" {
			sampleSummary = strings.TrimSpace(desc)
		}
		sampleTags := llmTags
		if len(sampleTags) == 0 {
			sampleTags = topics
		}
		if len(sampleTags) > 4 {
			sampleTags = sampleTags[:4]
		}
		sample := TasteSample{
			FullName: fullName,
			Language: lang,
			Category: cat,
			Tags:     sampleTags,
			Summary:  sampleSummary,
			Status:   status,
		}
		if status == StatusBookmarked && len(prof.Liked) < maxTasteSamples {
			prof.Liked = append(prof.Liked, sample)
		} else if status == StatusDismissed && len(prof.Disliked) < maxTasteSamples {
			prof.Disliked = append(prof.Disliked, sample)
		}
	}
	if err := rows.Err(); err != nil {
		return TasteProfile{}, fmt.Errorf("error iterating taste rows: %w", err)
	}
	return prof, nil
}

func clampFloat(v, minV, maxV float64) float64 {
	return math.Max(minV, math.Min(maxV, v))
}
