package github

import (
	"fmt"
	"strings"
	"time"

	"github.com/makesikann/prestar/internal/config"
)

const maxORTermsPerQuery = 6 // GitHub Search allows at most 5 OR operators per query.

// BuildSearchQueries builds one or more GitHub search query strings for a radar.
// If keywords+topics exceed 6 terms, they are chunked to stay within GitHub's 5-OR limit.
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
		k := strings.TrimSpace(kw)
		if k == "" {
			continue
		}
		if strings.ContainsAny(k, " \t") {
			terms = append(terms, fmt.Sprintf(`"%s"`, k))
		} else {
			terms = append(terms, k)
		}
	}

	baseStr := strings.Join(base, " ")
	if len(terms) == 0 {
		return []string{baseStr + " sort:updated-desc"}
	}
	if len(terms) == 1 {
		return []string{baseStr + " " + terms[0]}
	}

	var queries []string
	for i := 0; i < len(terms); i += maxORTermsPerQuery {
		end := i + maxORTermsPerQuery
		if end > len(terms) {
			end = len(terms)
		}
		chunk := terms[i:end]
		if len(chunk) == 1 {
			queries = append(queries, baseStr+" "+chunk[0])
		} else {
			queries = append(queries, baseStr+" ("+strings.Join(chunk, " OR ")+")")
		}
	}
	return queries
}
