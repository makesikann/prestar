package llm

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// BatchResult pairs a ScoreInput with its ScoreResult or error.
type BatchResult struct {
	Input  ScoreInput
	Result ScoreResult
	Err    error
}

// BatchOptions controls RPD-saving multi-repo packet size, concurrency, and pacing.
type BatchOptions struct {
	Concurrency  int
	BatchSize    int
	RequestDelay time.Duration
}

// ScoreBatch evaluates inputs concurrently (1 repo per call unless ScoreBatchWithOptions is used).
func ScoreBatch(ctx context.Context, scorer Scorer, concurrency int, inputs []ScoreInput) []BatchResult {
	res, _ := ScoreBatchWithOptions(ctx, scorer, BatchOptions{
		Concurrency: concurrency,
		BatchSize:   8,
	}, inputs)
	return res
}

// ScoreBatchWithOptions evaluates inputs in comparative multi-repo chunks (when supported by MultiScorer)
// and returns both per-item results and the total number of LLM calls (RPD) made.
func ScoreBatchWithOptions(ctx context.Context, scorer Scorer, opts BatchOptions, inputs []ScoreInput) ([]BatchResult, int) {
	if len(inputs) == 0 {
		return nil, 0
	}
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 8
	}
	ms, supportsMulti := scorer.(MultiScorer)
	if !supportsMulti {
		batchSize = 1
	}

	type packet struct {
		startIdx int
		endIdx   int
	}
	var packets []packet
	for i := 0; i < len(inputs); i += batchSize {
		end := i + batchSize
		if end > len(inputs) {
			end = len(inputs)
		}
		packets = append(packets, packet{startIdx: i, endIdx: end})
	}

	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = 2
	}
	if concurrency > len(packets) {
		concurrency = len(packets)
	}

	results := make([]BatchResult, len(inputs))
	jobs := make(chan int, len(packets))
	for pIdx := range packets {
		jobs <- pIdx
	}
	close(jobs)

	var rpdCalls int32
	var wg sync.WaitGroup
	wg.Add(concurrency)
	for w := 0; w < concurrency; w++ {
		go func() {
			defer wg.Done()
			firstPacket := true
			for pIdx := range jobs {
				if !firstPacket && opts.RequestDelay > 0 {
					select {
					case <-ctx.Done():
					case <-time.After(opts.RequestDelay):
					}
				}
				firstPacket = false

				pkt := packets[pIdx]
				slice := inputs[pkt.startIdx:pkt.endIdx]

				if supportsMulti && len(slice) > 1 {
					atomic.AddInt32(&rpdCalls, 1)
					mapped, err := ms.ScoreMulti(ctx, slice)
					if err == nil {
						for offset, in := range slice {
							if sr, ok := mapped[in.FullName]; ok {
								results[pkt.startIdx+offset] = BatchResult{Input: in, Result: sr}
							} else {
								// Single-item fallback if LLM omitted one repo from the JSON array
								atomic.AddInt32(&rpdCalls, 1)
								singleRes, singleErr := scorer.Score(ctx, in)
								results[pkt.startIdx+offset] = BatchResult{Input: in, Result: singleRes, Err: singleErr}
							}
						}
						continue
					}
					// If multi-call failed completely, record the batch error for items in this packet
					// without burning N extra RPD calls on a rate-limited endpoint.
					for offset, in := range slice {
						results[pkt.startIdx+offset] = BatchResult{Input: in, Err: err}
					}
					continue
				}

				for offset, in := range slice {
					atomic.AddInt32(&rpdCalls, 1)
					sr, err := scorer.Score(ctx, in)
					results[pkt.startIdx+offset] = BatchResult{Input: in, Result: sr, Err: err}
				}
			}
		}()
	}
	wg.Wait()
	if fs, ok := scorer.(*FallbackScorer); ok {
		return results, fs.Stats().TotalAttempts
	}
	return results, int(atomic.LoadInt32(&rpdCalls))
}
