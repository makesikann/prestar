package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/makesikann/prestar/internal/config"
)

type stubTargetScorer struct {
	calls int32
	err   error
	score int
}

func (s *stubTargetScorer) Name() string { return "stub" }

func (s *stubTargetScorer) Score(_ context.Context, in ScoreInput) (ScoreResult, error) {
	atomic.AddInt32(&s.calls, 1)
	if s.err != nil {
		return ScoreResult{}, s.err
	}
	return ScoreResult{FullName: in.FullName, Score: s.score, Category: "Systems", Summary: "ok"}, nil
}

func (s *stubTargetScorer) ScoreMulti(_ context.Context, inputs []ScoreInput) (map[string]ScoreResult, error) {
	atomic.AddInt32(&s.calls, 1)
	if s.err != nil {
		return nil, s.err
	}
	out := make(map[string]ScoreResult, len(inputs))
	for _, in := range inputs {
		out[in.FullName] = ScoreResult{FullName: in.FullName, Score: s.score, Category: "Systems", Summary: "ok"}
	}
	return out, nil
}

func TestFallbackScorer3TierCircuitBreaker(t *testing.T) {
	targets := []config.FallbackTarget{
		{Provider: "gemini", Model: "gemini-3.5-flash-lite", APIKey: "bad-key-1111", KeyIndex: 1},
		{Provider: "gemini", Model: "gemini-3.5-flash-lite", APIKey: "good-key-2222", KeyIndex: 2},
		{Provider: "gemini", Model: "gemini-3.1-flash-lite", APIKey: "bad-key-1111", KeyIndex: 1},
		{Provider: "gemini", Model: "gemini-3.1-flash-lite", APIKey: "good-key-2222", KeyIndex: 2},
		{Provider: "groq", Model: "llama-3.3-70b-versatile", APIKey: "groq-key-1111", KeyIndex: 1},
	}

	// Target 0: Key #1 returns 401 Invalid API Key -> must trip Key #1 on BOTH 3.5-flash-lite AND 3.1-flash-lite!
	s0 := &stubTargetScorer{err: &HTTPStatusError{StatusCode: http.StatusUnauthorized, Body: "API_KEY_INVALID"}}
	// Target 1: Key #2 on 3.5-flash-lite returns 429 RPD Quota Exceeded -> trips only (3.5-flash-lite, Key #2)!
	s1 := &stubTargetScorer{err: &HTTPStatusError{StatusCode: http.StatusTooManyRequests, Body: "RESOURCE_EXHAUSTED"}}
	// Target 2: Key #1 on 3.1-flash-lite MUST BE SKIPPED (0 calls!) because Key #1 was tripped at key-tier!
	s2 := &stubTargetScorer{score: 7}
	// Target 3: Key #2 on 3.1-flash-lite SUCCEEDS!
	s3 := &stubTargetScorer{score: 9}
	s4 := &stubTargetScorer{score: 8}

	fs := NewFallbackScorerWithCustom(targets, []Scorer{s0, s1, s2, s3, s4})

	// Packet 1: fails s0 (401) -> fails s1 (429) -> skips s2 (key#1 tripped!) -> succeeds on s3!
	res1, err := fs.ScoreMulti(context.Background(), []ScoreInput{{FullName: "a/1"}, {FullName: "a/2"}})
	if err != nil {
		t.Fatalf("Packet 1 failed: %v", err)
	}
	if res1["a/1"].Score != 9 {
		t.Fatalf("expected score 9 from s3, got %+v", res1)
	}
	if atomic.LoadInt32(&s2.calls) != 0 {
		t.Fatalf("expected s2 (bad key#1 on 2nd model) to be skipped with 0 calls, got %d", s2.calls)
	}

	// Packet 2: s0, s1, s2 are already tripped -> goes DIRECTLY to s3 in 1 single call!
	_, err = fs.ScoreMulti(context.Background(), []ScoreInput{{FullName: "b/1"}, {FullName: "b/2"}})
	if err != nil {
		t.Fatalf("Packet 2 failed: %v", err)
	}
	if atomic.LoadInt32(&s0.calls) != 1 || atomic.LoadInt32(&s1.calls) != 1 || atomic.LoadInt32(&s3.calls) != 2 {
		t.Fatalf("unexpected circuit breaker call counts: s0=%d s1=%d s2=%d s3=%d", s0.calls, s1.calls, s2.calls, s3.calls)
	}
	summary := fs.Stats().SummaryLine()
	if !strings.Contains(summary, "circuit open:") || !strings.Contains(summary, "401") || !strings.Contains(summary, "429") || strings.Contains(summary, "bad-key-1111") {
		t.Fatalf("unexpected SummaryLine (must show masked tripped reasons without leaking raw key): %q", summary)
	}
}

func TestGeminiKeySentViaHeaderNotQuery(t *testing.T) {
	var gotQueryKey string
	var gotHeaderKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQueryKey = r.URL.Query().Get("key")
		gotHeaderKey = r.Header.Get("x-goog-api-key")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{\"score\":8,\"category\":\"CLI\",\"summary\":\"Header ok\",\"why_notable\":\"Secure\",\"tags\":[\"go\"],\"is_noise\":false}"}]}}]}`))
	}))
	defer srv.Close()

	gem := &GeminiScorer{
		APIKey:     "secret-key-123456",
		Model:      "gemini-3.5-flash-lite",
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	}
	res, err := gem.Score(context.Background(), ScoreInput{FullName: "org/header-test"})
	if err != nil || res.Score != 8 {
		t.Fatalf("Gemini Score failed: %+v, err=%v", res, err)
	}
	if gotQueryKey != "" {
		t.Fatalf("expected empty ?key= query param, got %q", gotQueryKey)
	}
	if gotHeaderKey != "secret-key-123456" {
		t.Fatalf("expected x-goog-api-key header, got %q", gotHeaderKey)
	}

	// Network/connection error must never leak the API key.
	badGem := &GeminiScorer{
		APIKey:     "LEAKCHECK-987654321",
		Model:      "gemini-3.5-flash-lite",
		BaseURL:    "http://127.0.0.1:1",
		HTTPClient: &http.Client{Timeout: 2 * time.Second},
		FastFail:   true,
	}
	_, err = badGem.Score(context.Background(), ScoreInput{FullName: "org/err-test"})
	if err == nil {
		t.Fatalf("expected error from unreachable endpoint")
	}
	if strings.Contains(err.Error(), "LEAKCHECK") {
		t.Fatalf("API key leaked into error message: %v", err)
	}
}

func TestNewScorerOrNoopAutoDegradesWithoutKeys(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GEMINI_API_KEYS", "")
	cfg := config.DefaultConfig()
	cfg.LLM.Provider = "gemini"
	cfg.LLM.FallbackProviders = []string{}

	scorer, autoNoLLM, err := NewScorerOrNoop(cfg, false)
	if err != nil || !autoNoLLM {
		t.Fatalf("expected autoNoLLM=true, err=nil, got autoNoLLM=%v err=%v", autoNoLLM, err)
	}
	if scorer.Name() != "none" {
		t.Fatalf("expected none (NoopScorer), got %q", scorer.Name())
	}

	// NewScorer (used by rescore / 'u') must still return an error prompting for a key.
	if _, err := NewScorer(cfg, false); err == nil {
		t.Fatalf("expected NewScorer to error when no API keys are configured")
	}
}

func TestFallbackScorerModelScoped403KeepsKey(t *testing.T) {
	targets := []config.FallbackTarget{
		{Provider: "gemini", Model: "gemini-helium", APIKey: "shared-key-1111", KeyIndex: 1},
		{Provider: "gemini", Model: "gemini-3.5-flash-lite", APIKey: "shared-key-1111", KeyIndex: 1},
	}
	s0 := &stubTargetScorer{err: &HTTPStatusError{StatusCode: http.StatusForbidden, Body: "permission denied for model gemini-helium"}}
	s1 := &stubTargetScorer{score: 9}

	fs := NewFallbackScorerWithCustom(targets, []Scorer{s0, s1})
	res, err := fs.Score(context.Background(), ScoreInput{FullName: "org/perm-test"})
	if err != nil {
		t.Fatalf("expected fallback to second model on model-scoped 403, got err=%v", err)
	}
	if res.Score != 9 || atomic.LoadInt32(&s1.calls) != 1 {
		t.Fatalf("expected score 9 from second model with same key, got %+v calls=%d", res, s1.calls)
	}
}

func TestGemma16KPayloadAdaptation(t *testing.T) {
	var captured map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&captured)
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{\"score\":8,\"category\":\"Systems\",\"summary\":\"Gemma ok\",\"why_notable\":\"Fast\",\"tags\":[\"rust\"],\"is_noise\":false}"}]}}]}`))
	}))
	defer srv.Close()

	gem := &GeminiScorer{
		APIKey:     "k",
		Model:      "gemma-4-31b-it",
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	}
	longReadme := strings.Repeat("A", 2000)
	res, err := gem.Score(context.Background(), ScoreInput{FullName: "org/gemma-test", CleanedReadme: longReadme})
	if err != nil || res.Score != 8 {
		t.Fatalf("Gemma Score failed: %+v, err=%v", res, err)
	}
	if _, hasSys := captured["systemInstruction"]; hasSys {
		t.Fatalf("expected gemma payload to omit systemInstruction")
	}
	bodyBytes, _ := json.Marshal(captured)
	if !strings.Contains(string(bodyBytes), "[16k-tpm-trimmed]") {
		t.Fatalf("expected gemma README to be trimmed for 16K TPM budget")
	}
}

func TestProbeTargetAndOpenAIResponseFormatRetry(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if _, hasRF := payload["response_format"]; hasRF {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"response_format json_object is not supported by this upstream model"}}`))
			return
		}
		if n < 2 {
			t.Fatalf("expected retry without response_format on attempt 2")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"score\":8,\"category\":\"CLI\",\"summary\":\"Sağlık testi başarılı\",\"why_notable\":\"OK\",\"tags\":[\"go\"],\"is_noise\":false}"}}]}`))
	}))
	defer srv.Close()

	target := config.FallbackTarget{
		Provider: "openai",
		Model:    "gemini1/models/gemini-3.5-flash-lite",
		BaseURL:  srv.URL,
		KeyIndex: 1,
	}
	pr := ProbeTarget(context.Background(), target)
	if !pr.OK || pr.Score != 8 || pr.Category != "CLI" {
		t.Fatalf("expected ProbeTarget OK with score 8/CLI, got %+v", pr)
	}
	if atomic.LoadInt32(&attempts) != 2 {
		t.Fatalf("expected 2 HTTP attempts (with and without response_format), got %d", attempts)
	}

	// Verify failure reporting on 401
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid api key"}`))
	}))
	defer failSrv.Close()

	badRes := ProbeTarget(context.Background(), config.FallbackTarget{
		Provider: "groq",
		Model:    "llama-3.3-70b-versatile",
		APIKey:   "bad",
		BaseURL:  failSrv.URL,
		KeyIndex: 1,
	})
	if badRes.OK || !strings.Contains(badRes.Error, "401") {
		t.Fatalf("expected 401 failure in ProbeResult, got %+v", badRes)
	}
}
