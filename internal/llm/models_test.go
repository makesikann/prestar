package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestDiscoverModelsOpenAIAndAnthropic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"z-model"},{"id":"a-model"},{"id":"a-model"}]}`))
	}))
	defer srv.Close()

	got, err := discoverModelsFromURL(context.Background(), srv.Client(), "openai", srv.URL+"/v1/models", nil)
	if err != nil {
		t.Fatalf("discoverModelsFromURL openai: %v", err)
	}
	want := []string{"a-model", "z-model"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
}

func TestDiscoverModelsGeminiHeaderAndFiltering(t *testing.T) {
	var gotHeader string
	var gotQueryKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("x-goog-api-key")
		gotQueryKey = r.URL.Query().Get("key")
		_, _ = w.Write([]byte(`{
			"models": [
				{"name":"models/gemini-3.5-flash-lite","supportedGenerationMethods":["generateContent"]},
				{"name":"models/gemma-4-31b-it","supportedGenerationMethods":["generateContent"]},
				{"name":"models/gemini-embedding-2","supportedGenerationMethods":["embedContent"]},
				{"name":"models/gemini-3.8-flash-tts","supportedGenerationMethods":["generateContent"]},
				{"name":"models/nano-banana-3","supportedGenerationMethods":["generateContent"]}
			]
		}`))
	}))
	defer srv.Close()

	got, err := discoverModelsFromURL(context.Background(), srv.Client(), "gemini", srv.URL+"/v1beta/models", map[string]string{
		"x-goog-api-key": "secret-gem-123",
	})
	if err != nil {
		t.Fatalf("discoverModelsFromURL gemini: %v", err)
	}
	if gotHeader != "secret-gem-123" || gotQueryKey != "" {
		t.Fatalf("expected key in x-goog-api-key header only, got header=%q query=%q", gotHeader, gotQueryKey)
	}
	want := []string{"gemini-3.5-flash-lite", "gemma-4-31b-it"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected filtered text models %v, got %v", want, got)
	}

	// Verify connection errors never leak API keys.
	_, err = discoverModelsFromURL(context.Background(), nil, "gemini", "http://127.0.0.1:1/v1beta/models?key=SHOULD_NOT_APPEAR", nil)
	if err == nil || strings.Contains(err.Error(), "SHOULD_NOT_APPEAR") {
		t.Fatalf("expected redacted error without query key, got %v", err)
	}
}
