package llm

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/makesikann/prestar/internal/config"
)

// FallbackStats captures runtime RPD distribution and circuit-breaker events.
type FallbackStats struct {
	TotalAttempts      int
	FallbacksTriggered int
	CallsByTarget      map[string]int
	TrippedReasons     map[string]string
}

// SummaryLine formats a compact 1-line summary of which targets served requests and any tripped circuit-breakers.
func (s FallbackStats) SummaryLine() string {
	if len(s.CallsByTarget) == 0 && s.FallbacksTriggered == 0 && len(s.TrippedReasons) == 0 {
		return ""
	}
	var keys []string
	for k := range s.CallsByTarget {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s: %d", k, s.CallsByTarget[k]))
	}
	line := strings.Join(parts, ", ")
	if s.FallbacksTriggered > 0 {
		if line != "" {
			line += fmt.Sprintf(" · fallback: %d geçiş", s.FallbacksTriggered)
		} else {
			line = fmt.Sprintf("fallback: %d geçiş (tüm hedefler tükendi)", s.FallbacksTriggered)
		}
	}
	if len(s.TrippedReasons) > 0 {
		var tKeys []string
		for k := range s.TrippedReasons {
			tKeys = append(tKeys, k)
		}
		sort.Strings(tKeys)
		var tParts []string
		for _, k := range tKeys {
			tParts = append(tParts, fmt.Sprintf("%s (%s)", k, s.TrippedReasons[k]))
		}
		trippedLine := "devre dışı: " + strings.Join(tParts, ", ")
		if line != "" {
			line += " · " + trippedLine
		} else {
			line = trippedLine
		}
	}
	return line
}

// FallbackScorer executes a 3D Quality-First (Provider -> Model -> API Key) fallback chain
// with a thread-safe 3-tier circuit breaker shared across concurrent batch workers.
type FallbackScorer struct {
	targets  []config.FallbackTarget
	scorers  []Scorer
	mu       sync.RWMutex
	attempts int
	failover int
	byTarget map[string]int

	trippedProvider map[string]string // provider -> reason
	trippedKey      map[string]string // provider|key -> reason
	trippedModel    map[string]string // provider|model -> reason
	trippedTarget   map[string]string // provider|model|key -> reason
}

// NewFallbackScorer constructs a FallbackScorer from an ordered list of targets.
func NewFallbackScorer(targets []config.FallbackTarget) *FallbackScorer {
	fastFail := len(targets) > 1
	scorers := make([]Scorer, len(targets))
	for i, t := range targets {
		scorers[i] = NewTargetScorer(t, fastFail)
	}
	return &FallbackScorer{
		targets:         targets,
		scorers:         scorers,
		byTarget:        make(map[string]int),
		trippedProvider: make(map[string]string),
		trippedKey:      make(map[string]string),
		trippedModel:    make(map[string]string),
		trippedTarget:   make(map[string]string),
	}
}

// NewFallbackScorerWithCustom constructs a FallbackScorer with injected Scorer instances (for testing).
func NewFallbackScorerWithCustom(targets []config.FallbackTarget, scorers []Scorer) *FallbackScorer {
	return &FallbackScorer{
		targets:         targets,
		scorers:         scorers,
		byTarget:        make(map[string]int),
		trippedProvider: make(map[string]string),
		trippedKey:      make(map[string]string),
		trippedModel:    make(map[string]string),
		trippedTarget:   make(map[string]string),
	}
}

// NewTargetScorer builds the concrete provider scorer for a single FallbackTarget.
func NewTargetScorer(t config.FallbackTarget, fastFail bool) Scorer {
	var client *http.Client
	if t.Provider == "ollama" {
		// Fast 1.5s connect timeout for local Ollama so closed port fails in <50ms instead of 75s.
		transport := &http.Transport{
			DialContext: (&net.Dialer{Timeout: 1500 * time.Millisecond}).DialContext,
		}
		client = &http.Client{Timeout: 90 * time.Second, Transport: transport}
	} else {
		client = &http.Client{Timeout: 75 * time.Second}
	}

	switch t.Provider {
	case "gemini":
		return &GeminiScorer{
			APIKey:     t.APIKey,
			Model:      t.Model,
			BaseURL:    t.BaseURL,
			HTTPClient: client,
			FastFail:   fastFail,
		}
	case "anthropic":
		return &AnthropicScorer{
			APIKey:     t.APIKey,
			Model:      t.Model,
			BaseURL:    t.BaseURL,
			HTTPClient: client,
			FastFail:   fastFail,
		}
	default: // openai, groq, ollama
		return &OpenAICompatScorer{
			ProviderName: t.Provider,
			APIKey:       t.APIKey,
			Model:        t.Model,
			BaseURL:      t.BaseURL,
			HTTPClient:   client,
			FastFail:     fastFail,
		}
	}
}

func (f *FallbackScorer) Name() string {
	if len(f.targets) == 0 {
		return "fallback(empty)"
	}
	return fmt.Sprintf("fallback(%d-targets)", len(f.targets))
}

// Targets returns the ordered matrix targets configured on this FallbackScorer.
func (f *FallbackScorer) Targets() []config.FallbackTarget {
	return f.targets
}

// Stats returns a snapshot of RPD usage and circuit-breaker telemetry.
func (f *FallbackScorer) Stats() FallbackStats {
	f.mu.RLock()
	defer f.mu.RUnlock()

	calls := make(map[string]int, len(f.byTarget))
	for k, v := range f.byTarget {
		calls[k] = v
	}
	tripped := make(map[string]string)
	for k, v := range f.trippedProvider {
		tripped["provider:"+k] = v
	}
	for k, v := range f.trippedKey {
		if prov, rawKey, ok := strings.Cut(k, "|"); ok {
			tripped["key:"+prov+"/"+config.MaskSecret(rawKey)] = v
		} else {
			tripped["key:"+config.MaskSecret(k)] = v
		}
	}
	for k, v := range f.trippedModel {
		tripped["model:"+k] = v
	}
	for k, v := range f.trippedTarget {
		tripped["target:"+k] = v
	}
	return FallbackStats{
		TotalAttempts:      f.attempts,
		FallbacksTriggered: f.failover,
		CallsByTarget:      calls,
		TrippedReasons:     tripped,
	}
}

func (f *FallbackScorer) Score(ctx context.Context, in ScoreInput) (ScoreResult, error) {
	var errs []string
	triedAny := false

	for i, t := range f.targets {
		if ctx.Err() != nil {
			return ScoreResult{}, ctx.Err()
		}
		if f.isTripped(t) {
			continue
		}
		if triedAny {
			f.recordFailover()
		}
		triedAny = true
		f.recordAttempt()

		res, err := f.scorers[i].Score(ctx, in)
		if err == nil {
			f.recordSuccess(t)
			return res, nil
		}
		f.tripOnError(t, err)
		errs = append(errs, fmt.Sprintf("%s: %v", t.Label(), err))
	}

	if len(errs) == 0 {
		return ScoreResult{}, fmt.Errorf("tüm LLM fallback hedefleri devre kesici tarafından devre dışı bırakıldı")
	}
	return ScoreResult{}, fmt.Errorf("tüm LLM fallback zinciri tükendi (%s)", strings.Join(errs, " | "))
}

func (f *FallbackScorer) ScoreMulti(ctx context.Context, inputs []ScoreInput) (map[string]ScoreResult, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if len(inputs) == 1 {
		res, err := f.Score(ctx, inputs[0])
		if err != nil {
			return nil, err
		}
		return map[string]ScoreResult{inputs[0].FullName: res}, nil
	}

	var errs []string
	triedAny := false

	for i, t := range f.targets {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if f.isTripped(t) {
			continue
		}
		if triedAny {
			f.recordFailover()
		}
		triedAny = true
		f.recordAttempt()

		var mapped map[string]ScoreResult
		var err error
		if ms, ok := f.scorers[i].(MultiScorer); ok {
			mapped, err = ms.ScoreMulti(ctx, inputs)
		} else {
			mapped = make(map[string]ScoreResult, len(inputs))
			for _, in := range inputs {
				sr, sErr := f.scorers[i].Score(ctx, in)
				if sErr != nil {
					err = sErr
					break
				}
				mapped[in.FullName] = sr
			}
		}

		if err == nil {
			f.recordSuccess(t)
			return mapped, nil
		}
		f.tripOnError(t, err)
		errs = append(errs, fmt.Sprintf("%s: %v", t.Label(), err))
	}

	if len(errs) == 0 {
		return nil, fmt.Errorf("tüm LLM fallback hedefleri devre kesici tarafından devre dışı bırakıldı")
	}
	return nil, fmt.Errorf("tüm LLM fallback zinciri tükendi (%s)", strings.Join(errs, " | "))
}

func (f *FallbackScorer) isTripped(t config.FallbackTarget) bool {
	f.mu.RLock()
	defer f.mu.RUnlock()

	if _, ok := f.trippedProvider[t.Provider]; ok {
		return true
	}
	if t.APIKey != "" {
		if _, ok := f.trippedKey[t.Provider+"|"+t.APIKey]; ok {
			return true
		}
	}
	if _, ok := f.trippedModel[t.Provider+"|"+t.Model]; ok {
		return true
	}
	if _, ok := f.trippedTarget[targetKey(t)]; ok {
		return true
	}
	return false
}

func (f *FallbackScorer) tripOnError(t config.FallbackTarget, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	// Local Ollama unreachable -> trip entire ollama provider immediately.
	if t.Provider == "ollama" && isConnectionRefused(err) {
		f.trippedProvider["ollama"] = "bağlantı reddedildi (Ollama kapalı)"
		return
	}

	var httpErr *HTTPStatusError
	if errors.As(err, &httpErr) {
		bodyLower := strings.ToLower(httpErr.Body)
		switch {
		case httpErr.StatusCode == http.StatusUnauthorized ||
			(httpErr.StatusCode == http.StatusForbidden && (strings.Contains(bodyLower, "api_key_invalid") || strings.Contains(bodyLower, "invalid api key") || strings.Contains(bodyLower, "permission"))):
			// Bad key -> trip across ALL models of this provider!
			if t.APIKey != "" {
				f.trippedKey[t.Provider+"|"+t.APIKey] = fmt.Sprintf("HTTP %d geçersiz anahtar", httpErr.StatusCode)
			} else {
				f.trippedTarget[targetKey(t)] = fmt.Sprintf("HTTP %d", httpErr.StatusCode)
			}
		case httpErr.StatusCode == http.StatusNotFound ||
			(httpErr.StatusCode == http.StatusBadRequest && (strings.Contains(bodyLower, "not found") || strings.Contains(bodyLower, "not supported") || strings.Contains(bodyLower, "does not exist"))):
			// Unknown/unsupported model -> trip across ALL keys of this provider!
			f.trippedModel[t.Provider+"|"+t.Model] = fmt.Sprintf("HTTP %d model desteklenmiyor", httpErr.StatusCode)
		case httpErr.StatusCode == http.StatusTooManyRequests || httpErr.StatusCode >= 500:
			// Quota/RPD/RPM or server error -> trip this specific (Provider, Model, Key) bucket.
			f.trippedTarget[targetKey(t)] = fmt.Sprintf("HTTP %d kota/sunucu sınırı", httpErr.StatusCode)
		}
		return
	}

	// Network timeout or dial error -> trip this target for the rest of the run.
	var netErr net.Error
	if errors.As(err, &netErr) || isConnectionRefused(err) {
		f.trippedTarget[targetKey(t)] = "ağ hatası"
	}
}

func (f *FallbackScorer) recordAttempt() {
	f.mu.Lock()
	f.attempts++
	f.mu.Unlock()
}

func (f *FallbackScorer) recordFailover() {
	f.mu.Lock()
	f.failover++
	f.mu.Unlock()
}

func (f *FallbackScorer) recordSuccess(t config.FallbackTarget) {
	f.mu.Lock()
	f.byTarget[t.Label()]++
	f.mu.Unlock()
}

func targetKey(t config.FallbackTarget) string {
	return fmt.Sprintf("%s|%s|#%d", t.Provider, t.Model, t.KeyIndex)
}

func isConnectionRefused(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "connectex") ||
		strings.Contains(msg, "actively refused") ||
		strings.Contains(msg, "no such host")
}

// isOllamaReachable performs a fast 350ms TCP probe to check if local Ollama is listening.
func isOllamaReachable(rawEndpoint string) bool {
	u, err := url.Parse(strings.TrimSpace(rawEndpoint))
	if err != nil || u.Host == "" {
		return false
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		if u.Scheme == "https" {
			host += ":443"
		} else {
			host += ":80"
		}
	}
	conn, err := net.DialTimeout("tcp", host, 350*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
