package codexusage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// The usage URL is a package variable, so these tests do not run in parallel.

func writeLogin(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "auth.json")
	login := `{"tokens":{"access_token":"token-1","account_id":"acct-1"}}`
	if err := os.WriteFile(path, []byte(login), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFetch(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer token-1" || r.Header.Get("ChatGPT-Account-Id") != "acct-1" {
			t.Errorf("unexpected headers: %v", r.Header)
		}
		_, _ = w.Write([]byte(`{"plan_type":"go","rate_limit":{"primary_window":{"used_percent":3,"limit_window_seconds":2592000,"reset_at":1798354141},"secondary_window":null}}`))
	}))
	defer server.Close()
	usageURL = server.URL

	dir := t.TempDir()
	authPath := writeLogin(t, dir)
	cachePath := filepath.Join(dir, "cache.json")

	for range 2 {
		resp, err := Fetch(context.Background(), authPath, cachePath)
		if err != nil {
			t.Fatalf("Fetch() error: %v", err)
		}
		windows := resp.Windows()
		if resp.PlanType != "go" || len(windows) != 1 || windows[0].UsedPercent != 3 || windows[0].LimitWindowSeconds != 2592000 {
			t.Fatalf("Fetch() = %+v, windows %+v", resp, windows)
		}
	}
	if calls != 1 {
		t.Errorf("endpoint called %d times, want 1 (second read from cache)", calls)
	}
}

func TestFetch_failureIsCached(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	usageURL = server.URL

	dir := t.TempDir()
	authPath := writeLogin(t, dir)
	cachePath := filepath.Join(dir, "cache.json")

	if _, err := Fetch(context.Background(), authPath, cachePath); err == nil {
		t.Fatal("Fetch() with 401 should fail")
	}
	if _, err := Fetch(context.Background(), authPath, cachePath); err != ErrCachedFailure {
		t.Errorf("second Fetch() error = %v, want ErrCachedFailure", err)
	}
	if calls != 1 {
		t.Errorf("endpoint called %d times, want 1", calls)
	}
}

func TestFetch_noLogin(t *testing.T) {
	dir := t.TempDir()
	if _, err := Fetch(context.Background(), filepath.Join(dir, "missing.json"), filepath.Join(dir, "cache.json")); err == nil {
		t.Error("Fetch() without a login file should fail")
	}
}
