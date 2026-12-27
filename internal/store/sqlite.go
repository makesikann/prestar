package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS repos (
    full_name TEXT PRIMARY KEY,
    github_id INTEGER NOT NULL,
    url TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    language TEXT NOT NULL DEFAULT '',
    license_spdx TEXT NOT NULL DEFAULT '',
    has_ci INTEGER NOT NULL DEFAULT 0,
    has_release INTEGER NOT NULL DEFAULT 0,
    stars INTEGER NOT NULL DEFAULT 0,
    forks INTEGER NOT NULL DEFAULT 0,
    open_issues INTEGER NOT NULL DEFAULT 0,
    good_first_issues INTEGER NOT NULL DEFAULT 0,
    help_wanted_issues INTEGER NOT NULL DEFAULT 0,
    topics_json TEXT NOT NULL DEFAULT '[]',
    readme_excerpt TEXT NOT NULL DEFAULT '',
    repo_created_at DATETIME NOT NULL,
    repo_pushed_at DATETIME NOT NULL,
    radar_name TEXT NOT NULL,
    llm_score INTEGER NOT NULL DEFAULT 0,
    llm_category TEXT NOT NULL DEFAULT '',
    llm_summary TEXT NOT NULL DEFAULT '',
    llm_why_notable TEXT NOT NULL DEFAULT '',
    llm_tags_json TEXT NOT NULL DEFAULT '[]',
    is_noise INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'new',
    velocity_per_day REAL NOT NULL DEFAULT 0,
    velocity_source TEXT NOT NULL DEFAULT 'age',
    first_seen_at DATETIME NOT NULL,
    last_seen_at DATETIME NOT NULL,
    scored_at DATETIME
);

CREATE TABLE IF NOT EXISTS repo_snapshots (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    full_name TEXT NOT NULL REFERENCES repos(full_name) ON DELETE CASCADE,
    stars INTEGER NOT NULL,
    forks INTEGER NOT NULL,
    recorded_at DATETIME NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_repos_status ON repos(status);
CREATE INDEX IF NOT EXISTS idx_repos_radar ON repos(radar_name);
CREATE INDEX IF NOT EXISTS idx_repos_score ON repos(llm_score DESC);
CREATE INDEX IF NOT EXISTS idx_repos_velocity ON repos(velocity_per_day DESC);
CREATE INDEX IF NOT EXISTS idx_snapshots_repo_time ON repo_snapshots(full_name, recorded_at);
`

// Store wraps the SQLite database connection.
type Store struct {
	db *sql.DB
}

// Open opens or initializes the SQLite database at dbPath and applies the schema.
func Open(dbPath string) (*Store, error) {
	if dbPath != ":memory:" {
		dir := filepath.Dir(dbPath)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("failed to create database directory %q: %w", dir, err)
			}
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open SQLite %q: %w", dbPath, err)
	}
	db.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA foreign_keys = ON;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("failed to execute PRAGMA %q: %w", p, err)
		}
	}

	if _, err := db.Exec(schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to initialize schema: %w", err)
	}
	if err := ensureColumn(db, "repos", "readme_excerpt", "TEXT NOT NULL DEFAULT ''"); err != nil {
		_ = db.Close()
		return nil, err
	}

	return &Store{db: db}, nil
}

func ensureColumn(db *sql.DB, table, column, def string) error {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s);", table))
	if err != nil {
		return fmt.Errorf("failed to execute PRAGMA table_info(%s): %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var cid, notNull, pk int
		var name, colType string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return err
		}
		if strings.EqualFold(name, column) {
			return nil
		}
	}
	_, err = db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s;", table, column, def))
	if err != nil {
		return fmt.Errorf("failed to add column %s to table %s: %w", column, table, err)
	}
	return nil
}

// Close closes the underlying database connection.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// GetRepo returns a repository by full_name, or (nil, nil) if not found.
func (s *Store) GetRepo(ctx context.Context, fullName string) (*Repo, error) {
	const q = `
SELECT full_name, github_id, url, description, language, license_spdx,
       has_ci, has_release, stars, forks, open_issues, good_first_issues, help_wanted_issues,
       topics_json, readme_excerpt, repo_created_at, repo_pushed_at, radar_name,
       llm_score, llm_category, llm_summary, llm_why_notable, llm_tags_json,
       is_noise, status, velocity_per_day, velocity_source,
       first_seen_at, last_seen_at, scored_at
FROM repos
WHERE full_name = ?`

	row := s.db.QueryRowContext(ctx, q, fullName)
	r, err := scanRepo(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get repo %q: %w", fullName, err)
	}
	r.RankScore = ComputeRankScore(r.LLMScore, r.VelocityPerDay)
	return &r, nil
}

// IsScored reports whether a repository has previously been scored by an LLM.
// If the repo exists from a --no-llm scan (ScoredAt == nil), it returns (false, repo, nil).
func (s *Store) IsScored(ctx context.Context, fullName string) (bool, *Repo, error) {
	r, err := s.GetRepo(ctx, fullName)
	if err != nil {
		return false, nil, err
	}
	if r == nil {
		return false, nil, nil
	}
	return r.ScoredAt != nil, r, nil
}

// UpgradeRepoScore updates an existing unscored repo with LLM scoring results while
// preserving review status, first_seen_at, and snapshot history.
func (s *Store) UpgradeRepoScore(ctx context.Context, fullName string, score int, category, summary, whyNotable string, tags []string, isNoise bool, scoredAt time.Time) error {
	if scoredAt.IsZero() {
		scoredAt = time.Now().UTC()
	}
	tagsJSON, err := json.Marshal(nonNilSlice(tags))
	if err != nil {
		return fmt.Errorf("failed to marshal LLM tags: %w", err)
	}
	const q = `
UPDATE repos SET
    llm_score = ?,
    llm_category = ?,
    llm_summary = ?,
    llm_why_notable = ?,
    llm_tags_json = ?,
    is_noise = ?,
    scored_at = ?
WHERE full_name = ?`
	res, err := s.db.ExecContext(ctx, q, score, category, summary, whyNotable, string(tagsJSON), boolToInt(isNoise), formatTime(scoredAt), fullName)
	if err != nil {
		return fmt.Errorf("failed to upgrade repo score %q: %w", fullName, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("repo %q not found", fullName)
	}
	return nil
}

// SaveNewRepo performs an idempotent upsert for a repo and records a star snapshot;
// on conflict it preserves existing snapshots, user review status, and first_seen_at.
func (s *Store) SaveNewRepo(ctx context.Context, r *Repo) error {
	if r == nil {
		return fmt.Errorf("cannot save nil repo")
	}
	now := time.Now().UTC()
	if r.Status == "" {
		r.Status = StatusNew
	}
	if r.VelocitySource == "" {
		r.VelocitySource = VelocitySourceAge
	}
	if r.FirstSeenAt.IsZero() {
		r.FirstSeenAt = now
	}
	if r.LastSeenAt.IsZero() {
		r.LastSeenAt = now
	}

	topicsJSON, err := json.Marshal(nonNilSlice(r.Topics))
	if err != nil {
		return fmt.Errorf("failed to marshal topics: %w", err)
	}
	tagsJSON, err := json.Marshal(nonNilSlice(r.LLMTags))
	if err != nil {
		return fmt.Errorf("failed to marshal LLM tags: %w", err)
	}

	var scoredAt any
	if r.ScoredAt != nil && !r.ScoredAt.IsZero() {
		scoredAt = formatTime(*r.ScoredAt)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	const insertRepo = `
INSERT INTO repos (
    full_name, github_id, url, description, language, license_spdx,
    has_ci, has_release, stars, forks, open_issues, good_first_issues, help_wanted_issues,
    topics_json, readme_excerpt, repo_created_at, repo_pushed_at, radar_name,
    llm_score, llm_category, llm_summary, llm_why_notable, llm_tags_json,
    is_noise, status, velocity_per_day, velocity_source,
    first_seen_at, last_seen_at, scored_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(full_name) DO UPDATE SET
    github_id = excluded.github_id,
    url = excluded.url,
    description = excluded.description,
    language = excluded.language,
    license_spdx = excluded.license_spdx,
    has_ci = excluded.has_ci,
    has_release = excluded.has_release,
    stars = excluded.stars,
    forks = excluded.forks,
    open_issues = excluded.open_issues,
    good_first_issues = excluded.good_first_issues,
    help_wanted_issues = excluded.help_wanted_issues,
    topics_json = excluded.topics_json,
    readme_excerpt = excluded.readme_excerpt,
    repo_pushed_at = excluded.repo_pushed_at,
    radar_name = excluded.radar_name,
    velocity_per_day = excluded.velocity_per_day,
    velocity_source = excluded.velocity_source,
    last_seen_at = excluded.last_seen_at,
    llm_score = CASE WHEN excluded.scored_at IS NOT NULL THEN excluded.llm_score ELSE repos.llm_score END,
    llm_category = CASE WHEN excluded.scored_at IS NOT NULL THEN excluded.llm_category ELSE repos.llm_category END,
    llm_summary = CASE WHEN excluded.scored_at IS NOT NULL THEN excluded.llm_summary ELSE repos.llm_summary END,
    llm_why_notable = CASE WHEN excluded.scored_at IS NOT NULL THEN excluded.llm_why_notable ELSE repos.llm_why_notable END,
    llm_tags_json = CASE WHEN excluded.scored_at IS NOT NULL THEN excluded.llm_tags_json ELSE repos.llm_tags_json END,
    is_noise = CASE WHEN excluded.scored_at IS NOT NULL THEN excluded.is_noise ELSE repos.is_noise END,
    scored_at = COALESCE(excluded.scored_at, repos.scored_at)`

	_, err = tx.ExecContext(ctx, insertRepo,
		r.FullName, r.GitHubID, r.URL, r.Description, r.Language, r.LicenseSPDX,
		boolToInt(r.HasCI), boolToInt(r.HasRelease), r.Stars, r.Forks, r.OpenIssues, r.GoodFirstIssues, r.HelpWantedIssues,
		string(topicsJSON), r.ReadmeExcerpt, formatTime(r.RepoCreatedAt), formatTime(r.RepoPushedAt), r.RadarName,
		r.LLMScore, r.LLMCategory, r.LLMSummary, r.LLMWhyNotable, string(tagsJSON),
		boolToInt(r.IsNoise), r.Status, r.VelocityPerDay, r.VelocitySource,
		formatTime(r.FirstSeenAt), formatTime(r.LastSeenAt), scoredAt,
	)
	if err != nil {
		return fmt.Errorf("failed to upsert repo %q: %w", r.FullName, err)
	}

	// Deduplicate snapshots recorded within 10 minutes with the same star count.
	var lastStars int
	var lastRecordedStr string
	const lastSnapQ = `SELECT stars, recorded_at FROM repo_snapshots WHERE full_name = ? ORDER BY recorded_at DESC, id DESC LIMIT 1`
	snapErr := tx.QueryRowContext(ctx, lastSnapQ, r.FullName).Scan(&lastStars, &lastRecordedStr)
	shouldInsertSnap := true
	if snapErr == nil {
		if lastRecorded, parseErr := parseTime(lastRecordedStr); parseErr == nil {
			if r.LastSeenAt.Sub(lastRecorded) < 10*time.Minute && lastStars == r.Stars {
				shouldInsertSnap = false
			}
		}
	} else if !errors.Is(snapErr, sql.ErrNoRows) {
		return fmt.Errorf("failed to query last snapshot for %q: %w", r.FullName, snapErr)
	}

	if shouldInsertSnap {
		const insertSnap = `INSERT INTO repo_snapshots (full_name, stars, forks, recorded_at) VALUES (?, ?, ?, ?)`
		if _, err := tx.ExecContext(ctx, insertSnap, r.FullName, r.Stars, r.Forks, formatTime(r.LastSeenAt)); err != nil {
			return fmt.Errorf("failed to insert initial snapshot for %q: %w", r.FullName, err)
		}
	}

	// Best-effort pruning of snapshots older than 30 days for this repo.
	cutoff := r.LastSeenAt.Add(-30 * 24 * time.Hour)
	_, _ = tx.ExecContext(ctx, `DELETE FROM repo_snapshots WHERE full_name = ? AND recorded_at < ?`, r.FullName, formatTime(cutoff))

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit SaveNewRepo: %w", err)
	}
	return nil
}

// UpdateSeenRepo refreshes mutable metadata and velocity for an already-scored repo
// without overwriting user review status or LLM fields.
func (s *Store) UpdateSeenRepo(ctx context.Context, u RepoSeenUpdate) error {
	seenAt := u.SeenAt.UTC()
	if seenAt.IsZero() {
		seenAt = time.Now().UTC()
	}
	topicsJSON, err := json.Marshal(nonNilSlice(u.Topics))
	if err != nil {
		return fmt.Errorf("failed to marshal topics: %w", err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	const updateQ = `
UPDATE repos SET
    url = ?,
    description = ?,
    language = ?,
    license_spdx = ?,
    has_ci = ?,
    has_release = ?,
    stars = ?,
    forks = ?,
    open_issues = ?,
    good_first_issues = ?,
    help_wanted_issues = ?,
    topics_json = ?,
    readme_excerpt = CASE WHEN ? != '' THEN ? ELSE readme_excerpt END,
    repo_pushed_at = ?,
    velocity_per_day = ?,
    velocity_source = ?,
    last_seen_at = ?
WHERE full_name = ?`

	res, err := tx.ExecContext(ctx, updateQ,
		u.URL, u.Description, u.Language, u.LicenseSPDX,
		boolToInt(u.HasCI), boolToInt(u.HasRelease), u.Stars, u.Forks,
		u.OpenIssues, u.GoodFirstIssues, u.HelpWantedIssues,
		string(topicsJSON), u.ReadmeExcerpt, u.ReadmeExcerpt, formatTime(u.RepoPushedAt),
		u.VelocityPerDay, u.VelocitySource, formatTime(seenAt),
		u.FullName,
	)
	if err != nil {
		return fmt.Errorf("failed to update seen repo %q: %w", u.FullName, err)
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("repo %q not found", u.FullName)
	}

	// Deduplicate snapshots recorded within 10 minutes with the same star count.
	var lastStars int
	var lastRecordedStr string
	const lastSnapQ = `SELECT stars, recorded_at FROM repo_snapshots WHERE full_name = ? ORDER BY recorded_at DESC, id DESC LIMIT 1`
	err = tx.QueryRowContext(ctx, lastSnapQ, u.FullName).Scan(&lastStars, &lastRecordedStr)
	shouldInsertSnap := true
	if err == nil {
		if lastRecorded, parseErr := parseTime(lastRecordedStr); parseErr == nil {
			if seenAt.Sub(lastRecorded) < 10*time.Minute && lastStars == u.Stars {
				shouldInsertSnap = false
			}
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("failed to query last snapshot for %q: %w", u.FullName, err)
	}

	if shouldInsertSnap {
		const insertSnap = `INSERT INTO repo_snapshots (full_name, stars, forks, recorded_at) VALUES (?, ?, ?, ?)`
		if _, err := tx.ExecContext(ctx, insertSnap, u.FullName, u.Stars, u.Forks, formatTime(seenAt)); err != nil {
			return fmt.Errorf("failed to insert snapshot for %q: %w", u.FullName, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit UpdateSeenRepo: %w", err)
	}
	return nil
}

// AddSnapshot inserts a star/fork snapshot for a repository.
func (s *Store) AddSnapshot(ctx context.Context, fullName string, stars, forks int, recordedAt time.Time) error {
	if recordedAt.IsZero() {
		recordedAt = time.Now().UTC()
	}
	const q = `INSERT INTO repo_snapshots (full_name, stars, forks, recorded_at) VALUES (?, ?, ?, ?)`
	if _, err := s.db.ExecContext(ctx, q, fullName, stars, forks, formatTime(recordedAt)); err != nil {
		return fmt.Errorf("failed to insert snapshot for %q: %w", fullName, err)
	}
	return nil
}

// GetSnapshots returns all snapshots for a repository ordered oldest to newest.
func (s *Store) GetSnapshots(ctx context.Context, fullName string) ([]Snapshot, error) {
	const q = `SELECT id, full_name, stars, forks, recorded_at FROM repo_snapshots WHERE full_name = ? ORDER BY recorded_at ASC, id ASC`
	rows, err := s.db.QueryContext(ctx, q, fullName)
	if err != nil {
		return nil, fmt.Errorf("failed to get snapshots for %q: %w", fullName, err)
	}
	defer func() { _ = rows.Close() }()

	var out []Snapshot
	for rows.Next() {
		var snap Snapshot
		var recStr string
		if err := rows.Scan(&snap.ID, &snap.FullName, &snap.Stars, &snap.Forks, &recStr); err != nil {
			return nil, fmt.Errorf("failed to scan snapshot: %w", err)
		}
		t, err := parseTime(recStr)
		if err != nil {
			return nil, fmt.Errorf("failed to parse snapshot time %q: %w", recStr, err)
		}
		snap.RecordedAt = t
		out = append(out, snap)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating snapshots: %w", err)
	}
	return out, nil
}

// UpdateStatus updates a repository's review status (new, seen, bookmarked, dismissed).
func (s *Store) UpdateStatus(ctx context.Context, fullName, status string) error {
	switch status {
	case StatusNew, StatusSeen, StatusBookmarked, StatusDismissed:
	default:
		return fmt.Errorf("invalid status %q", status)
	}

	res, err := s.db.ExecContext(ctx, `UPDATE repos SET status = ? WHERE full_name = ?`, status, fullName)
	if err != nil {
		return fmt.Errorf("failed to update status for %q: %w", fullName, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("repo %q not found", fullName)
	}
	return nil
}

// MarkAllNewAsSeen marks all non-noise 'new' repositories matching the optional radar/minScore filter as 'seen'.
func (s *Store) MarkAllNewAsSeen(ctx context.Context, radarName string, minScore int) (int64, error) {
	where := []string{"status = ?", "is_noise = 0"}
	args := []any{StatusSeen, StatusNew}

	if strings.TrimSpace(radarName) != "" {
		where = append(where, "radar_name = ?")
		args = append(args, strings.TrimSpace(radarName))
	}
	if minScore > 0 {
		where = append(where, "(llm_score >= ? OR scored_at IS NULL)")
		args = append(args, minScore)
	}

	q := `UPDATE repos SET status = ? WHERE ` + strings.Join(where, " AND ")
	res, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, fmt.Errorf("failed to mark all new as seen: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ListRepos queries and sorts stored repositories according to ListFilter.
func (s *Store) ListRepos(ctx context.Context, f ListFilter) ([]Repo, error) {
	var where []string
	var args []any

	if !f.IncludeNoise {
		where = append(where, "is_noise = 0")
	}
	if strings.TrimSpace(f.RadarName) != "" {
		where = append(where, "radar_name = ?")
		args = append(args, strings.TrimSpace(f.RadarName))
	}
	if f.MinScore > 0 {
		where = append(where, "(llm_score >= ? OR scored_at IS NULL)")
		args = append(args, f.MinScore)
	}
	if f.Since != nil && !f.Since.IsZero() {
		where = append(where, "first_seen_at >= ?")
		args = append(args, formatTime(*f.Since))
	}
	if sq := strings.ToLower(strings.TrimSpace(f.SearchQuery)); sq != "" {
		like := "%" + sq + "%"
		where = append(where, `(LOWER(full_name) LIKE ? OR LOWER(language) LIKE ? OR LOWER(radar_name) LIKE ? OR LOWER(llm_category) LIKE ? OR LOWER(llm_summary) LIKE ? OR LOWER(llm_why_notable) LIKE ? OR LOWER(description) LIKE ? OR LOWER(llm_tags_json) LIKE ? OR LOWER(topics_json) LIKE ?)`)
		for i := 0; i < 9; i++ {
			args = append(args, like)
		}
	}

	status := strings.ToLower(strings.TrimSpace(f.Status))
	if status != "" && status != "all" {
		where = append(where, "status = ?")
		args = append(args, status)
	} else if !f.IncludeDismissed {
		where = append(where, "status != ?")
		args = append(args, StatusDismissed)
	}

	q := `
SELECT full_name, github_id, url, description, language, license_spdx,
       has_ci, has_release, stars, forks, open_issues, good_first_issues, help_wanted_issues,
       topics_json, readme_excerpt, repo_created_at, repo_pushed_at, radar_name,
       llm_score, llm_category, llm_summary, llm_why_notable, llm_tags_json,
       is_noise, status, velocity_per_day, velocity_source,
       first_seen_at, last_seen_at, scored_at
FROM repos`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list repos: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var repos []Repo
	for rows.Next() {
		r, err := scanRepo(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan repo: %w", err)
		}
		r.RankScore = ComputeRankScore(r.LLMScore, r.VelocityPerDay)
		repos = append(repos, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating repos: %w", err)
	}

	sortBy := strings.ToLower(strings.TrimSpace(f.SortBy))
	var tasteProf TasteProfile
	if sortBy == "" || sortBy == SortByBalanced || sortBy == SortByRank {
		if tp, err := s.LoadTasteProfile(ctx); err == nil {
			tasteProf = tp
		}
	}
	rankKey := func(r Repo) float64 {
		return effectiveRankScore(r) + tasteProf.ScoreAdjustment(r.Language, r.Topics, r.LLMTags)
	}

	if sortBy == SortByBalanced {
		// Sort by effective rank score (+ local taste adjustment) first, then apply a per-radar
		// position penalty (-8.0 per rank) so leaders from every domain stay fairly interleaved.
		sort.SliceStable(repos, func(i, j int) bool {
			ei, ej := rankKey(repos[i]), rankKey(repos[j])
			if ei != ej {
				return ei > ej
			}
			if repos[i].Stars != repos[j].Stars {
				return repos[i].Stars > repos[j].Stars
			}
			return repos[i].FullName < repos[j].FullName
		})
		radarPos := make(map[string]int)
		balScores := make(map[string]float64, len(repos))
		for _, r := range repos {
			pos := radarPos[r.RadarName]
			radarPos[r.RadarName] = pos + 1
			balScores[r.FullName] = rankKey(r) - float64(pos)*8.0
		}
		sort.SliceStable(repos, func(i, j int) bool {
			bi, bj := balScores[repos[i].FullName], balScores[repos[j].FullName]
			if bi != bj {
				return bi > bj
			}
			ei, ej := rankKey(repos[i]), rankKey(repos[j])
			if ei != ej {
				return ei > ej
			}
			return repos[i].FullName < repos[j].FullName
		})
	} else {
		sort.SliceStable(repos, func(i, j int) bool {
			a, b := repos[i], repos[j]
			switch sortBy {
			case SortByScore:
				if a.LLMScore != b.LLMScore {
					return a.LLMScore > b.LLMScore
				}
				if a.VelocityPerDay != b.VelocityPerDay {
					return a.VelocityPerDay > b.VelocityPerDay
				}
			case SortByVelocity:
				if a.VelocityPerDay != b.VelocityPerDay {
					return a.VelocityPerDay > b.VelocityPerDay
				}
				if a.LLMScore != b.LLMScore {
					return a.LLMScore > b.LLMScore
				}
			case SortByStars:
				if a.Stars != b.Stars {
					return a.Stars > b.Stars
				}
			case SortByRecent:
				if !a.FirstSeenAt.Equal(b.FirstSeenAt) {
					return a.FirstSeenAt.After(b.FirstSeenAt)
				}
			default: // SortByRank
				ea, eb := rankKey(a), rankKey(b)
				if ea != eb {
					return ea > eb
				}
				if a.Stars != b.Stars {
					return a.Stars > b.Stars
				}
			}
			return a.FullName < b.FullName
		})
	}

	if f.Limit > 0 && len(repos) > f.Limit {
		repos = repos[:f.Limit]
	}
	return repos, nil
}

// UpdateReadmeExcerpt caches the cleaned README excerpt for an existing repository.
func (s *Store) UpdateReadmeExcerpt(ctx context.Context, fullName, excerpt string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE repos SET readme_excerpt = ? WHERE full_name = ?`, excerpt, fullName)
	if err != nil {
		return fmt.Errorf("failed to update readme_excerpt for %q: %w", fullName, err)
	}
	return nil
}

// ListReposForRescore returns stored repositories ordered by velocity for rescoring.
func (s *Store) ListReposForRescore(ctx context.Context, radarName string, includeDismissed bool, onlyUnscored bool, limit int) ([]Repo, error) {
	var where []string
	var args []any
	if strings.TrimSpace(radarName) != "" {
		where = append(where, "radar_name = ?")
		args = append(args, strings.TrimSpace(radarName))
	}
	if !includeDismissed {
		where = append(where, "status != ?")
		args = append(args, StatusDismissed)
	}
	if onlyUnscored {
		where = append(where, "scored_at IS NULL")
	}
	q := `
SELECT full_name, github_id, url, description, language, license_spdx,
       has_ci, has_release, stars, forks, open_issues, good_first_issues, help_wanted_issues,
       topics_json, readme_excerpt, repo_created_at, repo_pushed_at, radar_name,
       llm_score, llm_category, llm_summary, llm_why_notable, llm_tags_json,
       is_noise, status, velocity_per_day, velocity_source,
       first_seen_at, last_seen_at, scored_at
FROM repos`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY velocity_per_day DESC, stars DESC"
	if limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", limit)
	}

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list repos for rescore: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Repo
	for rows.Next() {
		r, err := scanRepo(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan repo for rescore: %w", err)
		}
		r.RankScore = ComputeRankScore(r.LLMScore, r.VelocityPerDay)
		out = append(out, r)
	}
	return out, rows.Err()
}

// DistinctRadars returns the distinct radar_name values stored in SQLite in sorted order.
func (s *Store) DistinctRadars(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT radar_name FROM repos WHERE radar_name != '' ORDER BY radar_name ASC`)
	if err != nil {
		return nil, fmt.Errorf("failed to get distinct radars: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// GetStats returns aggregate repository counts by review status.
func (s *Store) GetStats(ctx context.Context) (Stats, error) {
	const q = `
SELECT
    COUNT(*) AS total,
    COALESCE(SUM(CASE WHEN status = 'new' AND is_noise = 0 THEN 1 ELSE 0 END), 0),
    COALESCE(SUM(CASE WHEN status = 'seen' AND is_noise = 0 THEN 1 ELSE 0 END), 0),
    COALESCE(SUM(CASE WHEN status = 'bookmarked' AND is_noise = 0 THEN 1 ELSE 0 END), 0),
    COALESCE(SUM(CASE WHEN status = 'dismissed' AND is_noise = 0 THEN 1 ELSE 0 END), 0),
    COALESCE(SUM(CASE WHEN is_noise = 1 THEN 1 ELSE 0 END), 0)
FROM repos`
	var st Stats
	if err := s.db.QueryRowContext(ctx, q).Scan(&st.Total, &st.New, &st.Seen, &st.Bookmarked, &st.Dismissed, &st.Noise); err != nil {
		return Stats{}, fmt.Errorf("failed to get stats: %w", err)
	}
	return st, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanRepo(sc scanner) (Repo, error) {
	var r Repo
	var hasCI, hasRelease, isNoise int
	var topicsJSON, tagsJSON string
	var createdStr, pushedStr, firstSeenStr, lastSeenStr string
	var scoredAtStr sql.NullString

	err := sc.Scan(
		&r.FullName, &r.GitHubID, &r.URL, &r.Description, &r.Language, &r.LicenseSPDX,
		&hasCI, &hasRelease, &r.Stars, &r.Forks, &r.OpenIssues, &r.GoodFirstIssues, &r.HelpWantedIssues,
		&topicsJSON, &r.ReadmeExcerpt, &createdStr, &pushedStr, &r.RadarName,
		&r.LLMScore, &r.LLMCategory, &r.LLMSummary, &r.LLMWhyNotable, &tagsJSON,
		&isNoise, &r.Status, &r.VelocityPerDay, &r.VelocitySource,
		&firstSeenStr, &lastSeenStr, &scoredAtStr,
	)
	if err != nil {
		return Repo{}, err
	}

	r.HasCI = hasCI != 0
	r.HasRelease = hasRelease != 0
	r.IsNoise = isNoise != 0

	if err := json.Unmarshal([]byte(topicsJSON), &r.Topics); err != nil {
		r.Topics = nil
	}
	if err := json.Unmarshal([]byte(tagsJSON), &r.LLMTags); err != nil {
		r.LLMTags = nil
	}

	if r.RepoCreatedAt, err = parseTime(createdStr); err != nil {
		return Repo{}, fmt.Errorf("failed to parse repo_created_at %q: %w", createdStr, err)
	}
	if r.RepoPushedAt, err = parseTime(pushedStr); err != nil {
		return Repo{}, fmt.Errorf("failed to parse repo_pushed_at %q: %w", pushedStr, err)
	}
	if r.FirstSeenAt, err = parseTime(firstSeenStr); err != nil {
		return Repo{}, fmt.Errorf("failed to parse first_seen_at %q: %w", firstSeenStr, err)
	}
	if r.LastSeenAt, err = parseTime(lastSeenStr); err != nil {
		return Repo{}, fmt.Errorf("failed to parse last_seen_at %q: %w", lastSeenStr, err)
	}
	if scoredAtStr.Valid && scoredAtStr.String != "" {
		t, err := parseTime(scoredAtStr.String)
		if err != nil {
			return Repo{}, fmt.Errorf("failed to parse scored_at %q: %w", scoredAtStr.String, err)
		}
		r.ScoredAt = &t
	}
	return r, nil
}

func effectiveRankScore(r Repo) float64 {
	if r.ScoredAt == nil {
		v := math.Max(0, r.VelocityPerDay)
		return 70.0 + math.Min(30.0, 8.0*math.Log1p(v))
	}
	return r.RankScore
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func parseTime(s string) (time.Time, error) {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unsupported time format: %q", s)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
