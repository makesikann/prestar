package scanner

import (
	"context"
	"fmt"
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
	RadarName    string
	Fetched      int
	Filter       filter.FilterStats
	UpdatedKnown int
	NewlyScored  int
	Qualified    int
	NoiseCount   int
	ScoreErrors  int
	RateLimit    github.RateLimit
}

// ScanReport aggregates all radar reports and newly qualified repositories.
type ScanReport struct {
	Radars       []RadarReport
	NewQualified []store.Repo
	Duration     time.Duration
}

// Run executes a full scan across the selected radar profiles.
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
	report := &ScanReport{}

	type queuedItem struct {
		candidate     github.CandidateRepo
		cleanedReadme string
		isUpgrade     bool
	}

	for _, nr := range radars {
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
		var queue []queuedItem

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
				queue = append(queue, queuedItem{
					candidate:     c,
					cleanedReadme: dec.CleanedReadme,
					isUpgrade:     true,
				})
				continue
			}

			// Brand-new repository
			if isNoop {
				vel, velSrc := rank.InitialVelocity(c.Stars, c.CreatedAt, now)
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

			queue = append(queue, queuedItem{
				candidate:     c,
				cleanedReadme: dec.CleanedReadme,
				isUpgrade:     false,
			})
		}

		if len(queue) > 0 {
			if opts.OnProgress != nil {
				opts.OnProgress(fmt.Sprintf("%s: %d yeni aday LLM ile puanlanıyor...", nr.Name, len(queue)))
			}
			inputs := make([]llm.ScoreInput, len(queue))
			for i, item := range queue {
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
					RadarName:     nr.Name,
					RadarPrompt:   nr.Radar.Prompt,
					SummaryLang:   cfg.Language,
				}
			}

			results := llm.ScoreBatch(ctx, scorer, cfg.LLM.Concurrency, inputs)
			for i, br := range results {
				item := queue[i]
				if br.Err != nil {
					rr.ScoreErrors++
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
					if !br.Result.IsNoise && br.Result.Score >= minScore {
						if updated, err := st.GetRepo(ctx, item.candidate.FullName); err == nil && updated != nil {
							rr.Qualified++
							report.NewQualified = append(report.NewQualified, *updated)
						}
					}
					continue
				}

				vel, velSrc := rank.InitialVelocity(item.candidate.Stars, item.candidate.CreatedAt, now)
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
					RepoCreatedAt:    item.candidate.CreatedAt,
					RepoPushedAt:     item.candidate.PushedAt,
					RadarName:        nr.Name,
					LLMScore:         br.Result.Score,
					LLMCategory:      br.Result.Category,
					LLMSummary:       br.Result.Summary,
					LLMWhyNotable:    br.Result.WhyNotable,
					LLMTags:          br.Result.Tags,
					IsNoise:          br.Result.IsNoise,
					Status:           store.StatusNew,
					VelocityPerDay:   vel,
					VelocitySource:   velSrc,
					FirstSeenAt:      now,
					LastSeenAt:       now,
					ScoredAt:         &scoredAt,
				}
				repo.RankScore = rank.ComputeRank(repo.LLMScore, repo.VelocityPerDay)
				if err := st.SaveNewRepo(ctx, repo); err != nil {
					return nil, fmt.Errorf("save scored repo %q: %w", item.candidate.FullName, err)
				}
				if !br.Result.IsNoise && br.Result.Score >= minScore {
					rr.Qualified++
					report.NewQualified = append(report.NewQualified, *repo)
				}
			}
		}

		report.Radars = append(report.Radars, rr)
	}

	report.Duration = time.Since(start)
	return report, nil
}
