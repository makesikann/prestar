package i18n

import (
	"os"
	"strings"
	"sync/atomic"
)

const (
	LangEnglish = "english"
	LangTurkish = "turkish"
)

var activeLang atomic.Value

func init() {
	activeLang.Store(LangEnglish)
}

// Normalize maps language aliases ("en", "english", "tr", "turkish", etc.) to canonical names.
// Empty or unrecognized values default to English.
func Normalize(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "tr", "turkish", "tr-tr", "türkçe", "turkce":
		return LangTurkish
	default:
		return LangEnglish
	}
}

// SetLanguage sets the global active UI/output language.
func SetLanguage(lang string) {
	activeLang.Store(Normalize(lang))
}

// ApplyFromConfig sets the global language using PRESTAR_LANG env override if present,
// otherwise falling back to cfgLang (defaulting to English).
func ApplyFromConfig(cfgLang string) string {
	if env := strings.TrimSpace(os.Getenv("PRESTAR_LANG")); env != "" {
		SetLanguage(env)
		return Lang()
	}
	SetLanguage(cfgLang)
	return Lang()
}

// Lang returns the active canonical language ("english" or "turkish").
func Lang() string {
	if v, ok := activeLang.Load().(string); ok && v != "" {
		return v
	}
	return LangEnglish
}

// IsTurkish reports whether Turkish is currently active.
func IsTurkish() bool {
	return Lang() == LangTurkish
}

// T returns tr when Turkish is active, otherwise en.
func T(en, tr string) string {
	if IsTurkish() {
		return tr
	}
	return en
}
