package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/makesikann/prestar/internal/config"
)

var stockDefaults = map[string]string{
	"gemini":    "gemini-2.5-flash",
	"openai":    "gpt-4o-mini",
	"groq":      "llama-3.3-70b-versatile",
	"anthropic": "claude-3-5-haiku-latest",
	"ollama":    "qwen2.5:7b",
}

// ResolveModel returns the configured model or the provider's stock default if empty
// or still set to another provider's stock default.
func ResolveModel(provider, configuredModel string) string {
	p := strings.ToLower(strings.TrimSpace(provider))
	m := strings.TrimSpace(configuredModel)
	if m == "" {
		return stockDefaults[p]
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

// NewScorer constructs the configured LLM Scorer (or NoopScorer when forceNoLLM is true).
func NewScorer(cfg *config.Config, forceNoLLM bool) (Scorer, error) {
	if forceNoLLM || cfg == nil {
		return NoopScorer{}, nil
	}
	provider := strings.ToLower(strings.TrimSpace(cfg.LLM.Provider))
	if provider == "" || provider == "none" {
		return NoopScorer{}, nil
	}

	model := ResolveModel(provider, cfg.LLM.Model)
	client := &http.Client{Timeout: 75 * time.Second}

	switch provider {
	case "gemini":
		key := cfg.EffectiveAPIKey("gemini")
		if key == "" {
			return nil, fmt.Errorf("Gemini API anahtarı bulunamadı: GEMINI_API_KEY ayarlayın veya 'prestar config set api-key <KEY>' çalıştırın")
		}
		return &GeminiScorer{
			APIKey:     key,
			Model:      model,
			BaseURL:    "https://generativelanguage.googleapis.com/v1beta",
			HTTPClient: client,
		}, nil
	case "openai":
		key := cfg.EffectiveAPIKey("openai")
		if key == "" {
			return nil, fmt.Errorf("OpenAI API anahtarı bulunamadı: OPENAI_API_KEY ayarlayın veya 'prestar config set openai-api-key <KEY>' çalıştırın")
		}
		baseURL := strings.TrimRight(strings.TrimSpace(cfg.LLM.OpenAIBaseURL), "/")
		if baseURL == "" {
			baseURL = "https://api.openai.com/v1"
		}
		return &OpenAICompatScorer{
			ProviderName: "openai",
			APIKey:       key,
			Model:        model,
			BaseURL:      baseURL,
			HTTPClient:   client,
		}, nil
	case "groq":
		key := cfg.EffectiveAPIKey("groq")
		if key == "" {
			return nil, fmt.Errorf("Groq API anahtarı bulunamadı: GROQ_API_KEY ayarlayın veya 'prestar config set groq-api-key <KEY>' çalıştırın")
		}
		return &OpenAICompatScorer{
			ProviderName: "groq",
			APIKey:       key,
			Model:        model,
			BaseURL:      "https://api.groq.com/openai/v1",
			HTTPClient:   client,
		}, nil
	case "ollama":
		endpoint := strings.TrimRight(cfg.EffectiveOllamaEndpoint(), "/")
		return &OpenAICompatScorer{
			ProviderName: "ollama",
			APIKey:       "",
			Model:        model,
			BaseURL:      endpoint,
			HTTPClient:   client,
		}, nil
	case "anthropic":
		key := cfg.EffectiveAPIKey("anthropic")
		if key == "" {
			return nil, fmt.Errorf("Anthropic API anahtarı bulunamadı: ANTHROPIC_API_KEY ayarlayın veya 'prestar config set anthropic-api-key <KEY>' çalıştırın")
		}
		return &AnthropicScorer{
			APIKey:     key,
			Model:      model,
			BaseURL:    "https://api.anthropic.com/v1",
			HTTPClient: client,
		}, nil
	default:
		return nil, fmt.Errorf("desteklenmeyen LLM sağlayıcısı: %q", provider)
	}
}

// GeminiScorer calls Google Gemini generateContent with JSON responseMimeType.
type GeminiScorer struct {
	APIKey     string
	Model      string
	BaseURL    string
	HTTPClient *http.Client
}

func (g *GeminiScorer) Name() string { return "gemini" }

func (g *GeminiScorer) Score(ctx context.Context, in ScoreInput) (ScoreResult, error) {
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
	text, err := g.complete(ctx, buildBatchSystemPrompt(inputs[0].SummaryLang, len(inputs)), buildBatchUserPrompt(inputs))
	if err != nil {
		return nil, err
	}
	return ParseMultiScoreJSON(text, inputs)
}

func (g *GeminiScorer) complete(ctx context.Context, sysPrompt, userPrompt string) (string, error) {
	url := fmt.Sprintf("%s/models/%s:generateContent?key=%s", strings.TrimRight(g.BaseURL, "/"), g.Model, g.APIKey)
	body := map[string]any{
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

	raw, err := postJSONWithRetry(ctx, g.HTTPClient, url, nil, body)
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
		return "", fmt.Errorf("decode gemini response: %w", err)
	}
	if len(resp.Candidates) == 0 || len(resp.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("empty gemini response")
	}
	return resp.Candidates[0].Content.Parts[0].Text, nil
}

// OpenAICompatScorer calls /chat/completions for OpenAI, Groq, OpenRouter, and Ollama.
type OpenAICompatScorer struct {
	ProviderName string
	APIKey       string
	Model        string
	BaseURL      string
	HTTPClient   *http.Client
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

	raw, err := postJSONWithRetry(ctx, o.HTTPClient, url, headers, body)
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
		return "", fmt.Errorf("decode %s response: %w", o.ProviderName, err)
	}
	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("empty %s response", o.ProviderName)
	}
	return resp.Choices[0].Message.Content, nil
}

// AnthropicScorer calls Anthropic /v1/messages.
type AnthropicScorer struct {
	APIKey     string
	Model      string
	BaseURL    string
	HTTPClient *http.Client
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

	raw, err := postJSONWithRetry(ctx, a.HTTPClient, url, headers, body)
	if err != nil {
		return "", err
	}

	var resp struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("decode anthropic response: %w", err)
	}
	if len(resp.Content) == 0 {
		return "", fmt.Errorf("empty anthropic response")
	}
	return resp.Content[0].Text, nil
}

func postJSONWithRetry(ctx context.Context, client *http.Client, url string, headers map[string]string, payload any) ([]byte, error) {
	if client == nil {
		client = &http.Client{Timeout: 75 * time.Second}
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal LLM request: %w", err)
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(attempt*attempt) * 800 * time.Millisecond
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
		if err != nil {
			return nil, fmt.Errorf("create LLM request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}

		resp, err := client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("LLM request failed: %w", err)
			continue
		}
		raw, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = fmt.Errorf("read LLM response: %w", readErr)
			continue
		}

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("LLM temporary HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("LLM HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		return raw, nil
	}
	return nil, lastErr
}
