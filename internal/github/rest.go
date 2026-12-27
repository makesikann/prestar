package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/i18n"
)

const (
	defaultRESTSearchEndpoint = "https://api.github.com/search/repositories"
	defaultRawReadmeBase      = "https://raw.githubusercontent.com"
	maxAnonPerPage            = 30
	maxRawReadmeBytes         = 256 << 10
	rawReadmeWorkers          = 5
)

var rawReadmeCandidates = []string{
	"README.md",
	"readme.md",
	"Readme.md",
	"README.rst",
	"README.adoc",
}

// RateLimitError is returned when GitHub's search rate limit is exhausted.
type RateLimitError struct {
	Anonymous bool
	Remaining int
	ResetAt   time.Time
}

func (e *RateLimitError) Error() string {
	wait := "1m"
	if !e.ResetAt.IsZero() {
		if d := time.Until(e.ResetAt).Round(time.Second); d > 0 {
			wait = d.String()
		}
	}
	if e.Anonymous {
		return fmt.Sprintf(i18n.T(
			"GitHub anonymous search limit reached (resets in %s). Connect your account with 'prestar auth login' (or 'gh auth login') for 5,000 req/hr, CI/release signals, and more repos.",
			"GitHub anonim arama sınırı doldu (%s sonra yenilenir). 5.000 istek/saat, CI/release sinyalleri ve daha fazla repo için 'prestar auth login' (veya 'gh auth login') ile hesabınızı bağlayın.",
		), wait)
	}
	return fmt.Sprintf(i18n.T(
		"GitHub API rate limit reached (resets in %s).",
		"GitHub API hız sınırı doldu (%s sonra yenilenir).",
	), wait)
}

func (c *Client) searchRadarREST(ctx context.Context, radar config.RadarConfig, now time.Time) (*SearchResult, error) {
	endpoint := c.RESTEndpoint
	if endpoint == "" {
		endpoint = defaultRESTSearchEndpoint
	}
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 20 * time.Second}
	}

	queries := BuildSearchQueries(radar, now)
	perPage := radar.EffectiveBatchSize()
	if perPage > maxAnonPerPage {
		perPage = maxAnonPerPage
	}

	seen := make(map[string]struct{})
	out := &SearchResult{
		Queries:   queries,
		Anonymous: true,
	}

	for qIdx, q := range queries {
		// Unauthenticated search allows 10 req/min; cap multi-chunk radars politely.
		if qIdx >= 2 {
			break
		}
		u, err := url.Parse(endpoint)
		if err != nil {
			return nil, fmt.Errorf("invalid REST endpoint %q: %w", endpoint, err)
		}
		params := u.Query()
		params.Set("q", q)
		params.Set("per_page", strconv.Itoa(perPage))
		u.RawQuery = params.Encode()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, fmt.Errorf("create REST search request: %w", err)
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "prestar-cli")

		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf(i18n.T("GitHub REST request failed: %w", "GitHub REST isteği başarısız: %w"), err)
		}
		rl := parseRESTRateLimit(resp.Header)
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		out.RateLimit = rl

		if resp.StatusCode == http.StatusTooManyRequests ||
			(resp.StatusCode == http.StatusForbidden && (rl.Remaining == 0 || strings.Contains(strings.ToLower(string(raw)), "rate limit"))) {
			if qIdx > 0 && len(out.Repos) > 0 {
				out.RateLimit.Remaining = 0
				break
			}
			return nil, &RateLimitError{
				Anonymous: true,
				Remaining: rl.Remaining,
				ResetAt:   rl.ResetAt,
			}
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("GitHub REST HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}

		var parsed struct {
			TotalCount int `json:"total_count"`
			Items      []struct {
				ID              int64     `json:"id"`
				FullName        string    `json:"full_name"`
				HTMLURL         string    `json:"html_url"`
				Description     string    `json:"description"`
				Fork            bool      `json:"fork"`
				Archived        bool      `json:"archived"`
				StargazersCount int       `json:"stargazers_count"`
				ForksCount      int       `json:"forks_count"`
				OpenIssuesCount int       `json:"open_issues_count"`
				CreatedAt       time.Time `json:"created_at"`
				PushedAt        time.Time `json:"pushed_at"`
				Language        string    `json:"language"`
				Topics          []string  `json:"topics"`
				License         *struct {
					SpdxID string `json:"spdx_id"`
				} `json:"license"`
			} `json:"items"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, fmt.Errorf("decode GitHub REST response: %w", err)
		}
		out.TotalMatched += parsed.TotalCount

		for _, it := range parsed.Items {
			if it.FullName == "" {
				continue
			}
			if _, dup := seen[it.FullName]; dup {
				continue
			}
			seen[it.FullName] = struct{}{}
			spdx := ""
			if it.License != nil {
				spdx = strings.TrimSpace(it.License.SpdxID)
			}
			out.Repos = append(out.Repos, CandidateRepo{
				GitHubID:    it.ID,
				FullName:    it.FullName,
				URL:         it.HTMLURL,
				Description: strings.TrimSpace(it.Description),
				IsFork:      it.Fork,
				IsArchived:  it.Archived,
				Stars:       it.StargazersCount,
				Forks:       it.ForksCount,
				OpenIssues:  it.OpenIssuesCount,
				CreatedAt:   it.CreatedAt.UTC(),
				PushedAt:    it.PushedAt.UTC(),
				Language:    it.Language,
				LicenseSPDX: spdx,
				Topics:      it.Topics,
			})
		}
	}

	c.populateRawReadmes(ctx, out.Repos)
	return out, nil
}

// populateRawReadmes fetches README text concurrently from raw.githubusercontent.com CDN
// (which does not count against GitHub REST API rate limits).
func (c *Client) populateRawReadmes(ctx context.Context, repos []CandidateRepo) {
	if len(repos) == 0 {
		return
	}
	base := c.RawBaseURL
	if base == "" {
		base = defaultRawReadmeBase
	}
	base = strings.TrimRight(base, "/")
	httpClient := &http.Client{Timeout: 6 * time.Second}

	sem := make(chan struct{}, rawReadmeWorkers)
	var wg sync.WaitGroup
	for i := range repos {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int) {
			defer wg.Done()
			defer func() { <-sem }()
			fullName := repos[idx].FullName
			if fullName == "" {
				return
			}
			for _, fname := range rawReadmeCandidates {
				if ctx.Err() != nil {
					return
				}
				rawURL := base + "/" + fullName + "/HEAD/" + fname
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
				if err != nil {
					return
				}
				req.Header.Set("User-Agent", "prestar-cli")
				resp, err := httpClient.Do(req)
				if err != nil {
					continue
				}
				if resp.StatusCode == http.StatusOK {
					data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxRawReadmeBytes))
					_ = resp.Body.Close()
					if readErr == nil && strings.TrimSpace(string(data)) != "" {
						repos[idx].Readme = string(data)
						return
					}
					continue
				}
				_ = resp.Body.Close()
			}
		}(i)
	}
	wg.Wait()
}

func parseRESTRateLimit(h http.Header) RateLimit {
	var rl RateLimit
	if v := h.Get("X-RateLimit-Remaining"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			rl.Remaining = n
		}
	}
	if v := h.Get("X-RateLimit-Reset"); v != "" {
		if ts, err := strconv.ParseInt(v, 10, 64); err == nil && ts > 0 {
			rl.ResetAt = time.Unix(ts, 0).UTC()
		}
	}
	return rl
}
