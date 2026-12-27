package llm

import (
	"context"
	"strings"
	"time"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/i18n"
)

// ProbeResult canlı uçtan uca LLM hedef sağlık kontrolünün sonucunu tutar.
type ProbeResult struct {
	Target   config.FallbackTarget
	OK       bool
	Latency  time.Duration
	Score    int
	Category string
	Error    string
}

// ProbeTarget uç nokta bağlantısını, kimlik doğrulamayı, model geçerliliğini ve JSON şema ayrıştırmasını
// doğrulamak için hafif (~100 token) bir uçtan uca yapılandırılmış JSON puanlama isteği gönderir.
func ProbeTarget(ctx context.Context, t config.FallbackTarget) ProbeResult {
	probeCtx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()

	scorer := NewTargetScorer(t, true)
	start := time.Now()
	res, err := scorer.Score(probeCtx, ScoreInput{
		FullName:      "prestar/api-healthcheck",
		Description:   "Lightweight API health check probe for prestar CLI",
		Language:      "Go",
		LicenseSPDX:   "MIT",
		Stars:         42,
		HasCI:         true,
		HasRelease:    true,
		CleanedReadme: "# api-healthcheck\nMinimal Go CLI tool verifying LLM structured JSON connectivity.",
		RadarName:     "devtools-cli",
		SummaryLang:   i18n.Lang(),
	})
	latency := time.Since(start)

	if err != nil {
		msg := strings.TrimSpace(err.Error())
		if runes := []rune(msg); len(runes) > 120 {
			msg = string(runes[:119]) + "…"
		}
		return ProbeResult{
			Target:  t,
			OK:      false,
			Latency: latency,
			Error:   msg,
		}
	}

	return ProbeResult{
		Target:   t,
		OK:       true,
		Latency:  latency,
		Score:    res.Score,
		Category: res.Category,
	}
}
