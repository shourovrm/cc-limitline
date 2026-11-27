// Package codexusage reads the usage windows of a ChatGPT plan through the Codex
// CLI's login, with file-based caching.
//
// The endpoint is the one Codex's /status reads. It is not a public API and may
// change; any failure simply hides the GPT segment.
package codexusage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/shourovrm/cc-limitline/internal/jsonfile"
)

var usageURL = "https://chatgpt.com/backend-api/wham/usage"

const (
	ioTimeout = 5 * time.Second

	// The windows span hours to a month, so minutes of staleness are harmless,
	// and the status line does not call the endpoint on every redraw.
	ttlOK   = 5 * time.Minute
	ttlFail = time.Minute
)

// ErrCachedFailure is returned when a cached failure is still within its TTL.
var ErrCachedFailure = errors.New("cached failure")

// Window is one usage window of the plan, e.g. 30 days on ChatGPT Go.
type Window struct {
	UsedPercent        float64 `json:"used_percent"`
	LimitWindowSeconds int64   `json:"limit_window_seconds"`
	ResetAt            int64   `json:"reset_at"` // Unix seconds
}

// RateLimit holds the plan's windows; SecondaryWindow is nil on plans with one.
type RateLimit struct {
	PrimaryWindow   *Window `json:"primary_window"`
	SecondaryWindow *Window `json:"secondary_window"`
}

// Response is the part of the usage endpoint's reply that the status line uses.
type Response struct {
	PlanType  string     `json:"plan_type"` // e.g. "go", "plus", "free"
	RateLimit *RateLimit `json:"rate_limit"`
}

// Windows returns the plan's usage windows in the order the endpoint lists them.
func (r *Response) Windows() []Window {
	if r == nil || r.RateLimit == nil {
		return nil
	}
	var windows []Window
	if w := r.RateLimit.PrimaryWindow; w != nil {
		windows = append(windows, *w)
	}
	if w := r.RateLimit.SecondaryWindow; w != nil {
		windows = append(windows, *w)
	}
	return windows
}

// AuthPath returns the Codex CLI's login file, honouring CODEX_HOME.
func AuthPath() string {
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return filepath.Join(home, "auth.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex", "auth.json")
}

// cacheEntry is the on-disk cache format.
type cacheEntry struct {
	Timestamp int64     `json:"timestamp"`
	OK        bool      `json:"ok"`
	Data      *Response `json:"data,omitempty"`
}

// Fetch returns the plan's usage, from the cache while it is fresh.
func Fetch(ctx context.Context, authPath, cachePath string) (*Response, error) {
	if entry, err := jsonfile.Read[cacheEntry](cachePath); err == nil {
		age := time.Since(time.Unix(entry.Timestamp, 0))
		if entry.OK && age < ttlOK {
			return entry.Data, nil
		}
		if !entry.OK && age < ttlFail {
			return nil, ErrCachedFailure
		}
	}
	resp, err := fetchUsage(ctx, authPath)
	jsonfile.Write(cachePath, cacheEntry{Timestamp: time.Now().Unix(), OK: err == nil, Data: resp})
	return resp, err
}

// FetchAsync runs Fetch in the wait group and stores the result in out.
func FetchAsync(ctx context.Context, authPath, cachePath string, wg *sync.WaitGroup, out **Response) {
	wg.Go(func() {
		resp, err := Fetch(ctx, authPath, cachePath)
		if err != nil && !errors.Is(err, ErrCachedFailure) {
			log.Printf("codexusage: %v", err)
		}
		*out = resp
	})
}

// codexLogin is the part of Codex's auth.json that names the ChatGPT login.
type codexLogin struct {
	Tokens *struct {
		AccessToken string `json:"access_token"`
		AccountID   string `json:"account_id"`
	} `json:"tokens"`
}

// fetchUsage calls the usage endpoint with the Codex login. It never refreshes
// the login: that would rotate the refresh token behind Codex's back.
func fetchUsage(ctx context.Context, authPath string) (*Response, error) {
	login, err := jsonfile.Read[codexLogin](authPath)
	if err != nil {
		return nil, fmt.Errorf("read codex login: %w", err)
	}
	if login.Tokens == nil || login.Tokens.AccessToken == "" {
		return nil, errors.New("codex is not signed in with ChatGPT")
	}

	ctx, cancel := context.WithTimeout(ctx, ioTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, usageURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+login.Tokens.AccessToken)
	req.Header.Set("ChatGPT-Account-Id", login.Tokens.AccountID)

	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	var usage Response
	if err := json.Unmarshal(body, &usage); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &usage, nil
}
