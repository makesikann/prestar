package scanner

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/filter"
	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/i18n"
	"github.com/makesikann/prestar/internal/llm"
	"github.com/makesikann/prestar/internal/rank"
	"github.com/makesikann/prestar/internal/store"
)

// ScanOptions, bir radar tarama çalıştırmasını yapılandırır.
type ScanOptions struct {
	RadarName  string
	NoLLM      bool
	Now        time.Time
	OnProgress func(msg string)
}

// RadarReport, tek bir radar profilinin tarama sonucunu özetler.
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

// ScanReport, tüm radar raporlarını, RPD telemetrisini ve yeni uygun repoları bir araya getirir.
type ScanReport struct {
	Radars          []RadarReport
	NewQualified    []store.Repo
	LLMRequests     int
	SavedUnscored   int
	SkippedByBudget int
	DBErrors        int
	FirstError      string
	AnonymousGitHub bool
	QuotaHint       string
	FallbackSummary string
	Duration        time.Duration
}

// RescoreOptions, depolanan repoların güncel değerlendirme ölçütüyle yeniden puanlanmasını yapılandırır.
type RescoreOptions struct {
	RadarName        string
	Limit            int
	IncludeDismissed bool
	OnlyUnscored     bool
	OnProgress       func(msg string)
}

// RescoreReport, bir `prestar rescore` çalıştırmasını özetler.
type RescoreReport struct {
	TotalSelected   int
	ReadmesFetched  int
	Rescored        int
	Qualified       int
	NoiseCount      int
	Errors          int
	DBErrors        int
	FirstError      string
	LLMRequests     int
	FallbackSummary string
	ScoreHistogram  map[int]int
	Duration        time.Duration
}

// Run, seçilen radar profillerinde tam tarama yapar; karşılaştırmalı çoklu repo toplu puanlama
// ile RPD isteklerini en aza indirmek için yeni adayları radarlar arasında havuzda toplar.
func Run(ctx context.Context, cfg *config.Config, st *store.Store, ghClient *github.Client, scorer llm.Scorer, opts ScanOptions) (*ScanReport, error) {
	if cfg == nil {
		return nil, fmt.Errorf("%s", i18n.T("config cannot be nil", "config nil olamaz"))
	}
	if st == nil {
		return nil, fmt.Errorf("%s", i18n.T("store cannot be nil", "store nil olamaz"))
	}
	if ghClient == nil {
		return nil, fmt.Errorf("%s", i18n.T("GitHub client cannot be nil", "GitHub istemcisi nil olamaz"))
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
		return nil, fmt.Errorf("%s", i18n.T("no active radar profiles found", "aktif radar profili bulunamadı"))
	}

	isNoop := opts.NoLLM || llm.IsNoop(scorer)
	report := &ScanReport{
		Radars: make([]RadarReport, len(radars)),
	}

	var globalQueue []queuedItem
	seenInQueue := make(map[string]struct{})

	for rIdx, nr := range radars {
		if opts.OnProgress != nil {
			opts.OnProgress(fmt.Sprintf(i18n.T("Scanning radar: %s...", "Radar taranıyor: %s..."), nr.Name))
		}

		res, err := ghClient.SearchRadar(ctx, nr.Radar, now)
		if err != nil {
			var rlErr *github.RateLimitError
			if errors.As(err, &rlErr) && rIdx > 0 {
				// Preserve already-collected candidates from earlier radars instead of aborting the whole scan.
				report.Radars = report.Radars[:rIdx]
				report.AnonymousGitHub = report.AnonymousGitHub || rlErr.Anonymous
				report.QuotaHint = fmt.Sprintf(i18n.T(
					"Scanned %d/%d radars before hitting GitHub rate limit. %s",
					"GitHub hız sınırına takılmadan önce %d/%d radar tarandı. %s",
				), rIdx, len(radars), rlErr.Error())
				break
			}
			return nil, fmt.Errorf(i18n.T("radar %q scan failed: %w", "radar %q taraması başarısız: %w"), nr.Name, err)
		}

		rr := RadarReport{
			RadarName: nr.Name,
			Fetched:   len(res.Repos),
			RateLimit: res.RateLimit,
		}

		rules := filter.RulesForRadar(nr.Radar, cfg.Defaults)
		if res.Anonymous {
			// Anonymous REST search does not inspect workflows/releases to save quota.
			rules.RequireCIOrRelease = false
			report.AnonymousGitHub = true
			if res.RateLimit.Remaining <= 2 {
				report.QuotaHint = fmt.Sprintf(i18n.T(
					"Anonymous GitHub search quota is low (%d left/min). Run 'prestar auth login' to connect your account for 5,000 req/hr and CI/release signals.",
					"Anonim GitHub arama kotası azaldı (%d kalan/dk). 5.000 istek/saat ve CI/release sinyalleri için 'prestar auth login' ile hesabınızı bağlayın.",
				), res.RateLimit.Remaining)
			}
		}
		minScore := nr.Radar.EffectiveMinScore(cfg.Defaults)

		for _, c := range res.Repos {
			dec := filter.Evaluate(c, rules)
			rr.Filter.Record(dec)
			if !dec.Passed {
				continue
			}

			alreadyScored, existing, err := st.IsScored(ctx, c.FullName)
			if err != nil {
				return nil, fmt.Errorf(i18n.T("failed to check scoring status for %q: %w", "puanlama durumu kontrol edilemedi %q: %w"), c.FullName, err)
			}

			if existing != nil {
				snaps, err := st.GetSnapshots(ctx, c.FullName)
				if err != nil {
					return nil, fmt.Errorf(i18n.T("failed to fetch snapshots for %q: %w", "anlık görüntüler getirilemedi %q: %w"), c.FullName, err)
				}
				vel, velSrc := rank.CalculateVelocity(c.Stars, c.CreatedAt, now, snaps)
				hasCI, hasRelease := c.HasCI, c.HasRelease
				gfi, hw := c.GoodFirstIssues, c.HelpWantedIssues
				if res.Anonymous {
					// Anonymous REST search does not populate CI/release/label counts; keep existing values.
					hasCI = existing.HasCI
					hasRelease = existing.HasRelease
					gfi = existing.GoodFirstIssues
					hw = existing.HelpWantedIssues
				}
				if err := st.UpdateSeenRepo(ctx, store.RepoSeenUpdate{
					FullName:         c.FullName,
					URL:              c.URL,
					Description:      c.Description,
					Language:         c.Language,
					LicenseSPDX:      c.LicenseSPDX,
					HasCI:            hasCI,
					HasRelease:       hasRelease,
					Stars:            c.Stars,
					Forks:            c.Forks,
					OpenIssues:       c.OpenIssues,
					GoodFirstIssues:  gfi,
					HelpWantedIssues: hw,
					Topics:           c.Topics,
					ReadmeExcerpt:    dec.CleanedReadme,
					RepoPushedAt:     c.PushedAt,
					VelocityPerDay:   vel,
					VelocitySource:   velSrc,
					SeenAt:           now,
				}); err != nil {
					return nil, fmt.Errorf(i18n.T("failed to update seen repo %q: %w", "görülen repo güncellenemedi %q: %w"), c.FullName, err)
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
					return nil, fmt.Errorf(i18n.T("failed to save new repo %q: %w", "yeni repo kaydedilemedi %q: %w"), c.FullName, err)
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
		// RPD bütçe sınırı en hızlı yükselenleri seçsin diye en hızlı büyüyen adayları öne al.
		sort.SliceStable(globalQueue, func(i, j int) bool {
			if globalQueue[i].initVel != globalQueue[j].initVel {
				return globalQueue[i].initVel > globalQueue[j].initVel
			}
			return globalQueue[i].candidate.Stars > globalQueue[j].candidate.Stars
		})

		if cfg.LLM.MaxReposPerScan > 0 && len(globalQueue) > cfg.LLM.MaxReposPerScan {
			trimmed := globalQueue[cfg.LLM.MaxReposPerScan:]
			for _, skipped := range trimmed {
				rr := &report.Radars[skipped.radarIdx]
				rr.SkippedByBudget++
				report.SkippedByBudget++
				if cfg.LLM.SaveUnscoredOnFailure && !skipped.isUpgrade {
					unscoredRepo := buildUnscoredRepo(skipped, now)
					if saveErr := st.SaveNewRepo(ctx, unscoredRepo); saveErr != nil {
						report.DBErrors++
						if report.FirstError == "" {
							report.FirstError = fmt.Sprintf("%s: %v", skipped.candidate.FullName, saveErr)
						}
					} else {
						rr.SavedUnscored++
						report.SavedUnscored++
						report.NewQualified = append(report.NewQualified, *unscoredRepo)
					}
				}
			}
			globalQueue = globalQueue[:cfg.LLM.MaxReposPerScan]
		}

		batchSize := cfg.LLM.BatchSize
		if batchSize <= 0 {
			batchSize = 8
		}
		estReqs := (len(globalQueue) + batchSize - 1) / batchSize
		if opts.OnProgress != nil {
			opts.OnProgress(fmt.Sprintf(
				i18n.T(
					"Sending %d new candidates to LLM in batches of %d (~%d RPD requests)...",
					"Toplam %d yeni aday %d'li paketlerle LLM'e gönderiliyor (~%d RPD isteği)...",
				),
				len(globalQueue), batchSize, estReqs,
			))
		}

		var tasteBlock string
		if tp, err := st.LoadTasteProfile(ctx); err == nil && tp.HasSignals() {
			tasteBlock = tp.PromptBlock()
			if opts.OnProgress != nil && tasteBlock != "" {
				opts.OnProgress(fmt.Sprintf(
					i18n.T(
						"Applying personal taste calibration (%d bookmarked, %d dismissed)...",
						"Kişisel zevk kalibrasyonu uygulanıyor (%d favori, %d gizli)...",
					),
					tp.TotalBookmarks, tp.TotalDismissed,
				))
			}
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
				TasteContext:  tasteBlock,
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
				if report.FirstError == "" {
					report.FirstError = fmt.Sprintf("%s: %v", item.candidate.FullName, br.Err)
				}
				// Zero-data-loss final fallback: save brand-new discoveries unscored ([--]) so nothing is lost.
				if cfg.LLM.SaveUnscoredOnFailure && !item.isUpgrade {
					unscoredRepo := buildUnscoredRepo(item, now)
					if saveErr := st.SaveNewRepo(ctx, unscoredRepo); saveErr != nil {
						report.DBErrors++
						if report.FirstError == "" {
							report.FirstError = fmt.Sprintf("%s: %v", item.candidate.FullName, saveErr)
						}
					} else {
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
					return nil, fmt.Errorf(i18n.T("failed to upgrade repo score for %q: %w", "repo puanı yükseltilemedi %q: %w"), item.candidate.FullName, err)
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
				return nil, fmt.Errorf(i18n.T("failed to save scored repo %q: %w", "puanlanan repo kaydedilemedi %q: %w"), item.candidate.FullName, err)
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

// Rescore, kullanıcı inceleme durumunu ve yıldız anlık görüntülerini koruyarak depolanan mevcut repoları
// güncel değerlendirme ölçütü ve karşılaştırmalı toplu puanlama ile yeniden değerlendirir.
func Rescore(ctx context.Context, cfg *config.Config, st *store.Store, ghClient *github.Client, scorer llm.Scorer, opts RescoreOptions) (*RescoreReport, error) {
	if cfg == nil || st == nil {
		return nil, fmt.Errorf("%s", i18n.T("config and store are required", "config ve store gereklidir"))
	}
	if llm.IsNoop(scorer) {
		return nil, fmt.Errorf("%s", i18n.T("rescore requires an active LLM provider", "rescore için aktif bir LLM sağlayıcısı gereklidir"))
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

	// Eksik readme_excerpt alanlarını 15'erli takma adlı GitHub GraphQL paketleriyle tamamla.
	var missingReadme []string
	for _, r := range repos {
		if r.ReadmeExcerpt == "" {
			missingReadme = append(missingReadme, r.FullName)
		}
	}
	if len(missingReadme) > 0 && ghClient != nil && ghClient.Token != "" {
		if opts.OnProgress != nil {
			opts.OnProgress(fmt.Sprintf(
				i18n.T(
					"Backfilling missing README cache for %d repos from GitHub GraphQL...",
					"%d kayıt için eksik README önbelleği GitHub GraphQL'den tamamlanıyor...",
				),
				len(missingReadme),
			))
		}
		fetched, err := ghClient.FetchReadmes(ctx, missingReadme)
		if err != nil {
			return nil, fmt.Errorf(i18n.T("failed to fetch missing READMEs: %w", "eksik README'ler çekilemedi: %w"), err)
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
		opts.OnProgress(fmt.Sprintf(
			i18n.T(
				"Rescoring %d repos in comparative batches of %d (~%d RPD requests)...",
				"%d repo %d'li karşılaştırmalı paketlerle yeniden puanlanıyor (~%d RPD isteği)...",
			),
			len(repos), batchSize, estReqs,
		))
	}

	var tasteBlock string
	if tp, err := st.LoadTasteProfile(ctx); err == nil && tp.HasSignals() {
		tasteBlock = tp.PromptBlock()
		if opts.OnProgress != nil && tasteBlock != "" {
			opts.OnProgress(fmt.Sprintf(
				i18n.T(
					"Applying personal taste calibration (%d bookmarked, %d dismissed)...",
					"Kişisel zevk kalibrasyonu uygulanıyor (%d favori, %d gizli)...",
				),
				tp.TotalBookmarks, tp.TotalDismissed,
			))
		}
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
			TasteContext:  tasteBlock,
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
		r := repos[i]
		if br.Err != nil {
			rep.Errors++
			if rep.FirstError == "" {
				rep.FirstError = fmt.Sprintf("%s: %v", r.FullName, br.Err)
			}
			continue
		}
		minScore := cfg.Defaults.MinScore
		if rc, ok := cfg.Radars[r.RadarName]; ok {
			minScore = rc.EffectiveMinScore(cfg.Defaults)
		}
		if err := st.UpgradeRepoScore(ctx, r.FullName, br.Result.Score, br.Result.Category, br.Result.Summary, br.Result.WhyNotable, br.Result.Tags, br.Result.IsNoise, now); err != nil {
			rep.Errors++
			rep.DBErrors++
			if rep.FirstError == "" {
				rep.FirstError = fmt.Sprintf("%s: %v", r.FullName, err)
			}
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

func buildUnscoredRepo(item queuedItem, now time.Time) *store.Repo {
	r := &store.Repo{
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
	r.RankScore = rank.ComputeRank(0, r.VelocityPerDay)
	return r
}
