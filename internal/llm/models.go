package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/i18n"
)

const (
	modelsDiscoverTimeout = 8 * time.Second
	maxModelsResponseSize = 4 << 20
)

// DiscoverModels queries the provider's live models endpoint (/models or /v1beta/models)
// and returns sorted, deduplicated text-capable model IDs.
func DiscoverModels(ctx context.Context, cfg *config.Config, provider string) ([]string, error) {
	if cfg == nil {
		return nil, errors.New(i18n.T("config cannot be nil", "config nil olamaz"))
	}
	p := strings.ToLower(strings.TrimSpace(provider))
	if p == "" || p == "none" {
		return nil, errors.New(i18n.T("no provider selected", "sağlayıcı seçilmedi"))
	}

	reqCtx, cancel := context.WithTimeout(ctx, modelsDiscoverTimeout)
	defer cancel()

	var endpoint string
	headers := map[string]string{}

	switch p {
	case "gemini":
		key := cfg.EffectiveAPIKey("gemini")
		if key == "" {
			return nil, errors.New(i18n.T("no Gemini API key configured", "kayıtlı Gemini API anahtarı yok"))
		}
		endpoint = "https://generativelanguage.googleapis.com/v1beta/models?pageSize=100"
		headers["x-goog-api-key"] = key
	case "anthropic":
		key := cfg.EffectiveAPIKey("anthropic")
		if key == "" {
			return nil, errors.New(i18n.T("no Anthropic API key configured", "kayıtlı Anthropic API anahtarı yok"))
		}
		endpoint = "https://api.anthropic.com/v1/models?limit=100"
		headers["x-api-key"] = key
		headers["anthropic-version"] = "2023-06-01"
	case "groq":
		key := cfg.EffectiveAPIKey("groq")
		if key == "" {
			return nil, errors.New(i18n.T("no Groq API key configured", "kayıtlı Groq API anahtarı yok"))
		}
		endpoint = "https://api.groq.com/openai/v1/models"
		headers["Authorization"] = "Bearer " + key
	case "openai":
		base := strings.TrimRight(strings.TrimSpace(cfg.LLM.OpenAIBaseURL), "/")
		if base == "" {
			base = "https://api.openai.com/v1"
		}
		key := cfg.EffectiveAPIKey("openai")
		if key == "" && strings.Contains(strings.ToLower(base), "api.openai.com") {
			return nil, errors.New(i18n.T("no OpenAI API key configured", "kayıtlı OpenAI API anahtarı yok"))
		}
		endpoint = base + "/models"
		if key != "" {
			headers["Authorization"] = "Bearer " + key
		}
	case "ollama":
		endpoint = strings.TrimRight(cfg.EffectiveOllamaEndpoint(), "/") + "/models"
	default:
		return nil, fmt.Errorf(i18n.T("unsupported provider: %q", "desteklenmeyen sağlayıcı: %q"), p)
	}

	return discoverModelsFromURL(reqCtx, nil, p, endpoint, headers)
}

func discoverModelsFromURL(ctx context.Context, client *http.Client, provider, endpoint string, headers map[string]string) ([]string, error) {
	if client == nil {
		client = &http.Client{Timeout: modelsDiscoverTimeout}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create models request: %w", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return nil, fmt.Errorf("models request failed: %s %s: %w", urlErr.Op, redactURL(endpoint), urlErr.Err)
		}
		return nil, fmt.Errorf("models request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxModelsResponseSize))
	if err != nil {
		return nil, fmt.Errorf("read models response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &HTTPStatusError{
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(string(raw)),
		}
	}

	if provider == "gemini" {
		return parseGeminiModels(raw)
	}
	return parseOpenAIModels(raw)
}

func parseOpenAIModels(raw []byte) ([]string, error) {
	var resp struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("parse models JSON: %w", err)
	}
	seen := make(map[string]struct{}, len(resp.Data))
	var out []string
	for _, m := range resp.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" || isNonTextModelID(id) {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}

func parseGeminiModels(raw []byte) ([]string, error) {
	var resp struct {
		Models []struct {
			Name                       string   `json:"name"`
			SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("parse gemini models JSON: %w", err)
	}
	seen := make(map[string]struct{}, len(resp.Models))
	var out []string
	for _, m := range resp.Models {
		supportsGen := false
		for _, method := range m.SupportedGenerationMethods {
			if method == "generateContent" {
				supportsGen = true
				break
			}
		}
		if !supportsGen {
			continue
		}
		id := strings.TrimPrefix(strings.TrimSpace(m.Name), "models/")
		if id == "" || isNonTextModelID(id) {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}

func isNonTextModelID(id string) bool {
	low := strings.ToLower(id)
	for _, skip := range []string{
		"tts", "embedding", "imagen", "veo", "lyria",
		"-live", "live-", "transcribe", "audio", "-image",
		"nano-banana", "genie", "computer-use", "whisper",
		"dall-e", "realtime", "moderation", "decision-",
	} {
		if strings.Contains(low, skip) {
			return true
		}
	}
	return false
}
