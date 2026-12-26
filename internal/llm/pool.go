package llm

import (
	"context"
	"sync"
)

// BatchResult pairs a ScoreInput with its ScoreResult or error.
type BatchResult struct {
	Input  ScoreInput
	Result ScoreResult
	Err    error
}

// ScoreBatch evaluates inputs concurrently using a bounded worker pool.
func ScoreBatch(ctx context.Context, scorer Scorer, concurrency int, inputs []ScoreInput) []BatchResult {
	if len(inputs) == 0 {
		return nil
	}
	if concurrency <= 0 {
		concurrency = 4
	}
	if concurrency > len(inputs) {
		concurrency = len(inputs)
	}

	results := make([]BatchResult, len(inputs))
	jobs := make(chan int, len(inputs))
	for i := range inputs {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	wg.Add(concurrency)
	for w := 0; w < concurrency; w++ {
		go func() {
			defer wg.Done()
			for idx := range jobs {
				res, err := scorer.Score(ctx, inputs[idx])
				results[idx] = BatchResult{
					Input:  inputs[idx],
					Result: res,
					Err:    err,
				}
			}
		}()
	}
	wg.Wait()
	return results
}
