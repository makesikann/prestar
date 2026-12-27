package filter

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/makesikann/prestar/internal/github"
)

func baseCandidate() github.CandidateRepo {
	return github.CandidateRepo{
		FullName:    "makesikann/good-tool",
		LicenseSPDX: "MIT",
		HasCI:       true,
		HasRelease:  false,
		Readme:      strings.Repeat("Açıklama metni ve kurulum adımları. ", 12),
	}
}

func TestEvaluateStrictRules(t *testing.T) {
	rules := Rules{
		MinReadmeChars:     250,
		ReadmeMaxChars:     4000,
		RequireLicense:     true,
		RequireCIOrRelease: true,
	}

	// Valid with CI only
	if d := Evaluate(baseCandidate(), rules); !d.Passed {
		t.Fatalf("expected repo with CI and MIT license to pass, got %+v", d)
	}

	// Valid with Release only
	relOnly := baseCandidate()
	relOnly.HasCI = false
	relOnly.HasRelease = true
	if d := Evaluate(relOnly, rules); !d.Passed {
		t.Fatalf("expected repo with Release and MIT license to pass, got %+v", d)
	}

	// Missing license
	noLic := baseCandidate()
	noLic.LicenseSPDX = ""
	if d := Evaluate(noLic, rules); d.Passed || d.Reason != ReasonMissingLicense {
		t.Fatalf("expected ReasonMissingLicense, got %+v", d)
	}

	// NOASSERTION license
	noAssert := baseCandidate()
	noAssert.LicenseSPDX = "NOASSERTION"
	if d := Evaluate(noAssert, rules); d.Passed || d.Reason != ReasonMissingLicense {
		t.Fatalf("expected ReasonMissingLicense for NOASSERTION, got %+v", d)
	}

	// Missing both CI and Release
	noCI := baseCandidate()
	noCI.HasCI = false
	noCI.HasRelease = false
	if d := Evaluate(noCI, rules); d.Passed || d.Reason != ReasonMissingCIOrRelease {
		t.Fatalf("expected ReasonMissingCIOrRelease, got %+v", d)
	}

	// Short README
	short := baseCandidate()
	short.Readme = "too short"
	if d := Evaluate(short, rules); d.Passed || d.Reason != ReasonShortReadme {
		t.Fatalf("expected ReasonShortReadme, got %+v", d)
	}

	// ExcludeKeywords: rejects MCP/agent hype, preserves "User-Agent" and "strcmp"
	nonAIRules := rules
	nonAIRules.ExcludeKeywords = []string{"mcp", "agent", "claude"}

	mcpRepo := baseCandidate()
	mcpRepo.FullName = "foo/playwright-mcp"
	if d := Evaluate(mcpRepo, nonAIRules); d.Passed || d.Reason != ReasonExcludedKeyword {
		t.Fatalf("expected ReasonExcludedKeyword for playwright-mcp, got %+v", d)
	}

	httpProxy := baseCandidate()
	httpProxy.FullName = "foo/strcmp-proxy"
	httpProxy.Description = "Fast HTTP/3 proxy with custom User-Agent rotation"
	if d := Evaluate(httpProxy, nonAIRules); !d.Passed {
		t.Fatalf("User-Agent and strcmp should NOT trigger mcp/agent exclusion, got %+v", d)
	}
}

func TestCleanReadmeBase64AndUTF8Truncation(t *testing.T) {
	raw := "<!-- comment -->\n![img](data:image/png;base64,AAAAABBBBB)\n" + strings.Repeat("ğüşiöçİ ", 700)
	cleaned, count := CleanReadme(raw, 4000)
	if count <= 4000 {
		t.Fatalf("expected rune count > 4000, got %d", count)
	}
	if strings.Contains(cleaned, "AAAAABBBBB") || strings.Contains(cleaned, "<!-- comment -->") {
		t.Fatalf("expected base64 and HTML comment to be stripped")
	}
	if !strings.HasSuffix(cleaned, "\n...[truncated]") {
		t.Fatalf("expected truncated suffix")
	}
	if !utf8.ValidString(cleaned) {
		t.Fatalf("cleaned README is not valid UTF-8")
	}
}

func TestContainsWordTokenUTF8Boundaries(t *testing.T) {
	// Adjacent multi-byte UTF-8 letters (Turkish, Cyrillic, CJK) must NOT be treated as separators.
	if containsWordToken("veri agentı", "agent") {
		t.Fatalf("expected 'agent' not to match when followed by Turkish 'ı'")
	}
	if containsWordToken("ğagent aracı", "agent") {
		t.Fatalf("expected 'agent' not to match when preceded by Turkish 'ğ'")
	}
	if containsWordToken("проagent", "agent") || containsWordToken("agentд", "agent") {
		t.Fatalf("expected 'agent' not to match adjacent Cyrillic letters")
	}
	if containsWordToken("工具agent", "agent") || containsWordToken("agentツール", "agent") {
		t.Fatalf("expected 'agent' not to match adjacent CJK characters")
	}

	// Non-alphanumeric separators around UTF-8 text must still match.
	for _, text := range []string{"türkçe agent aracı", "yapay-agent", "прокси/agent", "agent：tool"} {
		if !containsWordToken(text, "agent") {
			t.Fatalf("expected 'agent' to match in %q", text)
		}
	}
}
