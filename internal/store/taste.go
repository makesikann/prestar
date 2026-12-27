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
	maxTasteLangWeight = 3.0
	maxTasteTagWeight  = 2.0
	maxTasteTotalAdj   = 6.0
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
	Score    int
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

// ScoreAdjustment returns a bounded rank/balanced adjustment in [-6, +6]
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
	b.WriteString("Use these diverse examples only as a gentle tie-breaker (+/-0.5 to 1 point when clearly aligned or mismatched). Never penalize genuinely novel domains outside these examples; preserve cross-domain diversity and strict rubric ceilings.\n")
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
       topics_json, llm_tags_json, status, llm_score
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

	var likedCandidates []TasteSample
	var dislikedCandidates []TasteSample

	for rows.Next() {
		var fullName, lang, cat, summary, desc, topicsJSON, tagsJSON, status string
		var score int
		if err := rows.Scan(&fullName, &lang, &cat, &summary, &desc, &topicsJSON, &tagsJSON, &status, &score); err != nil {
			return TasteProfile{}, fmt.Errorf("failed to scan taste row: %w", err)
		}

		var topics, llmTags []string
		_ = json.Unmarshal([]byte(topicsJSON), &topics)
		_ = json.Unmarshal([]byte(tagsJSON), &llmTags)

		// Gentle per-item deltas prevent any single browsing session from creating an echo chamber.
		langDelta := 0.75
		tagDelta := 0.5
		if status == StatusDismissed {
			langDelta = -0.75
			tagDelta = -0.5
			prof.TotalDismissed++
		} else {
			prof.TotalBookmarks++
		}

		if l := strings.ToLower(strings.TrimSpace(lang)); l != "" {
			prof.LanguageScores[l] += langDelta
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
				prof.TopicScores[t] += tagDelta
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
			Score:    score,
		}
		if status == StatusBookmarked {
			likedCandidates = append(likedCandidates, sample)
		} else {
			dislikedCandidates = append(dislikedCandidates, sample)
		}
	}
	if err := rows.Err(); err != nil {
		return TasteProfile{}, fmt.Errorf("error iterating taste rows: %w", err)
	}

	// Clamp once after accumulating all rows so older minorities cannot cancel a newer majority.
	for l, v := range prof.LanguageScores {
		prof.LanguageScores[l] = clampFloat(v, -maxTasteLangWeight, maxTasteLangWeight)
	}
	for t, v := range prof.TopicScores {
		prof.TopicScores[t] = clampFloat(v, -maxTasteTagWeight, maxTasteTagWeight)
	}

	prof.Liked = pickDiverseSamples(likedCandidates, maxTasteSamples)
	prof.Disliked = pickDiverseSamples(dislikedCandidates, maxTasteSamples)
	return prof, nil
}

// pickDiverseSamples selects up to maxCount high-signal, cross-domain examples so a single
// browsing session in one language/category never dominates the LLM calibration block.
func pickDiverseSamples(candidates []TasteSample, maxCount int) []TasteSample {
	if len(candidates) <= maxCount {
		return candidates
	}
	// Prefer scored items with summaries first, preserving recency order among ties.
	ordered := make([]TasteSample, len(candidates))
	copy(ordered, candidates)
	for i := 1; i < len(ordered); i++ {
		cur := ordered[i]
		j := i - 1
		for j >= 0 && samplePriority(cur) > samplePriority(ordered[j]) {
			ordered[j+1] = ordered[j]
			j--
		}
		ordered[j+1] = cur
	}

	picked := make([]TasteSample, 0, maxCount)
	used := make([]bool, len(ordered))
	seenCat := make(map[string]bool)
	seenLang := make(map[string]bool)
	seenPair := make(map[string]bool)

	norm := func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

	// Pass 1: completely fresh category AND language.
	for i, s := range ordered {
		if len(picked) >= maxCount {
			break
		}
		c, l := norm(s.Category), norm(s.Language)
		if !seenCat[c] && !seenLang[l] {
			picked = append(picked, s)
			used[i] = true
			seenCat[c] = true
			seenLang[l] = true
			seenPair[c+"|"+l] = true
		}
	}
	// Pass 2: unseen (category, language) pair.
	for i, s := range ordered {
		if len(picked) >= maxCount {
			break
		}
		if used[i] {
			continue
		}
		pair := norm(s.Category) + "|" + norm(s.Language)
		if !seenPair[pair] {
			picked = append(picked, s)
			used[i] = true
			seenPair[pair] = true
		}
	}
	// Pass 3: fill remaining slots with highest-signal entries.
	for i, s := range ordered {
		if len(picked) >= maxCount {
			break
		}
		if !used[i] {
			picked = append(picked, s)
		}
	}
	return picked
}

func samplePriority(s TasteSample) int {
	p := s.Score * 10
	if s.Summary != "" {
		p += 5
	}
	if len(s.Tags) > 0 {
		p += 2
	}
	return p
}

func clampFloat(v, minV, maxV float64) float64 {
	return math.Max(minV, math.Min(maxV, v))
}
