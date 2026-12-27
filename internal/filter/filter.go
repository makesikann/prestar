package filter

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/github"
)

// RejectReason indicates why a candidate repository was filtered out before LLM scoring.
type RejectReason string

const (
	ReasonNone               RejectReason = ""
	ReasonForkOrArchived     RejectReason = "fork_or_archived"
	ReasonExcludedKeyword    RejectReason = "excluded_keyword"
	ReasonMissingLicense     RejectReason = "missing_license"
	ReasonMissingCIOrRelease RejectReason = "missing_ci_or_release"
	ReasonShortReadme        RejectReason = "short_readme"
)

// Rules configures the pre-LLM Go quality gate.
type Rules struct {
	MinReadmeChars     int
	ReadmeMaxChars     int
	RequireLicense     bool
	RequireCIOrRelease bool
	ExcludeKeywords    []string
}

// RulesForRadar resolves the effective filter rules for a radar profile.
func RulesForRadar(r config.RadarConfig, d config.DefaultsConfig) Rules {
	return Rules{
		MinReadmeChars:     r.EffectiveMinReadmeChars(d),
		ReadmeMaxChars:     r.EffectiveReadmeMaxChars(d),
		RequireLicense:     r.EffectiveRequireLicense(d),
		RequireCIOrRelease: r.EffectiveRequireCIOrRelease(d),
		ExcludeKeywords:    r.ExcludeKeywords,
	}
}

// Decision holds the evaluation result for a single repository.
type Decision struct {
	Passed        bool
	Reason        RejectReason
	CleanedReadme string
	ReadmeRunes   int
}

// FilterStats tracks pre-LLM filter accept/reject counts.
type FilterStats struct {
	Evaluated               int
	Passed                  int
	RejectedForkOrArchived  int
	RejectedExcludedKeyword int
	RejectedNoLicense       int
	RejectedNoCIOrRelease   int
	RejectedShortReadme     int
}

// Record updates aggregate filter counters from a Decision.
func (s *FilterStats) Record(d Decision) {
	s.Evaluated++
	if d.Passed {
		s.Passed++
		return
	}
	switch d.Reason {
	case ReasonForkOrArchived:
		s.RejectedForkOrArchived++
	case ReasonExcludedKeyword:
		s.RejectedExcludedKeyword++
	case ReasonMissingLicense:
		s.RejectedNoLicense++
	case ReasonMissingCIOrRelease:
		s.RejectedNoCIOrRelease++
	case ReasonShortReadme:
		s.RejectedShortReadme++
	}
}

var (
	reBase64DataURI = regexp.MustCompile(`data:image/[^)\s"']+`)
	reHTMLComment   = regexp.MustCompile(`(?s)<!--.*?-->`)
	reMultiNewline  = regexp.MustCompile(`\n{3,}`)
)

// CleanReadme strips noisy base64 data URIs and HTML comments, then truncates safely by rune count.
func CleanReadme(raw string, maxChars int) (string, int) {
	s := strings.ReplaceAll(raw, "\r\n", "\n")
	s = reBase64DataURI.ReplaceAllString(s, "[image]")
	s = reHTMLComment.ReplaceAllString(s, "")
	s = reMultiNewline.ReplaceAllString(s, "\n\n")
	s = strings.TrimSpace(s)

	runes := []rune(s)
	fullRuneCount := len(runes)
	if maxChars > 0 && fullRuneCount > maxChars {
		s = string(runes[:maxChars]) + "\n...[truncated]"
	}
	return s, fullRuneCount
}

// Evaluate applies the strict pre-LLM quality gate to a candidate repository.
func Evaluate(repo github.CandidateRepo, rules Rules) Decision {
	if repo.IsFork || repo.IsArchived {
		return Decision{Passed: false, Reason: ReasonForkOrArchived}
	}

	if len(rules.ExcludeKeywords) > 0 && matchesExcludedKeyword(repo, rules.ExcludeKeywords) {
		return Decision{Passed: false, Reason: ReasonExcludedKeyword}
	}

	if rules.RequireLicense {
		spdx := strings.TrimSpace(repo.LicenseSPDX)
		if spdx == "" || strings.EqualFold(spdx, "NOASSERTION") {
			return Decision{Passed: false, Reason: ReasonMissingLicense}
		}
	}

	if rules.RequireCIOrRelease {
		if !repo.HasCI && !repo.HasRelease {
			return Decision{Passed: false, Reason: ReasonMissingCIOrRelease}
		}
	}

	cleaned, runeCount := CleanReadme(repo.Readme, rules.ReadmeMaxChars)
	if runeCount < rules.MinReadmeChars {
		return Decision{
			Passed:      false,
			Reason:      ReasonShortReadme,
			ReadmeRunes: runeCount,
		}
	}

	return Decision{
		Passed:        true,
		Reason:        ReasonNone,
		CleanedReadme: cleaned,
		ReadmeRunes:   runeCount,
	}
}

func matchesExcludedKeyword(repo github.CandidateRepo, excluded []string) bool {
	haystack := strings.ToLower(repo.FullName + " " + repo.Description + " " + strings.Join(repo.Topics, " "))
	// Prevent HTTP "User-Agent" header mentions from triggering the "agent" exclusion keyword.
	sanitizedForAgent := strings.ReplaceAll(strings.ReplaceAll(haystack, "user-agent", " "), "user agent", " ")

	for _, raw := range excluded {
		kw := strings.ToLower(strings.TrimSpace(raw))
		if kw == "" {
			continue
		}
		target := haystack
		if kw == "agent" {
			target = sanitizedForAgent
		}
		if containsWordToken(target, kw) {
			return true
		}
	}
	return false
}

// containsWordToken checks whether kw appears bounded by non-alphanumeric separators
// (e.g. "playwright-mcp", "ai agent", "mcp/server" match, while "mcp" inside "strcmp" does not).
func containsWordToken(text, kw string) bool {
	if kw == "" || len(text) < len(kw) {
		return false
	}
	start := 0
	for {
		idx := strings.Index(text[start:], kw)
		if idx < 0 {
			return false
		}
		pos := start + idx
		end := pos + len(kw)

		leftOK := true
		if pos > 0 {
			r, _ := utf8.DecodeLastRuneInString(text[:pos])
			leftOK = !isAlphaNumRune(r)
		}
		rightOK := true
		if end < len(text) {
			r, _ := utf8.DecodeRuneInString(text[end:])
			rightOK = !isAlphaNumRune(r)
		}
		if leftOK && rightOK {
			return true
		}
		start = pos + 1
	}
}

func isAlphaNumRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}
