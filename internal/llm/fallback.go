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
	"github.com/makesikann/prestar/internal/i18n"
)

// FallbackStats çalışma zamanı RPD dağılımını ve devre kesici olaylarını tutar.
type FallbackStats struct {
	TotalAttempts      int
	FallbacksTriggered int
	CallsByTarget      map[string]int
	TrippedReasons     map[string]string
}

// SummaryLine istekleri hangi hedeflerin karşıladığını ve devre dışı kalan devre kesicileri tek satırda özetler.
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
			line += fmt.Sprintf(i18n.T(" · fallback: %d transitions", " · fallback: %d geçiş"), s.FallbacksTriggered)
		} else {
			line = fmt.Sprintf(i18n.T("fallback: %d transitions (all targets exhausted)", "fallback: %d geçiş (tüm hedefler tükendi)"), s.FallbacksTriggered)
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
		trippedLine := i18n.T("circuit open: ", "devre dışı: ") + strings.Join(tParts, ", ")
		if line != "" {
			line += " · " + trippedLine
		} else {
			line = trippedLine
		}
	}
	return line
}

// FallbackScorer, eşzamanlı toplu işçiler arasında paylaşılan iş parçacığı güvenli 3 katmanlı
// devre kesici ile 3 boyutlu Kalite-Öncelikli (Sağlayıcı -> Model -> API Anahtarı) fallback zinciri çalıştırır.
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

// NewFallbackScorer sıralı hedef listesinden bir FallbackScorer oluşturur.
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

// NewFallbackScorerWithCustom dışarıdan verilen Scorer örnekleriyle bir FallbackScorer oluşturur (test amaçlı).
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

// NewTargetScorer tek bir FallbackTarget için somut sağlayıcı puanlayıcısını oluşturur.
func NewTargetScorer(t config.FallbackTarget, fastFail bool) Scorer {
	var client *http.Client
	if t.Provider == "ollama" {
		// Kapalı portta 75s beklemek yerine <50ms içinde hata vermek için yerel Ollama'da hızlı 1.5s bağlantı zaman aşımı.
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

// Targets bu FallbackScorer üzerinde yapılandırılmış sıralı matris hedeflerini döndürür.
func (f *FallbackScorer) Targets() []config.FallbackTarget {
	return f.targets
}

// Stats RPD kullanımının ve devre kesici telemetrisinin anlık görüntüsünü döndürür.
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
		return ScoreResult{}, fmt.Errorf("%s", i18n.T("all LLM fallback targets were disabled by the circuit breaker", "tüm LLM fallback hedefleri devre kesici tarafından devre dışı bırakıldı"))
	}
	return ScoreResult{}, fmt.Errorf(i18n.T("entire LLM fallback chain exhausted (%s)", "tüm LLM fallback zinciri tükendi (%s)"), strings.Join(errs, " | "))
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
		return nil, fmt.Errorf("%s", i18n.T("all LLM fallback targets were disabled by the circuit breaker", "tüm LLM fallback hedefleri devre kesici tarafından devre dışı bırakıldı"))
	}
	return nil, fmt.Errorf(i18n.T("entire LLM fallback chain exhausted (%s)", "tüm LLM fallback zinciri tükendi (%s)"), strings.Join(errs, " | "))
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
		f.trippedProvider["ollama"] = i18n.T("connection refused (Ollama offline)", "bağlantı reddedildi (Ollama kapalı)")
		return
	}

	var httpErr *HTTPStatusError
	if errors.As(err, &httpErr) {
		bodyLower := strings.ToLower(httpErr.Body)
		switch {
		case httpErr.StatusCode == http.StatusUnauthorized ||
			(httpErr.StatusCode == http.StatusForbidden && (strings.Contains(bodyLower, "api_key_invalid") || strings.Contains(bodyLower, "invalid api key") || strings.Contains(bodyLower, "permission"))):
			// Model-scoped HTTP 403 permission error should trip only this model, not the entire API key.
			isModelScoped := httpErr.StatusCode == http.StatusForbidden &&
				(strings.Contains(bodyLower, "model") || (t.Model != "" && strings.Contains(bodyLower, strings.ToLower(t.Model))))
			if isModelScoped {
				f.trippedModel[t.Provider+"|"+t.Model] = fmt.Sprintf(i18n.T("HTTP %d model permission denied", "HTTP %d model erişim izni yok"), httpErr.StatusCode)
			} else if t.APIKey != "" {
				// Invalid key -> trip across ALL models for this provider.
				f.trippedKey[t.Provider+"|"+t.APIKey] = fmt.Sprintf(i18n.T("HTTP %d invalid key", "HTTP %d geçersiz anahtar"), httpErr.StatusCode)
			} else {
				f.trippedTarget[targetKey(t)] = fmt.Sprintf("HTTP %d", httpErr.StatusCode)
			}
		case httpErr.StatusCode == http.StatusNotFound ||
			(httpErr.StatusCode == http.StatusBadRequest && (strings.Contains(bodyLower, "not found") || strings.Contains(bodyLower, "not supported") || strings.Contains(bodyLower, "does not exist"))):
			// Unknown/unsupported model -> trip across ALL keys for this provider.
			f.trippedModel[t.Provider+"|"+t.Model] = fmt.Sprintf(i18n.T("HTTP %d model unsupported", "HTTP %d model desteklenmiyor"), httpErr.StatusCode)
		case httpErr.StatusCode == http.StatusTooManyRequests || httpErr.StatusCode >= 500:
			// Quota/RPD/RPM or server error -> trip only this (Provider, Model, Key) bucket.
			f.trippedTarget[targetKey(t)] = fmt.Sprintf(i18n.T("HTTP %d quota/server limit", "HTTP %d kota/sunucu sınırı"), httpErr.StatusCode)
		}
		return
	}

	// Network timeout or connection error -> trip this target for the rest of the run.
	var netErr net.Error
	if errors.As(err, &netErr) || isConnectionRefused(err) {
		f.trippedTarget[targetKey(t)] = i18n.T("network error", "ağ hatası")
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

// isOllamaReachable yerel Ollama'nın dinleyip dinlemediğini kontrol etmek için hızlı 350ms TCP yoklaması yapar.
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
