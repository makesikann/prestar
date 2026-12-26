package filter

import (
	"regexp"
	"strings"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/github"
)

// RejectReason identifies why a candidate repository was filtered out before LLM scoring.
type RejectReason string

const (
	ReasonNone               RejectReason = ""
	ReasonForkOrArchived     RejectReason = "fork_or_archived"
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
}

// RulesForRadar resolves effective filter rules for a radar profile.
func RulesForRadar(r config.RadarConfig, d config.DefaultsConfig) Rules {
	return Rules{
		MinReadmeChars:     r.EffectiveMinReadmeChars(d),
		ReadmeMaxChars:     r.EffectiveReadmeMaxChars(d),
		RequireLicense:     r.EffectiveRequireLicense(d),
		RequireCIOrRelease: r.EffectiveRequireCIOrRelease(d),
	}
}

// Decision holds the evaluation outcome for a single repository.
type Decision struct {
	Passed        bool
	Reason        RejectReason
	CleanedReadme string
	ReadmeRunes   int
}

// FilterStats tracks pre-LLM filter pass/reject counts.
type FilterStats struct {
	Evaluated              int
	Passed                 int
	RejectedForkOrArchived int
	RejectedNoLicense      int
	RejectedNoCIOrRelease  int
	RejectedShortReadme    int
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

// CleanReadme strips noisy base64 data URIs and HTML comments, then truncates safely by runes.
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
