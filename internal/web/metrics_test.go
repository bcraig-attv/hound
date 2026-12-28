package web

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hound-search/hound/internal/config"
	"github.com/hound-search/hound/internal/index"
	"github.com/hound-search/hound/internal/searcher"
)

func TestMetricsDisabledByDefault(t *testing.T) {
	s := newTestServer(nil)
	rec := get(t, s, "/metrics")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 when metrics-uri is unset", rec.Code)
	}
}

func TestMetricsEndpoint(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("hello metrics\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srch, err := searcher.New(t.TempDir(), "org/demo", &config.Repo{
		Url:               "file://" + src,
		Vcs:               "local",
		EnablePollUpdates: new(false),
		EnablePushUpdates: new(false),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srch.Close() })

	ready := false
	s := &Server{
		cfg: &config.Config{HealthCheckURI: "/healthz", MetricsURI: "/metrics"},
		status: func() *searcher.Status {
			if !ready {
				return &searcher.Status{Total: 2, Indexed: 1, Failed: 0}
			}
			return &searcher.Status{Ready: true, Total: 2, Indexed: 1, Failed: 1}
		},
	}

	rec := get(t, s, "/metrics")
	if rec.Code != http.StatusOK {
		t.Fatalf("while indexing status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("content-type = %q, want text/plain", ct)
	}
	if !strings.Contains(rec.Body.String(), "hound_ready 0\n") {
		t.Fatalf("expected hound_ready 0, got:\n%s", rec.Body.String())
	}

	before := searcher.Metrics()
	idx := map[string]*searcher.Searcher{`org/"demo"`: srch}
	if _, err := searcher.SearchAll(context.Background(), "metrics", &index.SearchOptions{}, []string{`org/"demo"`}, idx); err != nil {
		t.Fatal(err)
	}
	after := searcher.Metrics()
	if after.Requests != before.Requests+1 || after.FilesOpened != before.FilesOpened+1 {
		t.Fatalf("search metrics delta unexpected: before=%+v after=%+v", before, after)
	}

	ready = true
	s.serveWith(http.NewServeMux(), idx)
	rec = get(t, s, "/metrics")
	if rec.Code != http.StatusOK {
		t.Fatalf("after ready status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"hound_ready 1\n",
		"hound_repos_total 2\n",
		"hound_repos_indexed 1\n",
		"hound_repos_failed 1\n",
		`hound_repo_indexed_timestamp_seconds{repo="org/\"demo\""}`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics output missing %q:\n%s", want, body)
		}
	}
}
