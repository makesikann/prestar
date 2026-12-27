package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/makesikann/prestar/internal/config"
)

func TestBuildSearchQueries(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

	r := config.RadarConfig{
		Keywords:          []string{"cli", "mcp", "ollama", "agent", "tui", "llm", "rag"},
		Languages:         []string{"Go", "Jupyter Notebook"},
		Stars:             "5..250",
		PushedWithinDays:  10,
		CreatedWithinDays: 90,
		GoodFirstIssues:   true,
	}

	queries := BuildSearchQueries(r, now)
	if len(queries) != 2 {
		t.Fatalf("expected 2 chunked queries for 7 keywords, got %d: %v", len(queries), queries)
	}
	q1 := queries[0]
	for _, want := range []string{
		"fork:false", "archived:false", "stars:5..250",
		"pushed:>=2026-12-16", "created:>=2026-09-27",
		"good-first-issues:>0", "language:Go", `language:"Jupyter Notebook"`,
		"(cli OR mcp OR ollama OR agent OR tui OR llm)",
	} {
		if !strings.Contains(q1, want) {
			t.Fatalf("query %q missing %q", q1, want)
		}
	}
	if !strings.Contains(queries[1], " rag") {
		t.Fatalf("second chunk should contain rag, got %q", queries[1])
	}

	// Zero keywords -> sort:updated-desc
	emptyKW := config.RadarConfig{Languages: []string{"Go"}, Stars: "10..100"}
	qEmpty := BuildSearchQueries(emptyKW, now)
	if len(qEmpty) != 1 || !strings.Contains(qEmpty[0], "sort:updated-desc") {
		t.Fatalf("expected sort:updated-desc, got %v", qEmpty)
	}

	// ExcludeKeywords respects the 5 boolean operator limit (max 3 OR + 2 NOT = 5 per chunk).
	withNot := config.RadarConfig{
		Keywords:        []string{"database", "proxy", "compiler", "kernel", "runtime", "storage"},
		ExcludeKeywords: []string{"mcp", "agent", "claude"},
		Languages:       []string{"Go", "Rust"},
		SearchSort:      "stars",
	}
	qNot := BuildSearchQueries(withNot, now)
	if len(qNot) != 2 {
		t.Fatalf("expected 2 chunks for 6 keywords + 2 NOTs, got %d: %v", len(qNot), qNot)
	}
	if !strings.Contains(qNot[0], "(database OR proxy OR compiler OR kernel) NOT mcp NOT agent sort:stars-desc") {
		t.Fatalf("unexpected chunk 0 with NOT budget: %q", qNot[0])
	}
	if !strings.Contains(qNot[1], "(runtime OR storage) NOT mcp NOT agent sort:stars-desc") {
		t.Fatalf("unexpected chunk 1 with NOT budget: %q", qNot[1])
	}
}

func TestSearchRadarParsesGraphQLResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Fatalf("unexpected auth header: %q", got)
		}
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode req: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"data": {
				"rateLimit": {"cost": 1, "remaining": 4999, "resetAt": "2026-12-26T13:00:00Z"},
				"search": {
					"repositoryCount": 1,
					"nodes": [{
						"databaseId": 999,
						"nameWithOwner": "makesikann/prestar",
						"url": "https://github.com/makesikann/prestar",
						"description": "GitHub early radar",
						"isFork": false,
						"isArchived": false,
						"stargazerCount": 42,
						"forkCount": 3,
						"createdAt": "2026-12-01T00:00:00Z",
						"pushedAt": "2026-12-26T10:00:00Z",
						"primaryLanguage": {"name": "Go"},
						"licenseInfo": {"spdxId": "MIT", "name": "MIT License"},
						"repositoryTopics": {"nodes": [{"topic": {"name": "cli"}}]},
						"openIssues": {"totalCount": 5},
						"goodFirstIssues": {"totalCount": 2},
						"helpWantedIssues": {"totalCount": 1},
						"releases": {"totalCount": 0},
						"tags": {"totalCount": 1},
						"workflows": {"entries": [{"name": "ci.yml"}]},
						"readmeMD": null,
						"readmeLower": {"text": "# prestar\nA fast Go CLI.", "isBinary": false}
					}]
				}
			}
		}`))
	}))
	defer srv.Close()

	client := NewClient("test-token")
	client.Endpoint = srv.URL

	res, err := client.SearchRadar(context.Background(), config.RadarConfig{Keywords: []string{"cli"}, BatchSize: 50}, time.Now())
	if err != nil {
		t.Fatalf("SearchRadar: %v", err)
	}
	if len(res.Repos) != 1 {
		t.Fatalf("expected 1 repo, got %d", len(res.Repos))
	}
	repo := res.Repos[0]
	if repo.FullName != "makesikann/prestar" || !repo.HasCI || !repo.HasRelease || repo.LicenseSPDX != "MIT" {
		t.Fatalf("unexpected mapped repo: %+v", repo)
	}
	if !strings.Contains(repo.Readme, "# prestar") || repo.GoodFirstIssues != 2 {
		t.Fatalf("unexpected readme/issues: %+v", repo)
	}
}

func TestSearchRadarAnonymousRESTAndRateLimit(t *testing.T) {
	rawSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/org/anon-repo/HEAD/README.md" {
			_, _ = w.Write([]byte("# anon-repo\nFetched from raw CDN with zero API quota cost."))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer rawSrv.Close()

	restSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Fatalf("expected no Authorization header in anonymous mode")
		}
		w.Header().Set("X-RateLimit-Remaining", "7")
		w.Header().Set("X-RateLimit-Reset", "1800000000")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"total_count": 1,
			"items": [{
				"id": 42,
				"full_name": "org/anon-repo",
				"html_url": "https://github.com/org/anon-repo",
				"description": "Zero-token discovery",
				"stargazers_count": 55,
				"forks_count": 4,
				"open_issues_count": 2,
				"language": "Go",
				"topics": ["cli"],
				"license": {"spdx_id": "MIT"},
				"created_at": "2026-12-20T00:00:00Z",
				"pushed_at": "2026-12-27T10:00:00Z"
			}]
		}`))
	}))
	defer restSrv.Close()

	client := NewClient("")
	client.RESTEndpoint = restSrv.URL
	client.RawBaseURL = rawSrv.URL

	res, err := client.SearchRadar(context.Background(), config.RadarConfig{Keywords: []string{"cli"}, BatchSize: 10}, time.Now())
	if err != nil {
		t.Fatalf("anonymous SearchRadar failed: %v", err)
	}
	if !res.Anonymous || res.RateLimit.Remaining != 7 || len(res.Repos) != 1 {
		t.Fatalf("unexpected anonymous result: %+v", res)
	}
	if !strings.Contains(res.Repos[0].Readme, "raw CDN") {
		t.Fatalf("expected raw README populated, got %q", res.Repos[0].Readme)
	}

	// Rate limit 403 must return *RateLimitError with friendly account-connect hint.
	rlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
	}))
	defer rlSrv.Close()

	client.RESTEndpoint = rlSrv.URL
	_, err = client.SearchRadar(context.Background(), config.RadarConfig{Keywords: []string{"cli"}}, time.Now())
	if err == nil {
		t.Fatalf("expected RateLimitError on HTTP 403")
	}
	if !strings.Contains(err.Error(), "gh auth login") {
		t.Fatalf("expected friendly connect-account hint in rate limit error, got: %v", err)
	}
}

func TestClientPing(t *testing.T) {
	if _, _, _, err := NewClient("").Ping(context.Background()); err == nil {
		t.Fatalf("expected error when pinging with empty token")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer gh-good" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Bad credentials"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"viewer":{"login":"makesikann"},"rateLimit":{"remaining":4988}}}`))
	}))
	defer srv.Close()

	good := NewClient("gh-good")
	good.Endpoint = srv.URL
	login, rem, _, err := good.Ping(context.Background())
	if err != nil || login != "makesikann" || rem != 4988 {
		t.Fatalf("unexpected Ping result: login=%q rem=%d err=%v", login, rem, err)
	}

	bad := NewClient("gh-bad")
	bad.Endpoint = srv.URL
	if _, _, _, err := bad.Ping(context.Background()); err == nil {
		t.Fatalf("expected 401 error from Ping with bad token")
	}
}

func TestReadmeRSTFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode req: %v", err)
		}
		for _, alias := range []string{"readmeCap", "readmeRST", "readmeAdoc"} {
			if !strings.Contains(req.Query, alias) {
				t.Fatalf("query missing alias %q: %s", alias, req.Query)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(req.Query, "FetchReadmes") {
			_, _ = w.Write([]byte(`{
				"data": {
					"r0": {
						"nameWithOwner": "org/rst-repo",
						"readmeMD": null,
						"readmeLower": null,
						"readmeCap": null,
						"readmeRST": {"text": "RST Readme Title\n================", "isBinary": false},
						"readmeAdoc": null
					}
				}
			}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"data": {
				"rateLimit": {"cost": 1, "remaining": 4999, "resetAt": "2026-12-26T13:00:00Z"},
				"search": {
					"repositoryCount": 1,
					"nodes": [{
						"databaseId": 1001,
						"nameWithOwner": "org/rst-repo",
						"url": "https://github.com/org/rst-repo",
						"description": "Python library with RST readme",
						"isFork": false,
						"isArchived": false,
						"stargazerCount": 15,
						"forkCount": 1,
						"createdAt": "2026-12-01T00:00:00Z",
						"pushedAt": "2026-12-26T10:00:00Z",
						"primaryLanguage": {"name": "Python"},
						"licenseInfo": {"spdxId": "MIT", "name": "MIT License"},
						"repositoryTopics": {"nodes": []},
						"openIssues": {"totalCount": 0},
						"goodFirstIssues": {"totalCount": 0},
						"helpWantedIssues": {"totalCount": 0},
						"releases": {"totalCount": 1},
						"tags": {"totalCount": 1},
						"workflows": null,
						"readmeMD": null,
						"readmeLower": null,
						"readmeCap": null,
						"readmeRST": {"text": "RST Readme Title\n================", "isBinary": false},
						"readmeAdoc": null
					}]
				}
			}
		}`))
	}))
	defer srv.Close()

	client := NewClient("test-token")
	client.Endpoint = srv.URL

	res, err := client.SearchRadar(context.Background(), config.RadarConfig{Keywords: []string{"python"}, BatchSize: 10}, time.Now())
	if err != nil {
		t.Fatalf("SearchRadar: %v", err)
	}
	if len(res.Repos) != 1 || !strings.Contains(res.Repos[0].Readme, "RST Readme Title") {
		t.Fatalf("expected README.rst fallback in SearchRadar, got %+v", res.Repos)
	}

	readmes, err := client.FetchReadmes(context.Background(), []string{"org/rst-repo"})
	if err != nil {
		t.Fatalf("FetchReadmes: %v", err)
	}
	if !strings.Contains(readmes["org/rst-repo"], "RST Readme Title") {
		t.Fatalf("expected README.rst fallback in FetchReadmes, got %+v", readmes)
	}
}
