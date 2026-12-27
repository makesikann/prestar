package i18n

import "testing"

func TestNormalizeAndSwitch(t *testing.T) {
	t.Cleanup(func() { SetLanguage(LangEnglish) })

	if got := Normalize(""); got != LangEnglish {
		t.Fatalf("expected english default, got %q", got)
	}
	if got := Normalize("tr"); got != LangTurkish {
		t.Fatalf("expected turkish for 'tr', got %q", got)
	}
	if got := Normalize("Turkish"); got != LangTurkish {
		t.Fatalf("expected turkish for 'Turkish', got %q", got)
	}
	if got := Normalize("en-US"); got != LangEnglish {
		t.Fatalf("expected english for 'en-US', got %q", got)
	}

	SetLanguage("english")
	if got := T("Hello", "Merhaba"); got != "Hello" {
		t.Fatalf("expected English string, got %q", got)
	}

	SetLanguage("tr")
	if !IsTurkish() || T("Hello", "Merhaba") != "Merhaba" {
		t.Fatalf("expected Turkish string when lang=tr")
	}

	t.Setenv("PRESTAR_LANG", "en")
	if got := ApplyFromConfig("turkish"); got != LangEnglish {
		t.Fatalf("expected PRESTAR_LANG=en to override config, got %q", got)
	}
}
