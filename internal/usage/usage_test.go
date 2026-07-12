package usage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shourovrm/cc-limitline/internal/jsonfile"
)

// usageResponse is the complete JSON schema from the usage API.
// This struct documents every known field and is used in tests with
// DisallowUnknownFields to detect when the API adds new fields.
// Update this struct and testdata/usage_*.json when the schema changes.
type usageResponse struct {
	// Legacy flat quotas. The API still returns these, but they are always
	// null now — superseded by Limits. Mapped here (not in the production
	// Response) so DisallowUnknownFields keeps passing.
	FiveHour            *quotaLimit `json:"five_hour"`
	SevenDay            *quotaLimit `json:"seven_day"`
	SevenDaySonnet      *quotaLimit `json:"seven_day_sonnet"`
	SevenDayOpus        *quotaLimit `json:"seven_day_opus"`
	SevenDayOAuthApp    *quotaLimit `json:"seven_day_oauth_apps"`
	SevenDayCowork      *quotaLimit `json:"seven_day_cowork"`
	SevenDayOmelette    *quotaLimit `json:"seven_day_omelette"`
	OmelettePromotional *quotaLimit `json:"omelette_promotional"`

	// Unlabeled null fields observed in live responses. No display value.
	Tangelo       *quotaLimit `json:"tangelo"`
	IguanaNecktie *quotaLimit `json:"iguana_necktie"`
	NimbusQuill   *quotaLimit `json:"nimbus_quill"`
	CinderCove    *quotaLimit `json:"cinder_cove"`
	AmberLadder   *quotaLimit `json:"amber_ladder"`

	Limits                   []limit     `json:"limits"`
	Spend                    *spend      `json:"spend"`
	ExtraUsage               *extraUsage `json:"extra_usage"`
	MemberDashboardAvailable *bool       `json:"member_dashboard_available"`
}

type quotaLimit struct {
	Utilization      float64  `json:"utilization"`
	ResetsAt         *string  `json:"resets_at"`
	LimitDollars     *float64 `json:"limit_dollars"`
	UsedDollars      *float64 `json:"used_dollars"`
	RemainingDollars *float64 `json:"remaining_dollars"`
}

type limit struct {
	Kind     string  `json:"kind"`
	Group    string  `json:"group"`
	Percent  float64 `json:"percent"`
	Severity string  `json:"severity"`
	ResetsAt *string `json:"resets_at"`
	Scope    *scope  `json:"scope"`
	IsActive bool    `json:"is_active"`
}

type scope struct {
	Model   *modelScope `json:"model"`
	Surface *string     `json:"surface"`
}

type modelScope struct {
	ID          *string `json:"id"`
	DisplayName string  `json:"display_name"`
}

type extraUsage struct {
	IsEnabled      bool             `json:"is_enabled"`
	Currency       *string          `json:"currency"`
	MonthlyLimit   *float64         `json:"monthly_limit"`
	UsedCredits    *float64         `json:"used_credits"`
	Utilization    *float64         `json:"utilization"`
	DecimalPlaces  *int             `json:"decimal_places"`
	DisabledReason *string          `json:"disabled_reason"`
	Daily          *json.RawMessage `json:"daily"`
	Weekly         *json.RawMessage `json:"weekly"`
}

type spend struct {
	Used               *money           `json:"used"`
	Limit              *money           `json:"limit"`
	Percent            float64          `json:"percent"`
	Severity           string           `json:"severity"`
	Enabled            bool             `json:"enabled"`
	DisabledReason     *string          `json:"disabled_reason"`
	Cap                *spendCap        `json:"cap"`
	Balance            *json.RawMessage `json:"balance"`
	AutoReload         *json.RawMessage `json:"auto_reload"`
	Disclaimer         *string          `json:"disclaimer"`
	CanPurchaseCredits bool             `json:"can_purchase_credits"`
	CanToggle          bool             `json:"can_toggle"`
}

type money struct {
	AmountMinor float64 `json:"amount_minor"`
	Currency    *string `json:"currency"`
	Exponent    int     `json:"exponent"`
}

type spendCap struct {
	Money   *money `json:"money"`
	Credits *money `json:"credits"`
}

func TestUsageResponseSchema(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob("testdata/usage_*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Skip("no testdata/usage_*.json files found — run ./pok capture to generate")
	}

	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}

			// Strict unmarshal: fails if the API added fields we haven't mapped.
			var u usageResponse
			dec := json.NewDecoder(strings.NewReader(string(data)))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&u); err != nil {
				t.Fatalf(
					"unknown or changed fields in usage response: %v\n"+
						"Update usageResponse struct and testdata to match the new schema.",
					err,
				)
			}
		})
	}
}

func TestParseRetryAfter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{
			name:  "empty returns default",
			value: "",
			want:  ttlRateLimitDefault,
		},
		{
			name:  "integer seconds",
			value: "120",
			want:  120 * time.Second,
		},
		{
			name:  "clamped to max backoff",
			value: "7200",
			want:  ttlRateLimitMaxBackoff,
		},
		{
			name:  "zero returns default",
			value: "0",
			want:  ttlRateLimitDefault,
		},
		{
			name:  "negative returns default",
			value: "-10",
			want:  ttlRateLimitDefault,
		},
		{
			name:  "unparseable returns default",
			value: "not-a-number",
			want:  ttlRateLimitDefault,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := parseRetryAfter(tt.value)
			if got != tt.want {
				t.Errorf("parseRetryAfter(%q) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}

func TestUsageResponseUnmarshal(t *testing.T) {
	t.Parallel()

	input := `{
		"five_hour": {"utilization": 7.0, "resets_at": "2026-07-12T14:39:59+00:00"},
		"seven_day_sonnet": null,
		"limits": [
			{"kind": "session", "group": "session", "percent": 7, "severity": "normal",
			 "resets_at": "2026-07-12T14:39:59+00:00", "scope": null, "is_active": false},
			{"kind": "weekly_all", "group": "weekly", "percent": 40, "severity": "normal",
			 "resets_at": "2026-07-16T04:59:59+00:00", "scope": null, "is_active": false},
			{"kind": "weekly_scoped", "group": "weekly", "percent": 47, "severity": "normal",
			 "resets_at": "2026-07-16T04:59:59+00:00", "is_active": true,
			 "scope": {"model": {"id": null, "display_name": "Fable"}, "surface": null}}
		],
		"extra_usage": {"is_enabled": true, "monthly_limit": 4000, "used_credits": 1234}
	}`

	var got Response
	if err := json.Unmarshal([]byte(input), &got); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}

	if len(got.Limits) != 3 {
		t.Fatalf("len(Limits) = %d, want 3", len(got.Limits))
	}

	// Aggregate limits carry no scope.
	if got.Limits[0].Kind != "session" || got.Limits[0].Percent != 7 {
		t.Errorf("Limits[0] = %+v, want kind=session percent=7", got.Limits[0])
	}
	if got.Limits[0].Scope != nil {
		t.Errorf("Limits[0].Scope = %+v, want nil", got.Limits[0].Scope)
	}
	if got.Limits[1].Kind != "weekly_all" || got.Limits[1].Percent != 40 {
		t.Errorf("Limits[1] = %+v, want kind=weekly_all percent=40", got.Limits[1])
	}

	// The scoped limit is the one that names a model.
	scoped := got.Limits[2]
	if scoped.Kind != "weekly_scoped" || scoped.Percent != 47 {
		t.Errorf("Limits[2] = %+v, want kind=weekly_scoped percent=47", scoped)
	}
	if scoped.Scope == nil || scoped.Scope.Model == nil {
		t.Fatalf("Limits[2].Scope.Model = nil, want a model scope")
	}
	if scoped.Scope.Model.DisplayName != "Fable" {
		t.Errorf("Limits[2].Scope.Model.DisplayName = %q, want %q",
			scoped.Scope.Model.DisplayName, "Fable")
	}
	if scoped.ResetsAt != "2026-07-16T04:59:59+00:00" {
		t.Errorf("Limits[2].ResetsAt = %q, want RFC3339 reset", scoped.ResetsAt)
	}
	if !scoped.IsActive {
		t.Error("Limits[2].IsActive = false, want true")
	}

	if got.ExtraUsage == nil || !got.ExtraUsage.IsEnabled {
		t.Fatalf("ExtraUsage = %+v, want IsEnabled=true", got.ExtraUsage)
	}
	if got.ExtraUsage.UsedCredits == nil || *got.ExtraUsage.UsedCredits != 1234 {
		t.Errorf("ExtraUsage.UsedCredits = %v, want 1234", got.ExtraUsage.UsedCredits)
	}
}

func TestReadCacheRateLimited(t *testing.T) {
	t.Parallel()

	t.Run("rate limited with future RetryAfter returns sentinel error", func(t *testing.T) {
		t.Parallel()
		cachePath := filepath.Join(t.TempDir(), "usage.json")

		entry := cacheEntry{
			Timestamp:   time.Now().Unix(),
			OK:          false,
			RateLimited: true,
			RetryAfter:  time.Now().Add(5 * time.Minute).Unix(),
		}
		jsonfile.Write(cachePath, entry)

		_, err := readCache(cachePath)
		if !errors.Is(err, ErrCachedRateLimited) {
			t.Errorf("readCache() error = %v, want %v", err, ErrCachedRateLimited)
		}
	})

	t.Run("rate limited with past RetryAfter returns cache expired", func(t *testing.T) {
		t.Parallel()
		cachePath := filepath.Join(t.TempDir(), "usage.json")

		entry := cacheEntry{
			Timestamp:   time.Now().Add(-time.Minute).Unix(),
			OK:          false,
			RateLimited: true,
			RetryAfter:  time.Now().Add(-time.Second).Unix(),
		}
		jsonfile.Write(cachePath, entry)

		_, err := readCache(cachePath)
		if err == nil || errors.Is(err, ErrCachedRateLimited) {
			t.Errorf("readCache() error = %v, want cache expired", err)
		}
	})

	t.Run("rate limited without RetryAfter uses default TTL fallback", func(t *testing.T) {
		t.Parallel()
		cachePath := filepath.Join(t.TempDir(), "usage.json")

		// Simulates cache written by an older version without RetryAfter.
		entry := cacheEntry{
			Timestamp:   time.Now().Unix(),
			OK:          false,
			RateLimited: true,
		}
		jsonfile.Write(cachePath, entry)

		_, err := readCache(cachePath)
		if !errors.Is(err, ErrCachedRateLimited) {
			t.Errorf("readCache() error = %v, want %v", err, ErrCachedRateLimited)
		}
	})

	t.Run("rate limited without RetryAfter expired returns cache expired", func(t *testing.T) {
		t.Parallel()
		cachePath := filepath.Join(t.TempDir(), "usage.json")

		entry := cacheEntry{
			Timestamp:   time.Now().Add(-ttlRateLimitDefault - time.Second).Unix(),
			OK:          false,
			RateLimited: true,
		}
		jsonfile.Write(cachePath, entry)

		_, err := readCache(cachePath)
		if err == nil || errors.Is(err, ErrCachedRateLimited) {
			t.Errorf("readCache() error = %v, want cache expired", err)
		}
	})
}

// TestReadCacheFailure tests that a failed cache entry within TTL returns the failure sentinel.
func TestReadCacheFailure(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cachePath := filepath.Join(dir, "usage.json")

	entry := cacheEntry{
		Timestamp: time.Now().Unix(),
		OK:        false,
	}
	jsonfile.Write(cachePath, entry)

	_, err := readCache(cachePath)
	if !errors.Is(err, ErrCachedFailure) {
		t.Errorf("readCache() error = %v, want %v", err, ErrCachedFailure)
	}
}

// TestReadCacheValid tests that a valid cache entry returns the usage data.
func TestReadCacheValid(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cachePath := filepath.Join(dir, "usage.json")

	entry := cacheEntry{
		Data: &Response{Limits: []Limit{
			{Kind: "session", Percent: 10, ResetsAt: "2026-03-09T11:00:00+00:00"},
		}},
		Timestamp: time.Now().Unix(),
		OK:        true,
	}
	jsonfile.Write(cachePath, entry)

	got, err := readCache(cachePath)
	if err != nil {
		t.Fatalf("readCache() error = %v", err)
	}
	if len(got.Limits) != 1 || got.Limits[0].Percent != 10 {
		t.Errorf("readCache() = %+v, want one limit with Percent=10", got)
	}
}

// TestReadCacheMissing tests that a missing cache file returns an error.
func TestReadCacheMissing(t *testing.T) {
	t.Parallel()

	_, err := readCache("/nonexistent/usage.json")
	if err == nil {
		t.Error("readCache() error = nil, want error for missing file")
	}
	if errors.Is(err, ErrCachedRateLimited) || errors.Is(err, ErrCachedFailure) {
		t.Errorf("readCache() error = %v, want generic error (not sentinel)", err)
	}
}

// TestReadCacheExpired tests that an expired OK cache entry returns an error.
func TestReadCacheExpired(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cachePath := filepath.Join(dir, "usage.json")

	entry := cacheEntry{
		Data:      &Response{Limits: []Limit{{Kind: "session", Percent: 10}}},
		Timestamp: time.Now().Add(-ttlOK - time.Second).Unix(),
		OK:        true,
	}
	jsonfile.Write(cachePath, entry)

	_, err := readCache(cachePath)
	if err == nil {
		t.Error("readCache() error = nil, want error (expired)")
	}
}

// TestReadCacheOKNilData tests that a valid cache entry with nil data returns an error.
func TestReadCacheOKNilData(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cachePath := filepath.Join(dir, "usage.json")

	entry := cacheEntry{
		Timestamp: time.Now().Unix(),
		OK:        true,
		Data:      nil,
	}
	jsonfile.Write(cachePath, entry)

	_, err := readCache(cachePath)
	if err == nil {
		t.Error("readCache() error = nil, want error for nil data")
	}
	if errors.Is(err, ErrCachedRateLimited) || errors.Is(err, ErrCachedFailure) {
		t.Errorf("readCache() error = %v, want generic error (not sentinel)", err)
	}
}

// TestReadCacheExpiredFailure tests that an expired failure cache entry returns "cache expired".
func TestReadCacheExpiredFailure(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cachePath := filepath.Join(dir, "usage.json")

	entry := cacheEntry{
		Timestamp: time.Now().Add(-ttlFail - time.Second).Unix(),
		OK:        false,
	}
	jsonfile.Write(cachePath, entry)

	_, err := readCache(cachePath)
	if err == nil {
		t.Error("readCache() error = nil, want error (expired)")
	}
	if errors.Is(err, ErrCachedFailure) {
		t.Errorf("readCache() error = %v, want cache expired (not sentinel)", err)
	}
}

func TestParseRetryAfter_RFC1123(t *testing.T) {
	t.Parallel()

	t.Run("future date", func(t *testing.T) {
		t.Parallel()

		future := time.Now().Add(2 * time.Minute).UTC().Format(time.RFC1123)
		got := parseRetryAfter(future)
		// Should be roughly 2 minutes (allow 5s tolerance).
		if got < time.Minute || got > 3*time.Minute {
			t.Errorf("parseRetryAfter(%q) = %v, want ~2m", future, got)
		}
	})

	t.Run("past date returns default", func(t *testing.T) {
		t.Parallel()

		past := time.Now().Add(-time.Hour).UTC().Format(time.RFC1123)
		got := parseRetryAfter(past)
		if got != ttlRateLimitDefault {
			t.Errorf("parseRetryAfter(%q) = %v, want %v", past, got, ttlRateLimitDefault)
		}
	})
}

func TestFetch(t *testing.T) {
	ctx := context.Background()

	t.Run("cache hit returns cached data", func(t *testing.T) {
		dir := t.TempDir()
		cachePath := filepath.Join(dir, "usage.json")

		want := &Response{Limits: []Limit{{Kind: "session", Percent: 25}}}
		jsonfile.Write(cachePath, cacheEntry{
			Timestamp: time.Now().Unix(),
			OK:        true,
			Data:      want,
		})

		got, err := Fetch(ctx, "tok", cachePath)
		if err != nil {
			t.Fatalf("Fetch() error = %v", err)
		}
		if len(got.Limits) != 1 || got.Limits[0].Percent != 25 {
			t.Errorf("Fetch() = %+v, want one limit with Percent=25", got)
		}
	})

	t.Run("cached rate limit returns sentinel", func(t *testing.T) {
		dir := t.TempDir()
		cachePath := filepath.Join(dir, "usage.json")

		jsonfile.Write(cachePath, cacheEntry{
			Timestamp:   time.Now().Unix(),
			OK:          false,
			RateLimited: true,
			RetryAfter:  time.Now().Add(5 * time.Minute).Unix(),
		})

		_, err := Fetch(ctx, "tok", cachePath)
		if !errors.Is(err, ErrCachedRateLimited) {
			t.Errorf("Fetch() error = %v, want %v", err, ErrCachedRateLimited)
		}
	})

	t.Run("cached failure returns sentinel", func(t *testing.T) {
		dir := t.TempDir()
		cachePath := filepath.Join(dir, "usage.json")

		jsonfile.Write(cachePath, cacheEntry{
			Timestamp: time.Now().Unix(),
			OK:        false,
		})

		_, err := Fetch(ctx, "tok", cachePath)
		if !errors.Is(err, ErrCachedFailure) {
			t.Errorf("Fetch() error = %v, want %v", err, ErrCachedFailure)
		}
	})

	t.Run("cache miss with API success", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `{"limits":[{"kind":"session","percent":10,"resets_at":"2026-03-09T11:00:00+00:00"}]}`)
		}))
		defer srv.Close()

		orig := usageURL
		usageURL = srv.URL
		t.Cleanup(func() { usageURL = orig })

		dir := t.TempDir()
		cachePath := filepath.Join(dir, "usage.json")

		got, err := Fetch(ctx, "tok", cachePath)
		if err != nil {
			t.Fatalf("Fetch() error = %v", err)
		}
		if len(got.Limits) != 1 || got.Limits[0].Percent != 10 {
			t.Errorf("Fetch() = %+v, want one limit with Percent=10", got)
		}
	})

	t.Run("cache miss with API 500", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		orig := usageURL
		usageURL = srv.URL
		t.Cleanup(func() { usageURL = orig })

		dir := t.TempDir()
		cachePath := filepath.Join(dir, "usage.json")

		_, err := Fetch(ctx, "tok", cachePath)
		if err == nil {
			t.Fatal("Fetch() error = nil, want error")
		}
	})

	t.Run("cache miss with API 429", func(t *testing.T) {
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls++
			w.Header().Set("Retry-After", "300")
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		defer srv.Close()

		orig := usageURL
		usageURL = srv.URL
		t.Cleanup(func() { usageURL = orig })

		dir := t.TempDir()
		cachePath := filepath.Join(dir, "usage.json")

		_, err := Fetch(ctx, "tok", cachePath)
		if err == nil {
			t.Fatal("Fetch() error = nil, want error")
		}
		// Should only make 1 request (Retry-After is "300", not "0").
		if calls != 1 {
			t.Errorf("expected 1 API call, got %d", calls)
		}
	})
}
