package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/i18n"
)

var stockDefaults = map[string]string{
	"gemini":    "gemini-3.5-flash-lite",
	"openai":    "gpt-4o-mini",
	"groq":      "openai/gpt-oss-120b",
	"anthropic": "claude-haiku-5-5",
	"ollama":    "qwen2.5:7b",
}

// HTTPStatusError bir LLM sağlayıcısından gelen 2xx dışı HTTP yanıtını temsil eder.
type HTTPStatusError struct {
	StatusCode int
	Body       string
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("LLM HTTP %d: %s", e.StatusCode, e.Body)
}

// ResolveModel yapılandırılmış modeli döndürür; boşsa veya başka bir sağlayıcının
// varsayılan modeline ayarlıysa bu sağlayıcının varsayılan modelini döndürür.
func ResolveModel(provider, configuredModel string) string {
	p := strings.ToLower(strings.TrimSpace(provider))
	m := strings.TrimSpace(configuredModel)
	if m == "" {
		return stockDefaults[p]
	}
	// Treat legacy retired stock defaults as foreign when switching providers.
	legacyDefaults := map[string]string{
		"gemini-2.5-flash":        "gemini",
		"llama-3.3-70b-versatile": "groq",
		"claude-3-5-haiku-latest": "anthropic",
	}
	if owner, ok := legacyDefaults[m]; ok && owner != p {
		if def, ok := stockDefaults[p]; ok {
			return def
		}
	}
	for otherP, otherDefault := range stockDefaults {
		if otherP != p && m == otherDefault {
			if def, ok := stockDefaults[p]; ok {
				return def
			}
		}
	}
	return m
}

// NewScorer Config üzerinden 3 boyutlu FallbackScorer oluşturur (forceNoLLM true ise NoopScorer döner).
func NewScorer(cfg *config.Config, forceNoLLM bool) (Scorer, error) {
	scorer, autoNoLLM, err := NewScorerOrNoop(cfg, forceNoLLM)
	if err != nil {
		return nil, err
	}
	if autoNoLLM {
		provider := strings.ToLower(strings.TrimSpace(cfg.LLM.Provider))
		return nil, fmt.Errorf(i18n.T(
			"%s API key not found: add a key via 'prestar config' TUI or 'prestar config add-key %s <KEY>'",
			"%s API anahtarı bulunamadı: 'prestar config' TUI ekranından veya 'prestar config add-key %s <KEY>' ile anahtar ekleyin",
		), provider, provider)
	}
	return scorer, nil
}

// NewScorerOrNoop Config üzerinden 3 boyutlu FallbackScorer oluşturur; bulut API anahtarı veya
// erişilebilir yerel Ollama yapılandırılmadığında zarifçe NoopScorer'a (autoNoLLM=true) düşer.
func NewScorerOrNoop(cfg *config.Config, forceNoLLM bool) (Scorer, bool, error) {
	if forceNoLLM || cfg == nil {
		return NoopScorer{}, false, nil
	}
	provider := strings.ToLower(strings.TrimSpace(cfg.LLM.Provider))
	if provider == "" || provider == "none" {
		return NoopScorer{}, false, nil
	}
	switch provider {
	case "gemini", "openai", "groq", "ollama", "anthropic":
	default:
		return nil, false, fmt.Errorf(i18n.T("unsupported LLM provider: %q", "desteklenmeyen LLM sağlayıcısı: %q"), provider)
	}

	chain := cfg.BuildFallbackChain()

	// Yerel Ollama yalnızca ikincil fallback ise ve erişilemiyorsa ele (tarama sırasında gereksiz yoklamayı önler).
	var active []config.FallbackTarget
	hasCloudTarget := false
	for _, t := range chain {
		if t.Provider != "ollama" {
			hasCloudTarget = true
			active = append(active, t)
			continue
		}
		if provider == "ollama" || isOllamaReachable(t.BaseURL) {
			active = append(active, t)
		}
	}

	if len(active) == 0 && !hasCloudTarget {
		return NoopScorer{}, true, nil
	}
	return NewFallbackScorer(active), false, nil
}

// GeminiScorer v1beta üzerinde Google Gemini/Gemma generateContent uç noktasını çağırır.
type GeminiScorer struct {
	APIKey     string
	Model      string
	BaseURL    string
	HTTPClient *http.Client
	FastFail   bool
}

func (g *GeminiScorer) Name() string { return "gemini" }

func (g *GeminiScorer) isGemmaModel() bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(g.Model)), "gemma-")
}

func trimForGemma16K(in ScoreInput) ScoreInput {
	const gemmaMaxReadmeRunes = 900
	if runes := []rune(in.CleanedReadme); len(runes) > gemmaMaxReadmeRunes {
		in.CleanedReadme = string(runes[:gemmaMaxReadmeRunes]) + "\n...[16k-tpm-trimmed]"
	}
	return in
}

func (g *GeminiScorer) Score(ctx context.Context, in ScoreInput) (ScoreResult, error) {
	if g.isGemmaModel() {
		in = trimForGemma16K(in)
	}
	text, err := g.complete(ctx, buildSystemPrompt(in.SummaryLang), buildUserPrompt(in))
	if err != nil {
		return ScoreResult{}, err
	}
	return ParseScoreJSON(text)
}

func (g *GeminiScorer) ScoreMulti(ctx context.Context, inputs []ScoreInput) (map[string]ScoreResult, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if len(inputs) == 1 {
		res, err := g.Score(ctx, inputs[0])
		if err != nil {
			return nil, err
		}
		return map[string]ScoreResult{inputs[0].FullName: res}, nil
	}
	prepared := inputs
	if g.isGemmaModel() {
		prepared = make([]ScoreInput, len(inputs))
		for i, in := range inputs {
			prepared[i] = trimForGemma16K(in)
		}
	}
	text, err := g.complete(ctx, buildBatchSystemPrompt(prepared[0].SummaryLang, len(prepared)), buildBatchUserPrompt(prepared))
	if err != nil {
		return nil, err
	}
	return ParseMultiScoreJSON(text, prepared)
}

func (g *GeminiScorer) complete(ctx context.Context, sysPrompt, userPrompt string) (string, error) {
	endpointURL := fmt.Sprintf("%s/models/%s:generateContent", strings.TrimRight(g.BaseURL, "/"), g.Model)
	headers := map[string]string{
		"x-goog-api-key": g.APIKey,
	}
	var body map[string]any
	if g.isGemmaModel() {
		// v1beta üzerindeki Gemma modelleri talimatlar kullanıcı içeriğine gömülü ve responseMimeType olmadan en iyi çalışır.
		body = map[string]any{
			"contents": []map[string]any{
				{
					"role":  "user",
					"parts": []map[string]string{{"text": sysPrompt + "\n\n" + userPrompt}},
				},
			},
			"generationConfig": map[string]any{
				"temperature": 0.15,
			},
		}
	} else {
		body = map[string]any{
			"systemInstruction": map[string]any{
				"parts": []map[string]string{{"text": sysPrompt}},
			},
			"contents": []map[string]any{
				{
					"role":  "user",
					"parts": []map[string]string{{"text": userPrompt}},
				},
			},
			"generationConfig": map[string]any{
				"temperature":      0.15,
				"responseMimeType": "application/json",
			},
		}
	}

	raw, err := postJSONWithRetry(ctx, g.HTTPClient, endpointURL, headers, body, g.FastFail)
	if err != nil {
		return "", err
	}

	var resp struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf(i18n.T("failed to decode gemini response: %w", "gemini yanıtı çözümlenemedi: %w"), err)
	}
	if len(resp.Candidates) == 0 || len(resp.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("%s", i18n.T("empty gemini response", "boş gemini yanıtı"))
	}
	return resp.Candidates[0].Content.Parts[0].Text, nil
}

// OpenAICompatScorer OpenAI, Groq, OpenRouter ve Ollama için /chat/completions uç noktasını çağırır.
type OpenAICompatScorer struct {
	ProviderName string
	APIKey       string
	Model        string
	BaseURL      string
	HTTPClient   *http.Client
	FastFail     bool
}

func (o *OpenAICompatScorer) Name() string { return o.ProviderName }

func (o *OpenAICompatScorer) Score(ctx context.Context, in ScoreInput) (ScoreResult, error) {
	text, err := o.complete(ctx, buildSystemPrompt(in.SummaryLang), buildUserPrompt(in))
	if err != nil {
		return ScoreResult{}, err
	}
	return ParseScoreJSON(text)
}

func (o *OpenAICompatScorer) ScoreMulti(ctx context.Context, inputs []ScoreInput) (map[string]ScoreResult, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if len(inputs) == 1 {
		res, err := o.Score(ctx, inputs[0])
		if err != nil {
			return nil, err
		}
		return map[string]ScoreResult{inputs[0].FullName: res}, nil
	}
	text, err := o.complete(ctx, buildBatchSystemPrompt(inputs[0].SummaryLang, len(inputs)), buildBatchUserPrompt(inputs))
	if err != nil {
		return nil, err
	}
	return ParseMultiScoreJSON(text, inputs)
}

func (o *OpenAICompatScorer) complete(ctx context.Context, sysPrompt, userPrompt string) (string, error) {
	url := strings.TrimRight(o.BaseURL, "/") + "/chat/completions"
	headers := map[string]string{}
	if o.APIKey != "" {
		headers["Authorization"] = "Bearer " + o.APIKey
	}
	body := map[string]any{
		"model":       o.Model,
		"temperature": 0.15,
		"messages": []map[string]string{
			{"role": "system", "content": sysPrompt},
			{"role": "user", "content": userPrompt},
		},
		"response_format": map[string]string{"type": "json_object"},
	}

	raw, err := postJSONWithRetry(ctx, o.HTTPClient, url, headers, body, o.FastFail)
	if err != nil {
		// Bazı OpenAI uyumlu proxy'ler (ör. proxy'lenmiş Gemini/Claude ağ geçitleri) response_format alanını reddeder.
		if httpErr, ok := err.(*HTTPStatusError); ok && httpErr.StatusCode == http.StatusBadRequest &&
			(strings.Contains(strings.ToLower(httpErr.Body), "response_format") || strings.Contains(strings.ToLower(httpErr.Body), "json_object")) {
			delete(body, "response_format")
			raw, err = postJSONWithRetry(ctx, o.HTTPClient, url, headers, body, o.FastFail)
		}
	}
	if err != nil {
		return "", err
	}

	var resp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf(i18n.T("failed to decode %s response: %w", "%s yanıtı çözümlenemedi: %w"), o.ProviderName, err)
	}
	if len(resp.Choices) == 0 {
		return "", fmt.Errorf(i18n.T("empty %s response", "boş %s yanıtı"), o.ProviderName)
	}
	return resp.Choices[0].Message.Content, nil
}

// AnthropicScorer Anthropic /v1/messages uç noktasını çağırır.
type AnthropicScorer struct {
	APIKey     string
	Model      string
	BaseURL    string
	HTTPClient *http.Client
	FastFail   bool
}

func (a *AnthropicScorer) Name() string { return "anthropic" }

func (a *AnthropicScorer) Score(ctx context.Context, in ScoreInput) (ScoreResult, error) {
	text, err := a.complete(ctx, buildSystemPrompt(in.SummaryLang), buildUserPrompt(in), 512)
	if err != nil {
		return ScoreResult{}, err
	}
	return ParseScoreJSON(text)
}

func (a *AnthropicScorer) ScoreMulti(ctx context.Context, inputs []ScoreInput) (map[string]ScoreResult, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if len(inputs) == 1 {
		res, err := a.Score(ctx, inputs[0])
		if err != nil {
			return nil, err
		}
		return map[string]ScoreResult{inputs[0].FullName: res}, nil
	}
	text, err := a.complete(ctx, buildBatchSystemPrompt(inputs[0].SummaryLang, len(inputs)), buildBatchUserPrompt(inputs), 2500)
	if err != nil {
		return nil, err
	}
	return ParseMultiScoreJSON(text, inputs)
}

func (a *AnthropicScorer) complete(ctx context.Context, sysPrompt, userPrompt string, maxTokens int) (string, error) {
	url := strings.TrimRight(a.BaseURL, "/") + "/messages"
	headers := map[string]string{
		"x-api-key":         a.APIKey,
		"anthropic-version": "2023-06-01",
	}
	body := map[string]any{
		"model":       a.Model,
		"max_tokens":  maxTokens,
		"temperature": 0.15,
		"system":      sysPrompt,
		"messages": []map[string]string{
			{"role": "user", "content": userPrompt},
		},
	}

	raw, err := postJSONWithRetry(ctx, a.HTTPClient, url, headers, body, a.FastFail)
	if err != nil {
		return "", err
	}

	var resp struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf(i18n.T("failed to decode anthropic response: %w", "anthropic yanıtı çözümlenemedi: %w"), err)
	}
	if len(resp.Content) == 0 {
		return "", fmt.Errorf("%s", i18n.T("empty anthropic response", "boş anthropic yanıtı"))
	}
	return resp.Content[0].Text, nil
}

func postJSONWithRetry(ctx context.Context, client *http.Client, reqURL string, headers map[string]string, payload any, fastFail bool) ([]byte, error) {
	if client == nil {
		client = &http.Client{Timeout: 75 * time.Second}
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("failed to marshal LLM request: %w", "LLM isteği serileştirilemedi: %w"), err)
	}

	maxAttempts := 3
	if fastFail {
		// Çok hedefli fallback zincirlerinde devre kesicinin anında geçiş yapması için 429/401/403/404 durumunda hemen başarısız ol.
		maxAttempts = 1
	}

	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(attempt*attempt) * 800 * time.Millisecond
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(bodyBytes))
		if err != nil {
			return nil, fmt.Errorf(i18n.T("failed to build LLM request: %w", "LLM isteği oluşturulamadı: %w"), err)
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}

		resp, err := client.Do(req)
		if err != nil {
			var urlErr *url.Error
			if errors.As(err, &urlErr) {
				lastErr = fmt.Errorf(i18n.T("LLM request failed: %s %s: %w", "LLM isteği başarısız oldu: %s %s: %w"), urlErr.Op, redactURL(reqURL), urlErr.Err)
			} else {
				lastErr = fmt.Errorf(i18n.T("LLM request failed: %w", "LLM isteği başarısız oldu: %w"), err)
			}
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = fmt.Errorf(i18n.T("failed to read LLM response: %w", "LLM yanıtı okunamadı: %w"), readErr)
			continue
		}

		statusErr := &HTTPStatusError{
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(string(raw)),
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = statusErr
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, statusErr
		}
		return raw, nil
	}
	return nil, lastErr
}

func redactURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	u.RawQuery = ""
	return u.String()
}
