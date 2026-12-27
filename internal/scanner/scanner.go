package scanner

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/filter"
	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/llm"
	"github.com/makesikann/prestar/internal/rank"
	"github.com/makesikann/prestar/internal/store"
)

// ScanOptions configures a radar scan run.
type ScanOptions struct {
	RadarName  string
	NoLLM      bool
	Now        time.Time
	OnProgress func(msg string)
}

// RadarReport summarizes the outcome of scanning a single radar profile.
type RadarReport struct {
	RadarName       string
	Fetched         int
	Filter          filter.FilterStats
	UpdatedKnown    int
	NewlyScored     int
	Qualified       int
	NoiseCount      int
	ScoreErrors     int
	SavedUnscored   int
	SkippedByBudget int
	RateLimit       github.RateLimit
}

// ScanReport aggregates all radar reports, RPD telemetry, and newly qualified repositories.
type ScanReport struct {
	Radars          []RadarReport
	NewQualified    []store.Repo
	LLMRequests     int
	SavedUnscored   int
	SkippedByBudget int
	FallbackSummary string
	Duration        time.Duration
}

// RescoreOptions configures re-evaluating stored repositories with the updated rubric.
type RescoreOptions struct {
	RadarName        string
	Limit            int
	IncludeDismissed bool
	OnlyUnscored     bool
	OnProgress       func(msg string)
}

// RescoreReport summarizes a `prestar rescore` run.
type RescoreReport struct {
	TotalSelected   int
	ReadmesFetched  int
	Rescored        int
	Qualified       int
	NoiseCount      int
	Errors          int
	LLMRequests     int
	FallbackSummary string
	ScoreHistogram  map[int]int
	Duration        time.Duration
}

// Run executes a full scan across the selected radar profiles, pooling new candidates
// across radars to minimize RPD requests via comparative multi-repo batch scoring.
func Run(ctx context.Context, cfg *config.Config, st *store.Store, ghClient *github.Client, scorer llm.Scorer, opts ScanOptions) (*ScanReport, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}
	if st == nil {
		return nil, fmt.Errorf("store cannot be nil")
	}
	if ghClient == nil {
		return nil, fmt.Errorf("github client cannot be nil")
	}

	now := opts.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	start := time.Now()

	radars, err := cfg.SelectRadars(opts.RadarName)
	if err != nil {
		return nil, err
	}
	if len(radars) == 0 {
		return nil, fmt.Errorf("aktif radar profili bulunamadı")
	}

	isNoop := opts.NoLLM || llm.IsNoop(scorer)
	report := &ScanReport{
		Radars: make([]RadarReport, len(radars)),
	}

	type queuedItem struct {
		radarIdx      int
		radarName     string
		radarPrompt   string
		minScore      int
		candidate     github.CandidateRepo
		cleanedReadme string
		initVel       float64
		initVelSrc    string
		isUpgrade     bool
	}

	var globalQueue []queuedItem
	seenInQueue := make(map[string]struct{})

	for rIdx, nr := range radars {
		if opts.OnProgress != nil {
			opts.OnProgress(fmt.Sprintf("Radar taranıyor: %s...", nr.Name))
		}

		res, err := ghClient.SearchRadar(ctx, nr.Radar, now)
		if err != nil {
			return nil, fmt.Errorf("radar %q taraması başarısız: %w", nr.Name, err)
		}

		rr := RadarReport{
			RadarName: nr.Name,
			Fetched:   len(res.Repos),
			RateLimit: res.RateLimit,
		}

		rules := filter.RulesForRadar(nr.Radar, cfg.Defaults)
		minScore := nr.Radar.EffectiveMinScore(cfg.Defaults)

		for _, c := range res.Repos {
			dec := filter.Evaluate(c, rules)
			rr.Filter.Record(dec)
			if !dec.Passed {
				continue
			}

			alreadyScored, existing, err := st.IsScored(ctx, c.FullName)
			if err != nil {
				return nil, fmt.Errorf("check scored %q: %w", c.FullName, err)
			}

			if existing != nil {
				snaps, err := st.GetSnapshots(ctx, c.FullName)
				if err != nil {
					return nil, fmt.Errorf("get snapshots %q: %w", c.FullName, err)
				}
				vel, velSrc := rank.CalculateVelocity(c.Stars, c.CreatedAt, now, snaps)
				if err := st.UpdateSeenRepo(ctx, store.RepoSeenUpdate{
					FullName:         c.FullName,
					URL:              c.URL,
					Description:      c.Description,
					Language:         c.Language,
					LicenseSPDX:      c.LicenseSPDX,
					HasCI:            c.HasCI,
					HasRelease:       c.HasRelease,
					Stars:            c.Stars,
					Forks:            c.Forks,
					OpenIssues:       c.OpenIssues,
					GoodFirstIssues:  c.GoodFirstIssues,
					HelpWantedIssues: c.HelpWantedIssues,
					Topics:           c.Topics,
					ReadmeExcerpt:    dec.CleanedReadme,
					RepoPushedAt:     c.PushedAt,
					VelocityPerDay:   vel,
					VelocitySource:   velSrc,
					SeenAt:           now,
				}); err != nil {
					return nil, fmt.Errorf("update seen %q: %w", c.FullName, err)
				}

				if alreadyScored || isNoop {
					rr.UpdatedKnown++
					continue
				}
				if _, dup := seenInQueue[c.FullName]; !dup {
					seenInQueue[c.FullName] = struct{}{}
					globalQueue = append(globalQueue, queuedItem{
						radarIdx:      rIdx,
						radarName:     nr.Name,
						radarPrompt:   nr.Radar.Prompt,
						minScore:      minScore,
						candidate:     c,
						cleanedReadme: dec.CleanedReadme,
						initVel:       vel,
						initVelSrc:    velSrc,
						isUpgrade:     true,
					})
				}
				continue
			}

			vel, velSrc := rank.InitialVelocity(c.Stars, c.CreatedAt, now)
			if isNoop {
				repo := &store.Repo{
					FullName:         c.FullName,
					GitHubID:         c.GitHubID,
					URL:              c.URL,
					Description:      c.Description,
					Language:         c.Language,
					LicenseSPDX:      c.LicenseSPDX,
					HasCI:            c.HasCI,
					HasRelease:       c.HasRelease,
					Stars:            c.Stars,
					Forks:            c.Forks,
					OpenIssues:       c.OpenIssues,
					GoodFirstIssues:  c.GoodFirstIssues,
					HelpWantedIssues: c.HelpWantedIssues,
					Topics:           c.Topics,
					ReadmeExcerpt:    dec.CleanedReadme,
					RepoCreatedAt:    c.CreatedAt,
					RepoPushedAt:     c.PushedAt,
					RadarName:        nr.Name,
					Status:           store.StatusNew,
					VelocityPerDay:   vel,
					VelocitySource:   velSrc,
					FirstSeenAt:      now,
					LastSeenAt:       now,
					ScoredAt:         nil,
				}
				repo.RankScore = rank.ComputeRank(repo.LLMScore, repo.VelocityPerDay)
				if err := st.SaveNewRepo(ctx, repo); err != nil {
					return nil, fmt.Errorf("save new repo %q: %w", c.FullName, err)
				}
				rr.Qualified++
				report.NewQualified = append(report.NewQualified, *repo)
				continue
			}

			if _, dup := seenInQueue[c.FullName]; !dup {
				seenInQueue[c.FullName] = struct{}{}
				globalQueue = append(globalQueue, queuedItem{
					radarIdx:      rIdx,
					radarName:     nr.Name,
					radarPrompt:   nr.Radar.Prompt,
					minScore:      minScore,
					candidate:     c,
					cleanedReadme: dec.CleanedReadme,
					initVel:       vel,
					initVelSrc:    velSrc,
					isUpgrade:     false,
				})
			}
		}

		report.Radars[rIdx] = rr
	}

	if len(globalQueue) > 0 {
		// Prioritize fastest-growing candidates first so RPD budget cap picks top rockets.
		sort.SliceStable(globalQueue, func(i, j int) bool {
			if globalQueue[i].initVel != globalQueue[j].initVel {
				return globalQueue[i].initVel > globalQueue[j].initVel
			}
			return globalQueue[i].candidate.Stars > globalQueue[j].candidate.Stars
		})

		if cfg.LLM.MaxReposPerScan > 0 && len(globalQueue) > cfg.LLM.MaxReposPerScan {
			trimmed := globalQueue[cfg.LLM.MaxReposPerScan:]
			for _, skipped := range trimmed {
				report.Radars[skipped.radarIdx].SkippedByBudget++
				report.SkippedByBudget++
			}
			globalQueue = globalQueue[:cfg.LLM.MaxReposPerScan]
		}

		batchSize := cfg.LLM.BatchSize
		if batchSize <= 0 {
			batchSize = 8
		}
		estReqs := (len(globalQueue) + batchSize - 1) / batchSize
		if opts.OnProgress != nil {
			opts.OnProgress(fmt.Sprintf("Toplam %d yeni aday %d'li paketlerle LLM'e gönderiliyor (~%d RPD isteği)...", len(globalQueue), batchSize, estReqs))
		}

		inputs := make([]llm.ScoreInput, len(globalQueue))
		for i, item := range globalQueue {
			inputs[i] = llm.ScoreInput{
				FullName:      item.candidate.FullName,
				Description:   item.candidate.Description,
				Language:      item.candidate.Language,
				LicenseSPDX:   item.candidate.LicenseSPDX,
				Stars:         item.candidate.Stars,
				Topics:        item.candidate.Topics,
				HasCI:         item.candidate.HasCI,
				HasRelease:    item.candidate.HasRelease,
				GoodFirst:     item.candidate.GoodFirstIssues,
				CleanedReadme: item.cleanedReadme,
				RadarName:     item.radarName,
				RadarPrompt:   item.radarPrompt,
				SummaryLang:   cfg.Language,
			}
		}

		results, rpdCalls := llm.ScoreBatchWithOptions(ctx, scorer, llm.BatchOptions{
			Concurrency:  cfg.LLM.Concurrency,
			BatchSize:    batchSize,
			RequestDelay: time.Duration(cfg.LLM.RequestDelayMs) * time.Millisecond,
		}, inputs)
		report.LLMRequests = rpdCalls
		if fs, ok := scorer.(*llm.FallbackScorer); ok {
			report.FallbackSummary = fs.Stats().SummaryLine()
		}

		for i, br := range results {
			item := globalQueue[i]
			rr := &report.Radars[item.radarIdx]
			if br.Err != nil {
				rr.ScoreErrors++
				// Zero-data-loss final fallback: save brand-new discoveries unscored ([--]) so nothing is lost.
				if cfg.LLM.SaveUnscoredOnFailure && !item.isUpgrade {
					unscoredRepo := &store.Repo{
						FullName:         item.candidate.FullName,
						GitHubID:         item.candidate.GitHubID,
						URL:              item.candidate.URL,
						Description:      item.candidate.Description,
						Language:         item.candidate.Language,
						LicenseSPDX:      item.candidate.LicenseSPDX,
						HasCI:            item.candidate.HasCI,
						HasRelease:       item.candidate.HasRelease,
						Stars:            item.candidate.Stars,
						Forks:            item.candidate.Forks,
						OpenIssues:       item.candidate.OpenIssues,
						GoodFirstIssues:  item.candidate.GoodFirstIssues,
						HelpWantedIssues: item.candidate.HelpWantedIssues,
						Topics:           item.candidate.Topics,
						ReadmeExcerpt:    item.cleanedReadme,
						RepoCreatedAt:    item.candidate.CreatedAt,
						RepoPushedAt:     item.candidate.PushedAt,
						RadarName:        item.radarName,
						Status:           store.StatusNew,
						VelocityPerDay:   item.initVel,
						VelocitySource:   item.initVelSrc,
						FirstSeenAt:      now,
						LastSeenAt:       now,
						ScoredAt:         nil,
					}
					unscoredRepo.RankScore = rank.ComputeRank(0, unscoredRepo.VelocityPerDay)
					if saveErr := st.SaveNewRepo(ctx, unscoredRepo); saveErr == nil {
						rr.SavedUnscored++
						report.SavedUnscored++
						report.NewQualified = append(report.NewQualified, *unscoredRepo)
					}
				}
				continue
			}
			rr.NewlyScored++
			if br.Result.IsNoise {
				rr.NoiseCount++
			}

			scoredAt := now
			if item.isUpgrade {
				if err := st.UpgradeRepoScore(ctx, item.candidate.FullName, br.Result.Score, br.Result.Category, br.Result.Summary, br.Result.WhyNotable, br.Result.Tags, br.Result.IsNoise, scoredAt); err != nil {
					return nil, fmt.Errorf("upgrade repo %q: %w", item.candidate.FullName, err)
				}
				if !br.Result.IsNoise && br.Result.Score >= item.minScore {
					if updated, err := st.GetRepo(ctx, item.candidate.FullName); err == nil && updated != nil {
						rr.Qualified++
						report.NewQualified = append(report.NewQualified, *updated)
					}
				}
				continue
			}

			repo := &store.Repo{
				FullName:         item.candidate.FullName,
				GitHubID:         item.candidate.GitHubID,
				URL:              item.candidate.URL,
				Description:      item.candidate.Description,
				Language:         item.candidate.Language,
				LicenseSPDX:      item.candidate.LicenseSPDX,
				HasCI:            item.candidate.HasCI,
				HasRelease:       item.candidate.HasRelease,
				Stars:            item.candidate.Stars,
				Forks:            item.candidate.Forks,
				OpenIssues:       item.candidate.OpenIssues,
				GoodFirstIssues:  item.candidate.GoodFirstIssues,
				HelpWantedIssues: item.candidate.HelpWantedIssues,
				Topics:           item.candidate.Topics,
				ReadmeExcerpt:    item.cleanedReadme,
				RepoCreatedAt:    item.candidate.CreatedAt,
				RepoPushedAt:     item.candidate.PushedAt,
				RadarName:        item.radarName,
				LLMScore:         br.Result.Score,
				LLMCategory:      br.Result.Category,
				LLMSummary:       br.Result.Summary,
				LLMWhyNotable:    br.Result.WhyNotable,
				LLMTags:          br.Result.Tags,
				IsNoise:          br.Result.IsNoise,
				Status:           store.StatusNew,
				VelocityPerDay:   item.initVel,
				VelocitySource:   item.initVelSrc,
				FirstSeenAt:      now,
				LastSeenAt:       now,
				ScoredAt:         &scoredAt,
			}
			repo.RankScore = rank.ComputeRank(repo.LLMScore, repo.VelocityPerDay)
			if err := st.SaveNewRepo(ctx, repo); err != nil {
				return nil, fmt.Errorf("save scored repo %q: %w", item.candidate.FullName, err)
			}
			if !br.Result.IsNoise && br.Result.Score >= item.minScore {
				rr.Qualified++
				report.NewQualified = append(report.NewQualified, *repo)
			}
		}
	}

	report.Duration = time.Since(start)
	return report, nil
}

// Rescore re-evaluates existing stored repositories using the current ruthless rubric
// and comparative multi-repo batching while preserving user triage status and star snapshots.
func Rescore(ctx context.Context, cfg *config.Config, st *store.Store, ghClient *github.Client, scorer llm.Scorer, opts RescoreOptions) (*RescoreReport, error) {
	if cfg == nil || st == nil {
		return nil, fmt.Errorf("config and store are required")
	}
	if llm.IsNoop(scorer) {
		return nil, fmt.Errorf("rescore için aktif bir LLM sağlayıcısı gereklidir")
	}

	start := time.Now()
	repos, err := st.ListReposForRescore(ctx, opts.RadarName, opts.IncludeDismissed, opts.OnlyUnscored, opts.Limit)
	if err != nil {
		return nil, err
	}
	rep := &RescoreReport{
		TotalSelected:  len(repos),
		ScoreHistogram: make(map[int]int),
	}
	if len(repos) == 0 {
		rep.Duration = time.Since(start)
		return rep, nil
	}

	// Backfill missing readme_excerpt from GitHub GraphQL in aliased batches of 15.
	var missingReadme []string
	for _, r := range repos {
		if r.ReadmeExcerpt == "" {
			missingReadme = append(missingReadme, r.FullName)
		}
	}
	if len(missingReadme) > 0 && ghClient != nil && ghClient.Token != "" {
		if opts.OnProgress != nil {
			opts.OnProgress(fmt.Sprintf("%d kayıt için eksik README önbelleği GitHub GraphQL'den tamamlanıyor...", len(missingReadme)))
		}
		fetched, err := ghClient.FetchReadmes(ctx, missingReadme)
		if err != nil {
			return nil, fmt.Errorf("eksik README'ler çekilemedi: %w", err)
		}
		maxChars := cfg.Defaults.ReadmeMaxChars
		if maxChars <= 0 {
			maxChars = 2400
		}
		for i := range repos {
			if repos[i].ReadmeExcerpt == "" {
				if raw, ok := fetched[repos[i].FullName]; ok && raw != "" {
					cleaned, _ := filter.CleanReadme(raw, maxChars)
					repos[i].ReadmeExcerpt = cleaned
					_ = st.UpdateReadmeExcerpt(ctx, repos[i].FullName, cleaned)
					rep.ReadmesFetched++
				}
			}
		}
	}

	batchSize := cfg.LLM.BatchSize
	if batchSize <= 0 {
		batchSize = 8
	}
	estReqs := (len(repos) + batchSize - 1) / batchSize
	if opts.OnProgress != nil {
		opts.OnProgress(fmt.Sprintf("%d repo %d'li karşılaştırmalı paketlerle yeniden puanlanıyor (~%d RPD isteği)...", len(repos), batchSize, estReqs))
	}

	inputs := make([]llm.ScoreInput, len(repos))
	for i, r := range repos {
		var radarPrompt string
		if rc, ok := cfg.Radars[r.RadarName]; ok {
			radarPrompt = rc.Prompt
		}
		readme := r.ReadmeExcerpt
		if readme == "" {
			readme = r.Description
		}
		inputs[i] = llm.ScoreInput{
			FullName:      r.FullName,
			Description:   r.Description,
			Language:      r.Language,
			LicenseSPDX:   r.LicenseSPDX,
			Stars:         r.Stars,
			Topics:        r.Topics,
			HasCI:         r.HasCI,
			HasRelease:    r.HasRelease,
			GoodFirst:     r.GoodFirstIssues,
			CleanedReadme: readme,
			RadarName:     r.RadarName,
			RadarPrompt:   radarPrompt,
			SummaryLang:   cfg.Language,
		}
	}

	results, rpdCalls := llm.ScoreBatchWithOptions(ctx, scorer, llm.BatchOptions{
		Concurrency:  cfg.LLM.Concurrency,
		BatchSize:    batchSize,
		RequestDelay: time.Duration(cfg.LLM.RequestDelayMs) * time.Millisecond,
	}, inputs)
	rep.LLMRequests = rpdCalls
	if fs, ok := scorer.(*llm.FallbackScorer); ok {
		rep.FallbackSummary = fs.Stats().SummaryLine()
	}

	now := time.Now().UTC()
	for i, br := range results {
		if br.Err != nil {
			rep.Errors++
			continue
		}
		r := repos[i]
		minScore := cfg.Defaults.MinScore
		if rc, ok := cfg.Radars[r.RadarName]; ok {
			minScore = rc.EffectiveMinScore(cfg.Defaults)
		}
		if err := st.UpgradeRepoScore(ctx, r.FullName, br.Result.Score, br.Result.Category, br.Result.Summary, br.Result.WhyNotable, br.Result.Tags, br.Result.IsNoise, now); err != nil {
			rep.Errors++
			continue
		}
		rep.Rescored++
		rep.ScoreHistogram[br.Result.Score]++
		if br.Result.IsNoise {
			rep.NoiseCount++
		} else if br.Result.Score >= minScore {
			rep.Qualified++
		}
	}

	rep.Duration = time.Since(start)
	return rep, nil
}
