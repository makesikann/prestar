package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestParseScoreJSON(t *testing.T) {
	raw := "```json\n{\"score\": 15, \"category\": \"CLI\", \"summary\": \"Özet.\", \"why_notable\": \"Hızlı.\", \"tags\": [\"a\",\"b\",\"c\",\"d\",\"e\"], \"is_noise\": false}\n```"
	res, err := ParseScoreJSON(raw)
	if err != nil {
		t.Fatalf("ParseScoreJSON: %v", err)
	}
	if res.Score != 10 {
		t.Fatalf("expected clamped score 10, got %d", res.Score)
	}
	if len(res.Tags) != 4 {
		t.Fatalf("expected max 4 tags, got %d", len(res.Tags))
	}
}

func TestResolveModel(t *testing.T) {
	if got := ResolveModel("groq", "gemini-2.5-flash"); got != "openai/gpt-oss-120b" {
		t.Fatalf("expected groq stock default, got %q", got)
	}
	if got := ResolveModel("openai", "gpt-4o"); got != "gpt-4o" {
		t.Fatalf("expected explicit model gpt-4o preserved, got %q", got)
	}
}

func TestProvidersAndRetry(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("rate limited"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"score\":8,\"category\":\"CLI\",\"summary\":\"Good\",\"why_notable\":\"Fast\",\"tags\":[\"go\"],\"is_noise\":false}"}}]}`))
	}))
	defer srv.Close()

	oai := &OpenAICompatScorer{
		ProviderName: "openai",
		APIKey:       "k",
		Model:        "gpt-4o-mini",
		BaseURL:      srv.URL,
		HTTPClient:   srv.Client(),
	}
	res, err := oai.Score(context.Background(), ScoreInput{FullName: "a/b"})
	if err != nil {
		t.Fatalf("OpenAICompatScorer.Score: %v", err)
	}
	if res.Score != 8 || atomic.LoadInt32(&attempts) != 2 {
		t.Fatalf("unexpected score/attempts: %+v, attempts=%d", res, attempts)
	}

	// Gemini mock
	gSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{\"score\":9,\"category\":\"MCP\",\"summary\":\"Nice\",\"why_notable\":\"Clean\",\"tags\":[\"mcp\"],\"is_noise\":false}"}]}}]}`))
	}))
	defer gSrv.Close()
	gem := &GeminiScorer{APIKey: "k", Model: "gemini-2.5-flash", BaseURL: gSrv.URL, HTTPClient: gSrv.Client()}
	gRes, err := gem.Score(context.Background(), ScoreInput{FullName: "a/b"})
	if err != nil || gRes.Score != 9 {
		t.Fatalf("GeminiScorer failed: %+v, err=%v", gRes, err)
	}

	// Anthropic mock
	aSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"content":[{"text":"{\"score\":7,\"category\":\"DevTool\",\"summary\":\"Ok\",\"why_notable\":\"Useful\",\"tags\":[],\"is_noise\":false}"}]}`))
	}))
	defer aSrv.Close()
	ant := &AnthropicScorer{APIKey: "k", Model: "claude-3-5-haiku-latest", BaseURL: aSrv.URL, HTTPClient: aSrv.Client()}
	aRes, err := ant.Score(context.Background(), ScoreInput{FullName: "a/b"})
	if err != nil || aRes.Score != 7 {
		t.Fatalf("AnthropicScorer failed: %+v, err=%v", aRes, err)
	}
}

func TestScoreBatch(t *testing.T) {
	results := ScoreBatch(context.Background(), NoopScorer{}, 4, []ScoreInput{{FullName: "a/1"}, {FullName: "a/2"}})
	if len(results) != 2 {
		t.Fatalf("expected 2 batch results, got %d", len(results))
	}
}

func TestScoreMultiRPDSavings(t *testing.T) {
	var httpCalls int32
	gSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&httpCalls, 1)
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{\"results\":[{\"full_name\":\"org/wrapper-mcp\",\"score\":6,\"category\":\"MCP\",\"summary\":\"Tek servis wrapper.\",\"why_notable\":\"Tavan 6.\",\"tags\":[\"mcp\"],\"is_noise\":false},{\"full_name\":\"org/wasm-kernel\",\"score\":9,\"category\":\"Systems\",\"summary\":\"WASM üzerinde Linux kernel.\",\"why_notable\":\"Derin mühendislik.\",\"tags\":[\"rust\",\"wasm\"],\"is_noise\":false}]}"}]}}]}`))
	}))
	defer gSrv.Close()

	gem := &GeminiScorer{APIKey: "k", Model: "gemini-2.5-flash", BaseURL: gSrv.URL, HTTPClient: gSrv.Client()}
	inputs := []ScoreInput{
		{FullName: "org/wrapper-mcp"},
		{FullName: "org/wasm-kernel"},
	}
	res, rpd := ScoreBatchWithOptions(context.Background(), gem, BatchOptions{Concurrency: 1, BatchSize: 8}, inputs)
	if rpd != 1 || atomic.LoadInt32(&httpCalls) != 1 {
		t.Fatalf("expected 1 HTTP/RPD call for 2 repos in 1 batch, got rpd=%d http=%d", rpd, httpCalls)
	}
	if len(res) != 2 || res[0].Result.Score != 6 || res[1].Result.Score != 9 {
		t.Fatalf("unexpected comparative scores: %+v", res)
	}
}

func TestParseMultiScoreJSONNoOverwrite(t *testing.T) {
	expected := []ScoreInput{
		{FullName: "org/alpha"},
		{FullName: "org/beta"},
	}
	// Item 0 has a corrupted full_name, while item 1 canonically matches org/alpha.
	// Positional fallback for item 0 must NOT overwrite org/alpha's canonical match!
	raw := `{"results":[
		{"full_name":"wrong/corrupted","score":3,"category":"Other","summary":"bad"},
		{"full_name":"org/alpha","score":9,"category":"CLI","summary":"good"}
	]}`
	got, err := ParseMultiScoreJSON(raw, expected)
	if err != nil {
		t.Fatalf("ParseMultiScoreJSON: %v", err)
	}
	if alpha, ok := got["org/alpha"]; !ok || alpha.Score != 9 {
		t.Fatalf("expected org/alpha canonical score=9 preserved without overwrite, got %+v", got)
	}
}
