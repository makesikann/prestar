package github

import (
	"fmt"
	"strings"
	"time"

	"github.com/makesikann/prestar/internal/config"
)

const (
	maxBooleanOperators = 5 // GitHub Arama, (OR + NOT) sayısı 5'i aşarsa sessizce 0 sonuç döndürür.
	maxServerNotTerms   = 2 // GraphQL'e en fazla 2 NOT terimi eklenir; kalanların tümünü Go filtresi uygular.
)

// BuildSearchQueries, bir radar için bir veya daha fazla GitHub arama sorgusu oluşturur.
// OR ve NOT operatörleri toplamında GitHub'ın 5 mantıksal operatör sınırına kesinlikle uyar.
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

	// Sunucu tarafı NOT terimlerini yalnızca en az bir pozitif terim bulunduğunda ekle.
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

	// Sorgu parçası başına izin verilen kalan OR operatörü = 5 - len(notParts).
	// N pozitif terim (N - 1) OR operatörü gerektirdiğinden maxChunkTerms = (5 - len(notParts)) + 1.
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
