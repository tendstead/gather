package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/tendstead/gather/internal/domain"
	"github.com/tendstead/gather/internal/downloader"
	"sort"
	"sync"
	"time"
)

type cachedEstimate struct {
	size    downloader.SizeEstimate
	expires time.Time
}
type batchEstimate struct {
	Count           int   `json:"count"`
	CurrentBytes    int64 `json:"current_bytes"`
	EstimatedBytes  int64 `json:"estimated_bytes"`
	OutputBytes     int64 `json:"output_bytes"`
	UnknownCount    int   `json:"unknown_count"`
	AdditionalBytes int64 `json:"additional_bytes"`
	Approximate     bool  `json:"approximate"`
}

func (a *API) estimate(ctx context.Context, r domain.Recipe, files []domain.File) batchEstimate {
	out := batchEstimate{Count: len(files), Approximate: true}
	for _, f := range files {
		out.CurrentBytes += f.Size
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	type result struct {
		size downloader.SizeEstimate
		old  int64
	}
	results := make(chan result, len(files))
	tasks := make(chan domain.File, len(files))
	for _, f := range files {
		tasks <- f
	}
	close(tasks)
	recipe, _ := json.Marshal(r)
	version := ""
	if a.Service.Tools != nil {
		version = a.Service.Tools.Status().Version
	}
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			for f := range tasks {
				var value downloader.SizeEstimate
				key := fmt.Sprintf("%x", sha256.Sum256(append(append(append([]byte{}, recipe...), []byte(version)...), []byte(f.SourceURL)...)))
				a.estimateMu.Lock()
				cached, ok := a.estimates[key]
				a.estimateMu.Unlock()
				if ok && time.Now().Before(cached.expires) {
					value = cached.size
				} else if a.Service.Downloader != nil && ctx.Err() == nil {
					size, err := a.Service.Downloader.Estimate(ctx, f.SourceURL, r)
					if err == nil {
						value = size
						if size.NetworkBytes > 0 {
							a.estimateMu.Lock()
							if a.estimates == nil {
								a.estimates = map[string]cachedEstimate{}
							}
							if len(a.estimates) > 2000 {
								a.estimates = map[string]cachedEstimate{}
							}
							a.estimates[key] = cachedEstimate{size, time.Now().Add(time.Hour)}
							a.estimateMu.Unlock()
						}
					}
				}
				results <- result{value, f.Size}
			}
		})
	}
	wg.Wait()
	close(results)
	working := []int64{}
	for result := range results {
		out.EstimatedBytes += result.size.NetworkBytes
		out.OutputBytes += result.size.OutputBytes
		if result.size.NetworkBytes == 0 || result.size.OutputBytes == 0 {
			out.UnknownCount++
		}
		// Includes upstream tracks, output staging, and an old-file recovery copy.
		working = append(working, result.size.NetworkBytes+2*result.size.OutputBytes+result.old)
	}
	sort.Slice(working, func(i, j int) bool { return working[i] > working[j] })
	for i, n := range working {
		if i == 2 {
			break
		}
		out.AdditionalBytes += n
	}
	if growth := out.OutputBytes - out.CurrentBytes; growth > 0 {
		out.AdditionalBytes += growth
	}
	return out
}
