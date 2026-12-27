package store

import (
	"math"
	"time"
)

const (
	StatusNew        = "new"
	StatusSeen       = "seen"
	StatusBookmarked = "bookmarked"
	StatusDismissed  = "dismissed"

	VelocitySourceAge      = "age"
	VelocitySourceSnapshot = "snapshot"

	SortByBalanced = "balanced"
	SortByRank     = "rank"
	SortByScore    = "score"
	SortByVelocity = "velocity"
	SortByStars    = "stars"
	SortByRecent   = "recent"
)

// Repo represents a discovered and stored GitHub repository.
type Repo struct {
	FullName         string     `json:"full_name"`
	GitHubID         int64      `json:"github_id"`
	URL              string     `json:"url"`
	Description      string     `json:"description"`
	Language         string     `json:"language"`
	LicenseSPDX      string     `json:"license_spdx"`
	HasCI            bool       `json:"has_ci"`
	HasRelease       bool       `json:"has_release"`
	Stars            int        `json:"stars"`
	Forks            int        `json:"forks"`
	OpenIssues       int        `json:"open_issues"`
	GoodFirstIssues  int        `json:"good_first_issues"`
	HelpWantedIssues int        `json:"help_wanted_issues"`
	Topics           []string   `json:"topics"`
	ReadmeExcerpt    string     `json:"-"`
	RepoCreatedAt    time.Time  `json:"repo_created_at"`
	RepoPushedAt     time.Time  `json:"repo_pushed_at"`
	RadarName        string     `json:"radar_name"`
	LLMScore         int        `json:"llm_score"`
	LLMCategory      string     `json:"llm_category"`
	LLMSummary       string     `json:"llm_summary"`
	LLMWhyNotable    string     `json:"llm_why_notable"`
	LLMTags          []string   `json:"llm_tags"`
	IsNoise          bool       `json:"is_noise"`
	Status           string     `json:"status"`
	VelocityPerDay   float64    `json:"velocity_per_day"`
	VelocitySource   string     `json:"velocity_source"`
	FirstSeenAt      time.Time  `json:"first_seen_at"`
	LastSeenAt       time.Time  `json:"last_seen_at"`
	ScoredAt         *time.Time `json:"scored_at,omitempty"`
	RankScore        float64    `json:"rank_score"`
}

// RepoSeenUpdate carries refreshed metadata and velocity for a previously scored repo.
type RepoSeenUpdate struct {
	FullName         string
	URL              string
	Description      string
	Language         string
	LicenseSPDX      string
	HasCI            bool
	HasRelease       bool
	Stars            int
	Forks            int
	OpenIssues       int
	GoodFirstIssues  int
	HelpWantedIssues int
	Topics           []string
	ReadmeExcerpt    string
	RepoPushedAt     time.Time
	VelocityPerDay   float64
	VelocitySource   string
	SeenAt           time.Time
}

// Snapshot records a star/fork observation at a specific point in time.
type Snapshot struct {
	ID         int64     `json:"id"`
	FullName   string    `json:"full_name"`
	Stars      int       `json:"stars"`
	Forks      int       `json:"forks"`
	RecordedAt time.Time `json:"recorded_at"`
}

// ListFilter controls querying and sorting of stored repositories.
type ListFilter struct {
	RadarName        string
	Status           string
	IncludeDismissed bool
	MinScore         int
	IncludeNoise     bool
	Since            *time.Time
	SearchQuery      string
	SortBy           string
	Limit            int
}

// Stats summarizes repository counts by review status.
type Stats struct {
	Total      int `json:"total"`
	New        int `json:"new"`
	Seen       int `json:"seen"`
	Bookmarked int `json:"bookmarked"`
	Dismissed  int `json:"dismissed"`
	Noise      int `json:"noise"`
}

// ComputeRankScore balances LLM quality (0..100) with a logarithmic star velocity bonus (0..30).
func ComputeRankScore(llmScore int, velocityPerDay float64) float64 {
	v := math.Max(0, velocityPerDay)
	velBonus := math.Min(30.0, 8.0*math.Log1p(v))
	return float64(llmScore*10) + velBonus
}
