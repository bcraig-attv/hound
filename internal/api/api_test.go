package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/hound-search/hound/internal/config"
	"github.com/hound-search/hound/internal/searcher"
)

var parseAsIntAndUintTests = map[string]struct {
	numResults string
	min        int
	max        int
	def        int
	expected   int
}{
	"parse error test case":      {"not a parsable integer", 101, 1000, 5000, 5000},
	"less than min test case":    {"100", 101, 1000, 5000, 101},
	"greater than max test case": {"1001", 101, 1000, 5000, 1000},
	"within limits test case":    {"100", 0, 100, 5000, 100},
}

func TestParseAsIntAndUint(t *testing.T) {
	for name, td := range parseAsIntAndUintTests {
		t.Run(name, func(t *testing.T) {
			if got, expected :=
				parseAsUintValue(td.numResults, uint(td.min), uint(td.max), uint(td.def)), uint(td.expected); got != expected {
				t.Fatalf("parseAsUintValue - %s: returned %d; expected %d", name, got, expected)
			}

			if got, expected :=
				parseAsIntValue(td.numResults, td.min, td.max, td.def), td.expected; got != expected {
				t.Fatalf("parseAsIntValue - %s: returned %d; expected %d", name, got, expected)
			}
		})
	}
}

func TestSearchStatsCountsOpenedFilesWithoutMatches(t *testing.T) {
	src := t.TempDir()
	// Contains all trigrams of "abcdef" across separate lines so the index opens it with 0 matches.
	if err := os.WriteFile(filepath.Join(src, "fp.txt"), []byte("abc\nbcd\ncde\ndef\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := searcher.New(t.TempDir(), "demo", &config.Repo{
		Url:               "file://" + src,
		Vcs:               "local",
		EnablePollUpdates: new(false),
		EnablePushUpdates: new(false),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	mux := http.NewServeMux()
	Setup(mux, map[string]*searcher.Searcher{"demo": s}, 5000)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=abcdef&repos=*&stats=true", nil)
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body struct {
		Results map[string]any
		Stats   *Stats
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Results) != 0 {
		t.Fatalf("got %d repo results, want 0", len(body.Results))
	}
	if body.Stats == nil || body.Stats.FilesOpened != 1 {
		t.Fatalf("Stats = %+v, want FilesOpened=1", body.Stats)
	}
}
