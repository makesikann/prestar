package filter

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/github"
)

// RejectReason, aday bir deponun LLM puanlamasından önce neden elendiğini belirtir.
type RejectReason string

const (
	ReasonNone               RejectReason = ""
	ReasonForkOrArchived     RejectReason = "fork_or_archived"
	ReasonExcludedKeyword    RejectReason = "excluded_keyword"
	ReasonMissingLicense     RejectReason = "missing_license"
	ReasonMissingCIOrRelease RejectReason = "missing_ci_or_release"
	ReasonShortReadme        RejectReason = "short_readme"
)

// Rules, LLM öncesi Go kalite kapısını yapılandırır.
type Rules struct {
	MinReadmeChars     int
	ReadmeMaxChars     int
	RequireLicense     bool
	RequireCIOrRelease bool
	ExcludeKeywords    []string
}

// RulesForRadar, bir radar profili için geçerli filtre kurallarını çözümler.
func RulesForRadar(r config.RadarConfig, d config.DefaultsConfig) Rules {
	return Rules{
		MinReadmeChars:     r.EffectiveMinReadmeChars(d),
		ReadmeMaxChars:     r.EffectiveReadmeMaxChars(d),
		RequireLicense:     r.EffectiveRequireLicense(d),
		RequireCIOrRelease: r.EffectiveRequireCIOrRelease(d),
		ExcludeKeywords:    r.ExcludeKeywords,
	}
}

// Decision, tek bir depo için değerlendirme sonucunu tutar.
type Decision struct {
	Passed        bool
	Reason        RejectReason
	CleanedReadme string
	ReadmeRunes   int
}

// FilterStats, LLM öncesi filtre kabul/ret sayılarını takip eder.
type FilterStats struct {
	Evaluated               int
	Passed                  int
	RejectedForkOrArchived  int
	RejectedExcludedKeyword int
	RejectedNoLicense       int
	RejectedNoCIOrRelease   int
	RejectedShortReadme     int
}

// Record, bir Decision sonucuna göre toplam filtre sayaçlarını günceller.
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

// CleanReadme, gürültülü base64 veri URI'lerini ve HTML yorumlarını temizler, ardından rune bazlı güvenli şekilde kırpar.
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

// Evaluate, aday bir depoya sıkı LLM öncesi kalite kapısını uygular.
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
	// HTTP "User-Agent" başlığı geçişlerinin "agent" dışlama kelimesini tetiklemesini önle.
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

// containsWordToken, kw kelimesinin alfanümerik olmayan ayraçlarla sınırlı geçip geçmediğini kontrol eder
// (ör. "playwright-mcp", "ai agent", "mcp/server" eşleşirken "strcmp" içindeki "mcp" eşleşmez).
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

		leftOK := pos == 0 || !isAlphaNumByte(text[pos-1])
		rightOK := end == len(text) || !isAlphaNumByte(text[end])
		if leftOK && rightOK {
			return true
		}
		start = pos + 1
	}
}

func isAlphaNumByte(b byte) bool {
	r := rune(b)
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}
