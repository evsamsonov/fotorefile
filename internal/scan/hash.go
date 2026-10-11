package scan

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/evsamsonov/fotorefile/internal/hash"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

type fullHashResult struct {
	fileID  int64
	hash    string
	path    string
	readErr error
}

func startFullHashWorkers(ctx context.Context, workers int, candidates []storage.HashCandidate) <-chan fullHashResult {
	jobs := make(chan storage.HashCandidate)
	results := make(chan fullHashResult, workers*2)

	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for c := range jobs {
				results <- hashOneFull(c)
			}
		})
	}

	go func() {
		defer close(jobs)
		for _, c := range candidates {
			select {
			case <-ctx.Done():
				return
			case jobs <- c:
			}
		}
	}()

	go func() {
		wg.Wait()
		close(results)
	}()
	return results
}

func applyFullHashResult(
	res fullHashResult,
	updates map[int64]string,
	batchSize int,
	flush func() error,
	report *Report,
) error {
	if res.readErr != nil {
		report.ReadErrors++
		slog.Warn("Full hash failed", slog.String("path", res.path), slog.Any("error", res.readErr))
		if len(report.ReadErrorSamples) < maxReadErrorSamples {
			report.ReadErrorSamples = append(report.ReadErrorSamples, res.path)
		}
		return nil
	}
	updates[res.fileID] = res.hash
	if len(updates) < batchSize {
		return nil
	}
	err := flush()
	if err != nil {
		return fmt.Errorf("flush full hashes: %w", err)
	}
	return nil
}

func hashOneFull(c storage.HashCandidate) fullHashResult {
	h, err := hash.FullHash(c.AbsPath)
	return fullHashResult{
		fileID:  c.FileID,
		hash:    h,
		path:    c.AbsPath,
		readErr: err,
	}
}

func drainFullHashResults(results <-chan fullHashResult) {
	for range results {
		continue
	}
}
