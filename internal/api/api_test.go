package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
	Setup(mux, map[string]*searcher.Searcher{"demo": s}, 5000, "")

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

func signWebhook(body, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestGitHubWebhookHMAC(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := searcher.New(t.TempDir(), "org/repo", &config.Repo{
		Url:               "file://" + src,
		Vcs:               "local",
		EnablePollUpdates: new(false),
		EnablePushUpdates: new(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	payload := `{"repository":{"name":"repo","full_name":"org/repo"}}`
	unknownPayload := `{"repository":{"name":"missing","full_name":"org/missing"}}`
	secret := "top-secret"

	for _, tc := range []struct {
		name   string
		secret string
		body   string
		sig    string
		want   int
	}{
		{"unsigned allowed when secret unset", "", payload, "", http.StatusOK},
		{"valid signature", secret, payload, signWebhook(payload, secret), http.StatusOK},
		{"missing signature", secret, payload, "", http.StatusUnauthorized},
		{"wrong prefix", secret, payload, "sha1=deadbeef", http.StatusUnauthorized},
		{"invalid hex", secret, payload, "sha256=zzzz", http.StatusUnauthorized},
		{"wrong secret", secret, payload, signWebhook(payload, "other"), http.StatusUnauthorized},
		{"tampered body", secret, payload + " ", signWebhook(payload, secret), http.StatusUnauthorized},
		{"unknown repo rejected before lookup", secret, unknownPayload, "", http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			Setup(mux, map[string]*searcher.Searcher{"org/repo": s}, 5000, tc.secret)

			req := httptest.NewRequest(http.MethodPost, "/api/v1/github-webhook", strings.NewReader(tc.body))
			if tc.sig != "" {
				req.Header.Set("X-Hub-Signature-256", tc.sig)
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d; body: %s", rec.Code, tc.want, rec.Body)
			}
		})
	}
}
