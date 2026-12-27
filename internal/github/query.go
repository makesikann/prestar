package github

import (
	"fmt"
	"strings"
	"time"

	"github.com/makesikann/prestar/internal/config"
)

const (
	maxBooleanOperators = 5 // GitHub Search silently returns 0 results if (OR + NOT) exceeds 5.
	maxServerNotTerms   = 2 // At most 2 NOT terms are sent to GraphQL; Go filtering applies the rest.
)

// BuildSearchQueries builds one or more GitHub search queries for a radar.
// Strictly respects GitHub's 5 boolean operator limit across OR and NOT operators.
func BuildSearchQueries(r config.RadarConfig, now time.Time) []string {
	var base []string
	base = append(base, "fork:false", "archived:false")

	if stars := strings.TrimSpace(r.Stars); stars != "" {
		base = append(base, "stars:"+stars)
	}
	if r.PushedWithinDays > 0 {
		since := now.UTC().AddDate(0, 0, -r.PushedWithinDays).Format("2006-01-02")
		base = append(base, "pushed:>="+since)
	}
	if r.CreatedWithinDays > 0 {
		since := now.UTC().AddDate(0, 0, -r.CreatedWithinDays).Format("2006-01-02")
		base = append(base, "created:>="+since)
	}
	if r.GoodFirstIssues {
		base = append(base, "good-first-issues:>0")
	}
	if r.HelpWantedIssues {
		base = append(base, "help-wanted-issues:>0")
	}

	for _, lang := range r.Languages {
		l := strings.TrimSpace(lang)
		if l == "" {
			continue
		}
		if strings.ContainsAny(l, " \t") {
			base = append(base, fmt.Sprintf(`language:"%s"`, l))
		} else {
			base = append(base, "language:"+l)
		}
	}

	var terms []string
	for _, topic := range r.Topics {
		t := strings.TrimSpace(topic)
		if t != "" {
			terms = append(terms, "topic:"+t)
		}
	}
	for _, kw := range r.Keywords {
		k := formatTerm(kw)
		if k != "" {
			terms = append(terms, k)
		}
	}

	sortQual := resolveSortQualifier(r.SearchSort, len(terms) == 0)
	baseStr := strings.Join(base, " ")

	if len(terms) == 0 {
		if sortQual != "" {
			return []string{baseStr + " " + sortQual}
		}
		return []string{baseStr}
	}

	// Only append server-side NOT terms when at least one positive term is present.
	var notParts []string
	for _, ex := range r.ExcludeKeywords {
		if len(notParts) >= maxServerNotTerms {
			break
		}
		formatted := formatTerm(ex)
		if formatted != "" {
			notParts = append(notParts, "NOT "+formatted)
		}
	}
	notSuffix := ""
	if len(notParts) > 0 {
		notSuffix = " " + strings.Join(notParts, " ")
	}
	sortSuffix := ""
	if sortQual != "" {
		sortSuffix = " " + sortQual
	}

	// Remaining OR operators allowed per query chunk = 5 - len(notParts).
	// N positive terms require (N - 1) OR operators, so maxChunkTerms = (5 - len(notParts)) + 1.
	maxChunkTerms := (maxBooleanOperators - len(notParts)) + 1
	if maxChunkTerms < 1 {
		maxChunkTerms = 1
	}

	var queries []string
	for i := 0; i < len(terms); i += maxChunkTerms {
		end := i + maxChunkTerms
		if end > len(terms) {
			end = len(terms)
		}
		chunk := terms[i:end]
		var termExpr string
		if len(chunk) == 1 {
			termExpr = chunk[0]
		} else {
			termExpr = "(" + strings.Join(chunk, " OR ") + ")"
		}
		queries = append(queries, baseStr+" "+termExpr+notSuffix+sortSuffix)
	}
	return queries
}

func formatTerm(raw string) string {
	k := strings.TrimSpace(raw)
	if k == "" {
		return ""
	}
	if strings.ContainsAny(k, " \t") {
		return fmt.Sprintf(`"%s"`, k)
	}
	return k
}

func resolveSortQualifier(searchSort string, noPositiveTerms bool) string {
	switch strings.ToLower(strings.TrimSpace(searchSort)) {
	case "stars", "stars-desc":
		return "sort:stars-desc"
	case "updated", "updated-desc":
		return "sort:updated-desc"
	case "best-match", "relevance":
		return ""
	default:
		if noPositiveTerms {
			return "sort:updated-desc"
		}
		return ""
	}
}
