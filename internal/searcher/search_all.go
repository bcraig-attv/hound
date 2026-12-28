package searcher

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/hound-search/hound/internal/index"
)

type SearchMetrics struct {
	Requests      uint64
	Errors        uint64
	FilesOpened   uint64
	DurationNanos uint64
}

var (
	searchRequests      atomic.Uint64
	searchErrors        atomic.Uint64
	searchFilesOpened   atomic.Uint64
	searchDurationNanos atomic.Uint64
)

// Metrics returns cumulative search counters across all search endpoints.
func Metrics() SearchMetrics {
	return SearchMetrics{
		Requests:      searchRequests.Load(),
		Errors:        searchErrors.Load(),
		FilesOpened:   searchFilesOpened.Load(),
		DurationNanos: searchDurationNanos.Load(),
	}
}

type RepoSearchResult struct {
	Repo     string
	Response *index.SearchResponse
}

type RepoSearchError struct {
	Repo string
	Err  error
}

func (e *RepoSearchError) Error() string {
	return fmt.Sprintf("repo %q: %v", e.Repo, e.Err)
}

func (e *RepoSearchError) Unwrap() error {
	return e.Err
}

// SearchAll searches the selected repositories in parallel.
func SearchAll(
	ctx context.Context,
	query string,
	opts *index.SearchOptions,
	repos []string,
	idx map[string]*Searcher,
) ([]RepoSearchResult, error) {
	startedAt := time.Now()
	searchRequests.Add(1)
	defer func() {
		searchDurationNanos.Add(uint64(time.Since(startedAt)))
	}()

	if err := ctx.Err(); err != nil {
		searchErrors.Add(1)
		return nil, err
	}

	responses := make([]RepoSearchResult, len(repos))
	{
		g, ctx := errgroup.WithContext(ctx)
		for i, repo := range repos {
			g.Go(func() error {
				res, err := idx[repo].SearchContext(ctx, query, opts)
				if err != nil {
					return &RepoSearchError{Repo: repo, Err: err}
				}
				responses[i] = RepoSearchResult{Repo: repo, Response: res}
				return nil
			})
		}

		if err := g.Wait(); err != nil {
			searchErrors.Add(1)
			return nil, err
		}
	}
	var opened uint64
	for _, r := range responses {
		opened += uint64(r.Response.FilesOpened)
	}
	searchFilesOpened.Add(opened)
	return responses, nil
}
