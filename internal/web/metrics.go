package web

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/hound-search/hound/internal/searcher"
)

var promLabelEscaper = strings.NewReplacer(`\`, `\\`, "\n", `\n`, `"`, `\"`)

func (s *Server) serveMetrics(w http.ResponseWriter) {
	snap := s.currentStatus()
	m := searcher.Metrics()

	s.lck.RLock()
	idx := s.idx
	s.lck.RUnlock()

	ready := 0
	if snap.Ready {
		ready = 1
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = fmt.Fprintf(w, "# HELP hound_ready Whether Hound has finished initial indexing and is serving searches.\n"+
		"# TYPE hound_ready gauge\n"+
		"hound_ready %d\n"+
		"# HELP hound_repos_total Total configured repositories.\n"+
		"# TYPE hound_repos_total gauge\n"+
		"hound_repos_total %d\n"+
		"# HELP hound_repos_indexed Repositories successfully indexed during startup.\n"+
		"# TYPE hound_repos_indexed gauge\n"+
		"hound_repos_indexed %d\n"+
		"# HELP hound_repos_failed Repositories that failed initial indexing.\n"+
		"# TYPE hound_repos_failed gauge\n"+
		"hound_repos_failed %d\n"+
		"# HELP hound_search_requests_total Total search requests handled.\n"+
		"# TYPE hound_search_requests_total counter\n"+
		"hound_search_requests_total %d\n"+
		"# HELP hound_search_errors_total Total search requests that returned an error.\n"+
		"# TYPE hound_search_errors_total counter\n"+
		"hound_search_errors_total %d\n"+
		"# HELP hound_search_files_opened_total Total candidate files opened across searches.\n"+
		"# TYPE hound_search_files_opened_total counter\n"+
		"hound_search_files_opened_total %d\n"+
		"# HELP hound_search_duration_seconds_total Cumulative search time in seconds.\n"+
		"# TYPE hound_search_duration_seconds_total counter\n"+
		"hound_search_duration_seconds_total %.6f\n",
		ready,
		snap.Total,
		snap.Indexed,
		snap.Failed,
		m.Requests,
		m.Errors,
		m.FilesOpened,
		float64(m.DurationNanos)/1e9,
	)

	if len(idx) == 0 {
		return
	}
	names := slices.Sorted(maps.Keys(idx))
	_, _ = fmt.Fprint(w, "# HELP hound_repo_indexed_timestamp_seconds Unix timestamp of the active index build.\n"+
		"# TYPE hound_repo_indexed_timestamp_seconds gauge\n")
	for _, name := range names {
		_, _ = fmt.Fprintf(w, "hound_repo_indexed_timestamp_seconds{repo=\"%s\"} %d\n",
			promLabelEscaper.Replace(name),
			idx[name].IndexedAt().Unix(),
		)
	}
}
