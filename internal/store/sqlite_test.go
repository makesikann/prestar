package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "prestar.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(%q): %v", dbPath, err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestSaveIsScoredAndUpdateSeenPreservesTriageAndLLM(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	now := time.Now().UTC().Truncate(time.Second)
	scoredAt := now
	repo := &Repo{
		FullName:         "makesikann/example-cli",
		GitHubID:         12345,
		URL:              "https://github.com/makesikann/example-cli",
		Description:      "Fast Go CLI",
		Language:         "Go",
		LicenseSPDX:      "MIT",
		HasCI:            true,
		HasRelease:       true,
		Stars:            42,
		Forks:            3,
		OpenIssues:       5,
		GoodFirstIssues:  2,
		HelpWantedIssues: 1,
		Topics:           []string{"cli", "go"},
		RepoCreatedAt:    now.Add(-72 * time.Hour),
		RepoPushedAt:     now.Add(-2 * time.Hour),
		RadarName:        "early-ai-cli",
		LLMScore:         9,
		LLMCategory:      "CLI",
		LLMSummary:       "Harika bir Go CLI aracı.",
		LLMWhyNotable:    "Sıfır bağımlılıkla çalışıyor.",
		LLMTags:          []string{"go", "cli"},
		IsNoise:          false,
		Status:           StatusNew,
		VelocityPerDay:   14.0,
		VelocitySource:   VelocitySourceAge,
		FirstSeenAt:      now,
		LastSeenAt:       now,
		ScoredAt:         &scoredAt,
	}

	if err := st.SaveNewRepo(ctx, repo); err != nil {
		t.Fatalf("SaveNewRepo: %v", err)
	}

	scored, got, err := st.IsScored(ctx, repo.FullName)
	if err != nil || !scored || got == nil {
		t.Fatalf("IsScored failed: scored=%v err=%v", scored, err)
	}
	if got.LLMScore != 9 || got.Status != StatusNew {
		t.Fatalf("unexpected stored repo: %+v", got)
	}

	// Repoyu yer imine ekle.
	if err := st.UpdateStatus(ctx, repo.FullName, StatusBookmarked); err != nil {
		t.Fatalf("UpdateStatus: %v", err)
	}

	// 5 dakika içinde aynı yıldız sayısıyla UpdateSeenRepo -> yinelenen anlık görüntü EKLEMEMELİ.
	if err := st.UpdateSeenRepo(ctx, RepoSeenUpdate{
		FullName:       repo.FullName,
		URL:            repo.URL,
		Description:    "Fast Go CLI v2",
		Language:       "Go",
		LicenseSPDX:    "MIT",
		HasCI:          true,
		HasRelease:     true,
		Stars:          42,
		Forks:          4,
		RepoPushedAt:   now,
		VelocityPerDay: 14.0,
		VelocitySource: VelocitySourceAge,
		SeenAt:         now.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("UpdateSeenRepo same stars: %v", err)
	}
	snaps, err := st.GetSnapshots(ctx, repo.FullName)
	if err != nil || len(snaps) != 1 {
		t.Fatalf("expected 1 snapshot after dedup, got %d (err=%v)", len(snaps), err)
	}

	// Daha sonra yeni yıldızlarla UpdateSeenRepo -> anlık görüntü ekler, bookmarked ve LLM alanlarını korur.
	if err := st.UpdateSeenRepo(ctx, RepoSeenUpdate{
		FullName:       repo.FullName,
		URL:            repo.URL,
		Description:    "Fast Go CLI v2",
		Language:       "Go",
		LicenseSPDX:    "MIT",
		HasCI:          true,
		HasRelease:     true,
		Stars:          70,
		Forks:          5,
		RepoPushedAt:   now.Add(6 * time.Hour),
		VelocityPerDay: 28.0,
		VelocitySource: VelocitySourceSnapshot,
		SeenAt:         now.Add(6 * time.Hour),
	}); err != nil {
		t.Fatalf("UpdateSeenRepo new stars: %v", err)
	}

	snaps, err = st.GetSnapshots(ctx, repo.FullName)
	if err != nil || len(snaps) != 2 {
		t.Fatalf("expected 2 snapshots, got %d (err=%v)", len(snaps), err)
	}
	after, err := st.GetRepo(ctx, repo.FullName)
	if err != nil {
		t.Fatalf("GetRepo: %v", err)
	}
	if after.Status != StatusBookmarked || after.LLMScore != 9 || after.LLMSummary != "Harika bir Go CLI aracı." {
		t.Fatalf("triage or LLM fields were overwritten: %+v", after)
	}
	if after.Stars != 70 || after.VelocitySource != VelocitySourceSnapshot {
		t.Fatalf("expected updated stars=70 and snapshot velocity, got %+v", after)
	}
}

func TestListReposFiltersSortingAndStats(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	now := time.Now().UTC().Truncate(time.Second)

	repos := []*Repo{
		{
			FullName:       "org/high-score",
			GitHubID:       1,
			URL:            "https://github.com/org/high-score",
			RepoCreatedAt:  now.Add(-48 * time.Hour),
			RepoPushedAt:   now,
			RadarName:      "early-ai-cli",
			LLMScore:       9,
			Status:         StatusNew,
			VelocityPerDay: 2.0,
			FirstSeenAt:    now.Add(-2 * time.Hour),
			LastSeenAt:     now,
		},
		{
			FullName:       "org/rocket-vel",
			GitHubID:       2,
			URL:            "https://github.com/org/rocket-vel",
			RepoCreatedAt:  now.Add(-24 * time.Hour),
			RepoPushedAt:   now,
			RadarName:      "early-ai-cli",
			LLMScore:       8,
			Status:         StatusBookmarked,
			VelocityPerDay: 50.0,
			FirstSeenAt:    now.Add(-1 * time.Hour),
			LastSeenAt:     now,
		},
		{
			FullName:       "org/dismissed-one",
			GitHubID:       3,
			URL:            "https://github.com/org/dismissed-one",
			RepoCreatedAt:  now.Add(-24 * time.Hour),
			RepoPushedAt:   now,
			RadarName:      "oss-contrib",
			LLMScore:       8,
			Status:         StatusDismissed,
			VelocityPerDay: 5.0,
			FirstSeenAt:    now,
			LastSeenAt:     now,
		},
		{
			FullName:       "org/noise-one",
			GitHubID:       4,
			URL:            "https://github.com/org/noise-one",
			RepoCreatedAt:  now.Add(-24 * time.Hour),
			RepoPushedAt:   now,
			RadarName:      "early-ai-cli",
			LLMScore:       3,
			IsNoise:        true,
			Status:         StatusNew,
			VelocityPerDay: 1.0,
			FirstSeenAt:    now,
			LastSeenAt:     now,
		},
	}
	for _, r := range repos {
		if err := st.SaveNewRepo(ctx, r); err != nil {
			t.Fatalf("SaveNewRepo(%s): %v", r.FullName, err)
		}
	}

	// Varsayılan ListRepos gürültü ve reddedilen (dismissed) repoları hariç tutar.
	got, err := st.ListRepos(ctx, ListFilter{SortBy: SortByRank})
	if err != nil {
		t.Fatalf("ListRepos rank: %v", err)
	}
	if len(got) != 2 || got[0].FullName != "org/rocket-vel" {
		t.Fatalf("expected org/rocket-vel first by rank, got %+v", got)
	}

	// SortByScore 9 puanı 8'in önüne koyar.
	gotScore, err := st.ListRepos(ctx, ListFilter{SortBy: SortByScore})
	if err != nil || len(gotScore) != 2 || gotScore[0].FullName != "org/high-score" {
		t.Fatalf("expected org/high-score first by score, got %+v, err=%v", gotScore, err)
	}

	// İstatistik kontrolü.
	stats, err := st.GetStats(ctx)
	if err != nil {
		t.Fatalf("GetStats: %v", err)
	}
	if stats.Total != 4 || stats.New != 1 || stats.Bookmarked != 1 || stats.Dismissed != 1 || stats.Noise != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestSortByBalancedInterleavesRadars(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	now := time.Now().UTC().Truncate(time.Second)

	items := []*Repo{
		{FullName: "ai/one", GitHubID: 10, URL: "https://github.com/ai/one", RepoCreatedAt: now, RepoPushedAt: now, RadarName: "early-ai", LLMScore: 8, VelocityPerDay: 12.0, Status: StatusNew, FirstSeenAt: now, LastSeenAt: now, ScoredAt: &now},
		{FullName: "ai/two", GitHubID: 11, URL: "https://github.com/ai/two", RepoCreatedAt: now, RepoPushedAt: now, RadarName: "early-ai", LLMScore: 8, VelocityPerDay: 11.0, Status: StatusNew, FirstSeenAt: now, LastSeenAt: now, ScoredAt: &now},
		{FullName: "ai/three", GitHubID: 12, URL: "https://github.com/ai/three", RepoCreatedAt: now, RepoPushedAt: now, RadarName: "early-ai", LLMScore: 8, VelocityPerDay: 10.0, Status: StatusNew, FirstSeenAt: now, LastSeenAt: now, ScoredAt: &now},
		{FullName: "sys/kernel", GitHubID: 13, URL: "https://github.com/sys/kernel", RepoCreatedAt: now, RepoPushedAt: now, RadarName: "systems-infra", LLMScore: 8, VelocityPerDay: 9.0, Status: StatusNew, FirstSeenAt: now, LastSeenAt: now, ScoredAt: &now},
	}
	for _, r := range items {
		if err := st.SaveNewRepo(ctx, r); err != nil {
			t.Fatalf("SaveNewRepo: %v", err)
		}
	}

	got, err := st.ListRepos(ctx, ListFilter{SortBy: SortByBalanced})
	if err != nil || len(got) != 4 {
		t.Fatalf("ListRepos balanced: len=%d err=%v", len(got), err)
	}
	// Saf rank sıralamasında sys/kernel 4. olurdu; dengeli dağılımda (systems-infra 1.'si) 2. sıraya yükselir.
	if got[0].FullName != "ai/one" || got[1].FullName != "sys/kernel" {
		t.Fatalf("expected [ai/one, sys/kernel, ...], got [%s, %s, %s, %s]", got[0].FullName, got[1].FullName, got[2].FullName, got[3].FullName)
	}
}

func TestSeenStatusAndMarkAllNewAsSeen(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	now := time.Now().UTC().Truncate(time.Second)

	items := []*Repo{
		{FullName: "org/new-a", GitHubID: 1, URL: "https://github.com/org/new-a", RepoCreatedAt: now, RepoPushedAt: now, RadarName: "systems-infra", LLMScore: 8, Status: StatusNew, FirstSeenAt: now, LastSeenAt: now, ScoredAt: &now},
		{FullName: "org/new-b", GitHubID: 2, URL: "https://github.com/org/new-b", RepoCreatedAt: now, RepoPushedAt: now, RadarName: "early-ai", LLMScore: 9, Status: StatusNew, FirstSeenAt: now, LastSeenAt: now, ScoredAt: &now},
		{FullName: "org/bm", GitHubID: 3, URL: "https://github.com/org/bm", RepoCreatedAt: now, RepoPushedAt: now, RadarName: "systems-infra", LLMScore: 9, Status: StatusBookmarked, FirstSeenAt: now, LastSeenAt: now, ScoredAt: &now},
		{FullName: "org/dis", GitHubID: 4, URL: "https://github.com/org/dis", RepoCreatedAt: now, RepoPushedAt: now, RadarName: "systems-infra", LLMScore: 8, Status: StatusDismissed, FirstSeenAt: now, LastSeenAt: now, ScoredAt: &now},
	}
	for _, r := range items {
		if err := st.SaveNewRepo(ctx, r); err != nil {
			t.Fatalf("SaveNewRepo: %v", err)
		}
	}

	// Yalnızca systems-infra yeni repolarını seen olarak işaretle.
	n, err := st.MarkAllNewAsSeen(ctx, "systems-infra", 7)
	if err != nil || n != 1 {
		t.Fatalf("expected 1 repo marked seen, got n=%d err=%v", n, err)
	}

	// NEW içinde artık sadece org/new-b; ALL (dismissed hariç) içinde 3 (new-a, new-b, bm); DISMISSED içinde 1 bulunur.
	newRepos, _ := st.ListRepos(ctx, ListFilter{Status: StatusNew})
	if len(newRepos) != 1 || newRepos[0].FullName != "org/new-b" {
		t.Fatalf("expected only org/new-b in NEW, got %+v", newRepos)
	}
	allRepos, _ := st.ListRepos(ctx, ListFilter{Status: "all"})
	if len(allRepos) != 3 {
		t.Fatalf("expected 3 repos in ALL (new+seen+bookmarked), got %d", len(allRepos))
	}
	disRepos, _ := st.ListRepos(ctx, ListFilter{Status: StatusDismissed})
	if len(disRepos) != 1 || disRepos[0].FullName != "org/dis" {
		t.Fatalf("expected 1 dismissed repo, got %+v", disRepos)
	}

	stats, err := st.GetStats(ctx)
	if err != nil || stats.New != 1 || stats.Seen != 1 || stats.Bookmarked != 1 || stats.Dismissed != 1 {
		t.Fatalf("unexpected stats after MarkAllNewAsSeen: %+v, err=%v", stats, err)
	}
}

func TestSaveNewRepoUpsertPreservesSnapshotsAndTriage(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	now := time.Now().UTC().Truncate(time.Second)
	scoredAt1 := now

	if err := st.SaveNewRepo(ctx, &Repo{
		FullName:      "org/upsert-test",
		GitHubID:      101,
		URL:           "https://github.com/org/upsert-test",
		Stars:         10,
		RepoCreatedAt: now.Add(-48 * time.Hour),
		RepoPushedAt:  now,
		RadarName:     "devtools-cli",
		LLMScore:      7,
		LLMCategory:   "CLI",
		Status:        StatusNew,
		FirstSeenAt:   now,
		LastSeenAt:    now,
		ScoredAt:      &scoredAt1,
	}); err != nil {
		t.Fatalf("initial SaveNewRepo: %v", err)
	}
	if err := st.UpdateStatus(ctx, "org/upsert-test", StatusBookmarked); err != nil {
		t.Fatalf("UpdateStatus: %v", err)
	}
	if err := st.UpdateSeenRepo(ctx, RepoSeenUpdate{
		FullName:     "org/upsert-test",
		URL:          "https://github.com/org/upsert-test",
		Stars:        20,
		RepoPushedAt: now.Add(6 * time.Hour),
		SeenAt:       now.Add(6 * time.Hour),
	}); err != nil {
		t.Fatalf("UpdateSeenRepo: %v", err)
	}

	scoredAt2 := now.Add(12 * time.Hour)
	if err := st.SaveNewRepo(ctx, &Repo{
		FullName:      "org/upsert-test",
		GitHubID:      101,
		URL:           "https://github.com/org/upsert-test",
		Stars:         30,
		RepoCreatedAt: now.Add(24 * time.Hour),
		RepoPushedAt:  now.Add(12 * time.Hour),
		RadarName:     "devtools-cli",
		LLMScore:      9,
		LLMCategory:   "CLI",
		Status:        StatusNew,
		FirstSeenAt:   now.Add(24 * time.Hour),
		LastSeenAt:    now.Add(12 * time.Hour),
		ScoredAt:      &scoredAt2,
	}); err != nil {
		t.Fatalf("upsert SaveNewRepo: %v", err)
	}

	snaps, err := st.GetSnapshots(ctx, "org/upsert-test")
	if err != nil || len(snaps) != 3 {
		t.Fatalf("expected 3 snapshots preserved, got %d (err=%v)", len(snaps), err)
	}
	got, err := st.GetRepo(ctx, "org/upsert-test")
	if err != nil {
		t.Fatalf("GetRepo: %v", err)
	}
	if got.Status != StatusBookmarked || got.LLMScore != 9 || got.Stars != 30 || !got.FirstSeenAt.Equal(now) {
		t.Fatalf("unexpected repo after upsert: %+v", got)
	}

	// Puanlanmamış SaveNewRepo mevcut LLM puanını veya scored_at değerini ezmemeli.
	if err := st.SaveNewRepo(ctx, &Repo{
		FullName:      "org/upsert-test",
		GitHubID:      101,
		URL:           "https://github.com/org/upsert-test",
		Stars:         35,
		RepoCreatedAt: now,
		RepoPushedAt:  now.Add(13 * time.Hour),
		RadarName:     "devtools-cli",
		FirstSeenAt:   now,
		LastSeenAt:    now.Add(13 * time.Hour),
		ScoredAt:      nil,
	}); err != nil {
		t.Fatalf("unscored SaveNewRepo: %v", err)
	}
	got2, err := st.GetRepo(ctx, "org/upsert-test")
	if err != nil {
		t.Fatalf("GetRepo after unscored upsert: %v", err)
	}
	if got2.LLMScore != 9 || got2.ScoredAt == nil {
		t.Fatalf("expected existing LLMScore=9 and non-nil ScoredAt preserved, got %+v", got2)
	}
}
