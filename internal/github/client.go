package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/i18n"
)

const (
	defaultEndpoint  = "https://api.github.com/graphql"
	defaultPageSize  = 15
	maxResponseBytes = 10 << 20 // 10 MiB
)

const searchGraphQLQuery = `
query SearchRadars($query: String!, $first: Int!, $after: String) {
  rateLimit {
    cost
    remaining
    resetAt
  }
  search(query: $query, type: REPOSITORY, first: $first, after: $after) {
    repositoryCount
    pageInfo {
      hasNextPage
      endCursor
    }
    nodes {
      ... on Repository {
        databaseId
        nameWithOwner
        url
        description
        isFork
        isArchived
        stargazerCount
        forkCount
        createdAt
        pushedAt
        primaryLanguage {
          name
        }
        licenseInfo {
          spdxId
          name
        }
        repositoryTopics(first: 8) {
          nodes {
            topic {
              name
            }
          }
        }
        openIssues: issues(states: OPEN) {
          totalCount
        }
        goodFirstIssues: issues(labels: ["good first issue"], states: OPEN) {
          totalCount
        }
        helpWantedIssues: issues(labels: ["help wanted"], states: OPEN) {
          totalCount
        }
        releases(first: 1) {
          totalCount
        }
        tags: refs(refPrefix: "refs/tags/", first: 1) {
          totalCount
        }
        workflows: object(expression: "HEAD:.github/workflows") {
          ... on Tree {
            entries {
              name
            }
          }
        }
        readmeMD: object(expression: "HEAD:README.md") {
          ... on Blob {
            text
            isBinary
          }
        }
        readmeLower: object(expression: "HEAD:readme.md") {
          ... on Blob {
            text
            isBinary
          }
        }
        readmeCap: object(expression: "HEAD:Readme.md") {
          ... on Blob {
            text
            isBinary
          }
        }
        readmeRST: object(expression: "HEAD:README.rst") {
          ... on Blob {
            text
            isBinary
          }
        }
        readmeAdoc: object(expression: "HEAD:README.adoc") {
          ... on Blob {
            text
            isBinary
          }
        }
      }
    }
  }
}
`

// CandidateRepo, tek bir GraphQL paketinde çekilen tüm meta verileri ve sinyalleri tutar.
type CandidateRepo struct {
	GitHubID         int64
	FullName         string
	URL              string
	Description      string
	IsFork           bool
	IsArchived       bool
	Stars            int
	Forks            int
	CreatedAt        time.Time
	PushedAt         time.Time
	Language         string
	LicenseSPDX      string
	Topics           []string
	OpenIssues       int
	GoodFirstIssues  int
	HelpWantedIssues int
	HasCI            bool
	HasRelease       bool
	Readme           string
}

// RateLimit, GitHub GraphQL hız limiti (rate limit) telemetrisini tutar.
type RateLimit struct {
	Cost      int
	Remaining int
	ResetAt   time.Time
}

// SearchResult, sorgu parçaları genelinde tekilleştirilmiş repoları bir araya getirir.
type SearchResult struct {
	Repos        []CandidateRepo
	TotalMatched int
	RateLimit    RateLimit
	Queries      []string
}

// Client, hafif bir net/http tabanlı GitHub GraphQL istemcisidir.
type Client struct {
	Token      string
	Endpoint   string
	HTTPClient *http.Client
}

// NewClient, makul varsayılan ayarlarla bir GitHub GraphQL istemcisi oluşturur.
func NewClient(token string) *Client {
	return &Client{
		Token:    strings.TrimSpace(token),
		Endpoint: defaultEndpoint,
		HTTPClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// SearchRadar, bir radar profili için GraphQL aramasını çalıştırır ve sonuçları tekilleştirir.
func (c *Client) SearchRadar(ctx context.Context, radar config.RadarConfig, now time.Time) (*SearchResult, error) {
	if strings.TrimSpace(c.Token) == "" {
		return nil, errors.New(i18n.T("GitHub token not found: set GITHUB_TOKEN or run 'prestar config set github-token <TOKEN>'", "GitHub token bulunamadı: GITHUB_TOKEN ortam değişkenini ayarlayın veya 'prestar config set github-token <TOKEN>' çalıştırın"))
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	queries := BuildSearchQueries(radar, now)
	batchSize := radar.EffectiveBatchSize()

	seen := make(map[string]struct{})
	out := &SearchResult{
		Queries: queries,
	}

	for _, q := range queries {
		var cursor *string
		collectedForQuery := 0
		for collectedForQuery < batchSize {
			pageSize := defaultPageSize
			if remaining := batchSize - collectedForQuery; remaining < pageSize {
				pageSize = remaining
			}
			resp, err := c.execSearch(ctx, q, pageSize, cursor)
			if err != nil {
				return nil, err
			}
			if cursor == nil {
				out.TotalMatched += resp.Data.Search.RepositoryCount
			}
			out.RateLimit = RateLimit{
				Cost:      resp.Data.RateLimit.Cost,
				Remaining: resp.Data.RateLimit.Remaining,
				ResetAt:   resp.Data.RateLimit.ResetAt,
			}

			for _, node := range resp.Data.Search.Nodes {
				if node.NameWithOwner == "" {
					continue
				}
				collectedForQuery++
				if _, exists := seen[node.NameWithOwner]; exists {
					continue
				}
				seen[node.NameWithOwner] = struct{}{}
				out.Repos = append(out.Repos, mapNode(node))
			}

			if !resp.Data.Search.PageInfo.HasNextPage || resp.Data.Search.PageInfo.EndCursor == "" || len(resp.Data.Search.Nodes) == 0 {
				break
			}
			next := resp.Data.Search.PageInfo.EndCursor
			cursor = &next
		}
	}
	return out, nil
}

// FetchReadmes, her istekte 15 repo olacak şekilde takma adlı (aliased) GraphQL paketleriyle README metinlerini çeker.
func (c *Client) FetchReadmes(ctx context.Context, fullNames []string) (map[string]string, error) {
	if strings.TrimSpace(c.Token) == "" {
		return nil, errors.New(i18n.T("GitHub token not found", "GitHub token bulunamadı"))
	}
	result := make(map[string]string, len(fullNames))
	if len(fullNames) == 0 {
		return result, nil
	}

	endpoint := c.Endpoint
	if endpoint == "" {
		endpoint = defaultEndpoint
	}
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}

	for i := 0; i < len(fullNames); i += defaultPageSize {
		end := i + defaultPageSize
		if end > len(fullNames) {
			end = len(fullNames)
		}
		chunk := fullNames[i:end]

		var sb strings.Builder
		sb.WriteString("query FetchReadmes {\n")
		validAliases := 0
		for idx, fn := range chunk {
			parts := strings.SplitN(strings.TrimSpace(fn), "/", 2)
			if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
				continue
			}
			validAliases++
			fmt.Fprintf(&sb, `  r%d: repository(owner: %s, name: %s) {
    nameWithOwner
    readmeMD: object(expression: "HEAD:README.md") { ... on Blob { text isBinary } }
    readmeLower: object(expression: "HEAD:readme.md") { ... on Blob { text isBinary } }
    readmeCap: object(expression: "HEAD:Readme.md") { ... on Blob { text isBinary } }
    readmeRST: object(expression: "HEAD:README.rst") { ... on Blob { text isBinary } }
    readmeAdoc: object(expression: "HEAD:README.adoc") { ... on Blob { text isBinary } }
  }
`, idx, strconv.Quote(parts[0]), strconv.Quote(parts[1]))
		}
		sb.WriteString("}\n")
		if validAliases == 0 {
			continue
		}

		bodyBytes, err := json.Marshal(map[string]any{"query": sb.String()})
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.Token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "prestar-cli")

		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf(i18n.T("README fetch request failed: %w", "README çekme isteği başarısız oldu: %w"), err)
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf(i18n.T("README fetch HTTP %d: %s", "README çekme HTTP %d: %s"), resp.StatusCode, strings.TrimSpace(string(raw)))
		}

		var parsed struct {
			Data map[string]*struct {
				NameWithOwner string    `json:"nameWithOwner"`
				ReadmeMD      *blobNode `json:"readmeMD"`
				ReadmeLower   *blobNode `json:"readmeLower"`
				ReadmeCap     *blobNode `json:"readmeCap"`
				ReadmeRST     *blobNode `json:"readmeRST"`
				ReadmeAdoc    *blobNode `json:"readmeAdoc"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, fmt.Errorf(i18n.T("failed to parse README response: %w", "README yanıtı ayrıştırılamadı: %w"), err)
		}
		for _, node := range parsed.Data {
			if node == nil || node.NameWithOwner == "" {
				continue
			}
			if txt := firstTextBlob(node.ReadmeMD, node.ReadmeLower, node.ReadmeCap, node.ReadmeRST, node.ReadmeAdoc); txt != "" {
				result[node.NameWithOwner] = txt
			}
		}
	}
	return result, nil
}

// Ping, GitHub GraphQL token'ını doğrular; kimliği doğrulanmış kullanıcı adını, kalan kotayı ve gecikmeyi döndürür.
func (c *Client) Ping(ctx context.Context) (string, int, time.Duration, error) {
	if strings.TrimSpace(c.Token) == "" {
		return "", 0, 0, errors.New(i18n.T("GitHub token is not set", "GitHub token ayarlanmadı"))
	}
	endpoint := c.Endpoint
	if endpoint == "" {
		endpoint = defaultEndpoint
	}
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}

	start := time.Now()
	bodyBytes, err := json.Marshal(map[string]any{
		"query": `query { viewer { login } rateLimit { remaining } }`,
	})
	if err != nil {
		return "", 0, 0, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", 0, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "prestar-cli")

	resp, err := httpClient.Do(req)
	latency := time.Since(start)
	if err != nil {
		return "", 0, latency, fmt.Errorf(i18n.T("connection error: %w", "bağlantı hatası: %w"), err)
	}
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	_ = resp.Body.Close()
	if readErr != nil {
		return "", 0, latency, readErr
	}
	if resp.StatusCode != http.StatusOK {
		return "", 0, latency, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed struct {
		Data struct {
			Viewer struct {
				Login string `json:"login"`
			} `json:"viewer"`
			RateLimit struct {
				Remaining int `json:"remaining"`
			} `json:"rateLimit"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", 0, latency, fmt.Errorf(i18n.T("failed to parse response: %w", "yanıt ayrıştırılamadı: %w"), err)
	}
	if len(parsed.Errors) > 0 {
		return "", 0, latency, fmt.Errorf(i18n.T("GraphQL error: %s", "GraphQL hatası: %s"), parsed.Errors[0].Message)
	}
	return parsed.Data.Viewer.Login, parsed.Data.RateLimit.Remaining, latency, nil
}

func (c *Client) execSearch(ctx context.Context, query string, first int, after *string) (*graphQLResponse, error) {
	endpoint := c.Endpoint
	if endpoint == "" {
		endpoint = defaultEndpoint
	}
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}

	vars := map[string]any{
		"query": query,
		"first": first,
	}
	if after != nil && *after != "" {
		vars["after"] = *after
	}
	payload := map[string]any{
		"query":     searchGraphQLQuery,
		"variables": vars,
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("failed to serialize GraphQL request: %w", "GraphQL isteği serileştirilemedi: %w"), err)
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * 750 * time.Millisecond):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
		if err != nil {
			return nil, fmt.Errorf(i18n.T("failed to create GraphQL request: %w", "GraphQL isteği oluşturulamadı: %w"), err)
		}
		req.Header.Set("Authorization", "Bearer "+c.Token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "prestar-cli")

		resp, err := httpClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf(i18n.T("GitHub GraphQL request failed: %w", "GitHub GraphQL isteği başarısız oldu: %w"), err)
			continue
		}

		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = fmt.Errorf(i18n.T("failed to read GitHub response: %w", "GitHub yanıtı okunamadı: %w"), readErr)
			continue
		}

		if resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusGatewayTimeout {
			lastErr = fmt.Errorf(i18n.T("GitHub GraphQL transient HTTP %d: %s", "GitHub GraphQL geçici HTTP %d: %s"), resp.StatusCode, strings.TrimSpace(string(raw)))
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("GitHub GraphQL HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}

		var parsed graphQLResponse
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, fmt.Errorf(i18n.T("failed to parse GitHub GraphQL response: %w", "GitHub GraphQL yanıtı ayrıştırılamadı: %w"), err)
		}
		if len(parsed.Errors) > 0 {
			msgs := make([]string, 0, len(parsed.Errors))
			for _, e := range parsed.Errors {
				msgs = append(msgs, e.Message)
			}
			return nil, fmt.Errorf(i18n.T("GitHub GraphQL error: %s", "GitHub GraphQL hatası: %s"), strings.Join(msgs, "; "))
		}
		return &parsed, nil
	}
	return nil, lastErr
}

func mapNode(n repoNode) CandidateRepo {
	var lang string
	if n.PrimaryLanguage != nil {
		lang = n.PrimaryLanguage.Name
	}
	var spdx string
	if n.LicenseInfo != nil {
		spdx = strings.TrimSpace(n.LicenseInfo.SpdxID)
	}
	topics := make([]string, 0, len(n.RepositoryTopics.Nodes))
	for _, tn := range n.RepositoryTopics.Nodes {
		if tn.Topic.Name != "" {
			topics = append(topics, tn.Topic.Name)
		}
	}

	hasCI := n.Workflows != nil && len(n.Workflows.Entries) > 0
	hasRelease := n.Releases.TotalCount > 0 || n.Tags.TotalCount > 0

	readme := firstTextBlob(n.ReadmeMD, n.ReadmeLower, n.ReadmeCap, n.ReadmeRST, n.ReadmeAdoc)

	return CandidateRepo{
		GitHubID:         n.DatabaseID,
		FullName:         n.NameWithOwner,
		URL:              n.URL,
		Description:      strings.TrimSpace(n.Description),
		IsFork:           n.IsFork,
		IsArchived:       n.IsArchived,
		Stars:            n.StargazerCount,
		Forks:            n.ForkCount,
		CreatedAt:        n.CreatedAt.UTC(),
		PushedAt:         n.PushedAt.UTC(),
		Language:         lang,
		LicenseSPDX:      spdx,
		Topics:           topics,
		OpenIssues:       n.OpenIssues.TotalCount,
		GoodFirstIssues:  n.GoodFirstIssues.TotalCount,
		HelpWantedIssues: n.HelpWantedIssues.TotalCount,
		HasCI:            hasCI,
		HasRelease:       hasRelease,
		Readme:           readme,
	}
}

func firstTextBlob(blobs ...*blobNode) string {
	for _, b := range blobs {
		if b != nil && !b.IsBinary && strings.TrimSpace(b.Text) != "" {
			return b.Text
		}
	}
	return ""
}

type graphQLResponse struct {
	Data struct {
		RateLimit struct {
			Cost      int       `json:"cost"`
			Remaining int       `json:"remaining"`
			ResetAt   time.Time `json:"resetAt"`
		} `json:"rateLimit"`
		Search struct {
			RepositoryCount int `json:"repositoryCount"`
			PageInfo        struct {
				HasNextPage bool   `json:"hasNextPage"`
				EndCursor   string `json:"endCursor"`
			} `json:"pageInfo"`
			Nodes []repoNode `json:"nodes"`
		} `json:"search"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

type repoNode struct {
	DatabaseID      int64     `json:"databaseId"`
	NameWithOwner   string    `json:"nameWithOwner"`
	URL             string    `json:"url"`
	Description     string    `json:"description"`
	IsFork          bool      `json:"isFork"`
	IsArchived      bool      `json:"isArchived"`
	StargazerCount  int       `json:"stargazerCount"`
	ForkCount       int       `json:"forkCount"`
	CreatedAt       time.Time `json:"createdAt"`
	PushedAt        time.Time `json:"pushedAt"`
	PrimaryLanguage *struct {
		Name string `json:"name"`
	} `json:"primaryLanguage"`
	LicenseInfo *struct {
		SpdxID string `json:"spdxId"`
		Name   string `json:"name"`
	} `json:"licenseInfo"`
	RepositoryTopics struct {
		Nodes []struct {
			Topic struct {
				Name string `json:"name"`
			} `json:"topic"`
		} `json:"nodes"`
	} `json:"repositoryTopics"`
	OpenIssues struct {
		TotalCount int `json:"totalCount"`
	} `json:"openIssues"`
	GoodFirstIssues struct {
		TotalCount int `json:"totalCount"`
	} `json:"goodFirstIssues"`
	HelpWantedIssues struct {
		TotalCount int `json:"totalCount"`
	} `json:"helpWantedIssues"`
	Releases struct {
		TotalCount int `json:"totalCount"`
	} `json:"releases"`
	Tags struct {
		TotalCount int `json:"totalCount"`
	} `json:"tags"`
	Workflows *struct {
		Entries []struct {
			Name string `json:"name"`
		} `json:"entries"`
	} `json:"workflows"`
	ReadmeMD    *blobNode `json:"readmeMD"`
	ReadmeLower *blobNode `json:"readmeLower"`
	ReadmeCap   *blobNode `json:"readmeCap"`
	ReadmeRST   *blobNode `json:"readmeRST"`
	ReadmeAdoc  *blobNode `json:"readmeAdoc"`
}

type blobNode struct {
	Text     string `json:"text"`
	IsBinary bool   `json:"isBinary"`
}
