package render

import (
	"strings"
	"testing"
	"time"

	"github.com/shourovrm/cc-limitline/internal/codexusage"
	"github.com/shourovrm/cc-limitline/internal/usage"
)

func TestContextColorFunc(t *testing.T) {
	t.Parallel()

	colorFn := ContextColorFunc(80)

	tests := []struct {
		name string
		pct  int
		want string
	}{
		{name: "smart zone 0%", pct: 0, want: Green},
		{name: "smart zone 40%", pct: 40, want: Green},
		{name: "dumb zone 41%", pct: 41, want: Yellow},
		{name: "dumb zone 60%", pct: 60, want: Yellow},
		{name: "danger zone 61%", pct: 61, want: Orange},
		{name: "danger zone 79%", pct: 79, want: Orange},
		{name: "near compaction 80%", pct: 80, want: Red},
		{name: "near compaction 100%", pct: 100, want: Red},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := colorFn(tt.pct)
			if got != tt.want {
				t.Errorf("ContextColorFunc(80)(%d) = %q, want %q", tt.pct, got, tt.want)
			}
		})
	}
}

func TestRenderOutput(t *testing.T) {
	t.Parallel()

	sep := Dim + " │ " + Reset
	ident := Cyan + "Pro" + Reset

	tests := []struct {
		name       string
		location   string
		quota      string
		codex      string
		cost       string
		usageExtra string
		want       string
	}{
		{
			name:  "identity and quota only",
			quota: "ctx▂23",
			want:  ident + sep + "ctx▂23",
		},
		{
			name:     "with location",
			location: "myproject feat/foo",
			quota:    "ctx▂23",
			want:     ident + sep + "myproject feat/foo" + sep + "ctx▂23",
		},
		{
			name:  "with codex",
			quota: "ctx▂23",
			codex: "gpt mo▁3",
			want:  ident + sep + "ctx▂23" + sep + "gpt mo▁3",
		},
		{
			name:       "all groups in order",
			location:   "myproject",
			quota:      "ctx▂23  5h▁9",
			codex:      "gpt mo▁3",
			cost:       "$0.04",
			usageExtra: "$40/$50",
			want: ident + sep + "myproject" + sep + "ctx▂23  5h▁9" + sep + "gpt mo▁3" + sep +
				"$0.04" + sep + "$40/$50",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := Output(ident, tt.location, tt.quota, tt.codex, tt.cost, tt.usageExtra)
			if got != tt.want {
				t.Errorf("Output() =\n  %q\nwant\n  %q", got, tt.want)
			}
		})
	}
}

func TestFormatResetTime(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 9, 10, 0, 0, 0, time.Local)

	tests := []struct {
		name   string
		target time.Time
		want   string
	}{
		{name: "today shows the time", target: time.Date(2026, 3, 9, 13, 0, 0, 0, time.Local), want: "13:00"},
		{name: "this week shows the weekday", target: time.Date(2026, 3, 15, 8, 0, 0, 0, time.Local), want: "Sun 08:00"},
		{name: "later shows the date", target: time.Date(2026, 4, 8, 8, 0, 0, 0, time.Local), want: "8 Apr"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := formatReset(tt.target, now); got != tt.want {
				t.Errorf("formatReset() = %q, want %q", got, tt.want)
			}
		})
	}

	if got := ResetTime("", now); got != "" {
		t.Errorf("ResetTime('') = %q, want empty", got)
	}
}

func TestExtraUsage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		used, limit int
		want        string
	}{
		{name: "zero usage hidden", used: 0, limit: 50, want: ""},
		{name: "below threshold", used: 12, limit: 50, want: "$12/$50"},
		{name: "at 80% red", used: 40, limit: 50, want: Red + "$40/$50" + Reset},
		{name: "above 80% red", used: 45, limit: 50, want: Red + "$45/$50" + Reset},
		{name: "zero limit", used: 5, limit: 0, want: "$5/$0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := ExtraUsage(tt.used, tt.limit)
			if got != tt.want {
				t.Errorf("ExtraUsage(%d, %d) = %q, want %q", tt.used, tt.limit, got, tt.want)
			}
		})
	}
}

func TestGauge(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		pct   int
		reset string
		want  string
	}{
		{name: "below 50 hides the reset time", pct: 41, reset: "Thu 10:59", want: Dim + "wk" + Reset + Green + "▄41" + Reset},
		{name: "from 50 shows the reset time", pct: 83, reset: "17:29", want: Dim + "wk" + Reset + Green + "▇83" + Reset + " " + Dim + "↻17:29" + Reset},
		{name: "clamps above 100", pct: 120, want: Dim + "wk" + Reset + Green + "█100" + Reset},
		{name: "clamps below 0", pct: -5, want: Dim + "wk" + Reset + Green + "▁0" + Reset},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Gauge("wk", tt.pct, Green, tt.reset); got != tt.want {
				t.Errorf("Gauge() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestVerticalBar(t *testing.T) {
	t.Parallel()

	tests := map[int]string{0: "▁", 12: "▁", 13: "▂", 56: "▅", 87: "▇", 88: "█", 100: "█"}
	for pct, want := range tests {
		if got := VerticalBar(pct); got != want {
			t.Errorf("VerticalBar(%d) = %q, want %q", pct, got, want)
		}
	}
}

func TestLevelColor(t *testing.T) {
	t.Parallel()

	tests := map[int]string{0: Green, 49: Green, 50: Yellow, 79: Yellow, 80: Red, 100: Red}
	for pct, want := range tests {
		if got := LevelColor(pct); got != want {
			t.Errorf("LevelColor(%d) = %q, want %q", pct, got, want)
		}
	}
}

func TestShortModel(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"Opus 5.5":              "Op-5.5",
		"Opus 5.5 (1M context)": "Op-5.5",
		"Sonnet 4.6":            "Son-4.6",
		"Haiku 5.5":             "Hk-5.5",
		"Fable 5":               "Fab-5",
		"Fable":                 "Fab",
		"Mythos 5.1":            "Mythos-5.1",
		"":                      "",
	}
	for name, want := range tests {
		if got := ShortModel(name); got != want {
			t.Errorf("ShortModel(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestShortEffort(t *testing.T) {
	t.Parallel()

	tests := map[string]string{"low": "lo", "medium": "med", "high": "hi", "xhigh": "xhi", "max": "max"}
	for level, want := range tests {
		if got := ShortEffort(level); got != want {
			t.Errorf("ShortEffort(%q) = %q, want %q", level, got, want)
		}
	}
}

func TestCodexGauges(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.Local)
	month := &codexusage.Window{UsedPercent: 3, LimitWindowSeconds: 30 * 24 * 3600, ResetAt: now.AddDate(0, 0, 30).Unix()}
	fiveHours := &codexusage.Window{UsedPercent: 62, LimitWindowSeconds: 5 * 3600, ResetAt: now.Add(2 * time.Hour).Unix()}

	tests := []struct {
		name  string
		codex *codexusage.Response
		want  string
	}{
		{name: "no login", codex: nil, want: ""},
		{name: "free plan is hidden", codex: &codexusage.Response{PlanType: "free", RateLimit: &codexusage.RateLimit{PrimaryWindow: month}}, want: ""},
		{name: "plan without windows is hidden", codex: &codexusage.Response{PlanType: "go"}, want: ""},
		{
			name:  "go plan with one monthly window",
			codex: &codexusage.Response{PlanType: "go", RateLimit: &codexusage.RateLimit{PrimaryWindow: month}},
			want:  Cyan + "gpt" + Reset + " " + Gauge("mo", 3, Green, ""),
		},
		{
			name:  "plan with a 5-hour and a monthly window",
			codex: &codexusage.Response{PlanType: "plus", RateLimit: &codexusage.RateLimit{PrimaryWindow: fiveHours, SecondaryWindow: month}},
			want:  Cyan + "gpt" + Reset + " " + Gauge("5h", 62, Yellow, "12:00") + " " + Gauge("mo", 3, Green, ""),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := CodexGauges(tt.codex, now); got != tt.want {
				t.Errorf("CodexGauges() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWindowLabel(t *testing.T) {
	t.Parallel()

	const day = 24 * 3600
	tests := map[int64]string{5 * 3600: "5h", 7 * day: "wk", 30 * day: "mo", 3 * day: "3d"}
	for seconds, want := range tests {
		if got := windowLabel(seconds); got != want {
			t.Errorf("windowLabel(%d) = %q, want %q", seconds, got, want)
		}
	}
}

func TestIdentity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		model, loginType string
		want             string
	}{
		{
			name:      "login type and model",
			model:     "Opus",
			loginType: "Pro",
			want:      Cyan + "Pro" + Reset + Dim + " │ " + Reset + Cyan + "Opus" + Reset,
		},
		{name: "model only", model: "Sonnet", loginType: "", want: Cyan + "Sonnet" + Reset},
		{name: "both empty", model: "", loginType: "", want: ""},
		{name: "plan only returns empty", model: "", loginType: "Pro", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := Identity(tt.loginType, tt.model)
			if got != tt.want {
				t.Errorf("Identity(%q, %q) = %q, want %q", tt.loginType, tt.model, got, tt.want)
			}
		})
	}
}

func TestContextColorFunc_custom_warnPct(t *testing.T) {
	t.Parallel()

	colorFn := ContextColorFunc(85)

	tests := []struct {
		name string
		pct  int
		want string
	}{
		{name: "84% is orange (danger)", pct: 84, want: Orange},
		{name: "85% is red (near compaction)", pct: 85, want: Red},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := colorFn(tt.pct)
			if got != tt.want {
				t.Errorf("ContextColorFunc(85)(%d) = %q, want %q", tt.pct, got, tt.want)
			}
		})
	}
}

func TestContextWarnPct(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name               string
		compactWindow      string
		contextWindowSize  int
		compactPctOverride string
		want               int
	}{
		{
			name:              "default",
			contextWindowSize: 1000000,
			want:              50,
		},
		{
			name:              "absolute compact window",
			compactWindow:     "400000",
			contextWindowSize: 1000000,
			want:              20,
		},
		{
			name:               "percentage override applies to absolute compact window",
			compactWindow:      "400000",
			contextWindowSize:  1000000,
			compactPctOverride: "75",
			want:               28,
		},
		{
			name:               "percentage override applies to full window by default",
			contextWindowSize:  1000000,
			compactPctOverride: "75",
			want:               70,
		},
		{
			name:              "absolute compact window rounds",
			compactWindow:     "333333",
			contextWindowSize: 1000000,
			want:              17,
		},
		{
			name:              "absolute compact window clamps high",
			compactWindow:     "2000000",
			contextWindowSize: 1000000,
			want:              50,
		},
		{
			name:              "absolute compact window clamps low",
			compactWindow:     "1",
			contextWindowSize: 1000000,
			want:              1,
		},
		{
			name:               "invalid absolute compact window uses full window",
			compactWindow:      "not-a-number",
			contextWindowSize:  1000000,
			compactPctOverride: "75",
			want:               70,
		},
		{
			name:               "missing context window size uses full window",
			compactWindow:      "400000",
			compactPctOverride: "75",
			want:               70,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := contextWarnPct(tt.compactWindow, tt.contextWindowSize, tt.compactPctOverride)
			if got != tt.want {
				t.Errorf("contextWarnPct(%q, %d, %q) = %d, want %d",
					tt.compactWindow,
					tt.contextWindowSize,
					tt.compactPctOverride,
					got,
					tt.want,
				)
			}
		})
	}
}

func TestCost(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		usd  float64
		want string
	}{
		{name: "zero", usd: 0, want: "$0.00"},
		{name: "small", usd: 0.05, want: "$0.05"},
		{name: "typical", usd: 1.23, want: "$1.23"},
		{name: "large", usd: 42.5, want: "$42.50"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := Cost(tt.usd)
			if got != tt.want {
				t.Errorf("Cost(%v) = %q, want %q", tt.usd, got, tt.want)
			}
		})
	}
}

func TestResetTime_invalid(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 9, 10, 0, 0, 0, time.UTC)
	got := ResetTime("not-a-date", now)
	if got != "" {
		t.Errorf("ResetTime(invalid) = %q, want empty", got)
	}
}

func TestResetTimeUnix(t *testing.T) {
	t.Parallel()

	// Use local time to match ResetTimeUnix's .Local() conversion.
	now := time.Date(2026, 3, 9, 10, 0, 0, 0, time.Local)

	sameDayTS := float64(now.Add(time.Hour).Unix())
	diffDayTS := float64(now.Add(48 * time.Hour).Unix())
	wantSameDay := now.Add(time.Hour).Format("15:04")
	wantDiffDay := now.Add(48 * time.Hour).Format("Mon 15:04")

	tests := []struct {
		name string
		ts   *float64
		want string
	}{
		{name: "nil timestamp", ts: nil, want: ""},
		{name: "same day", ts: &sameDayTS, want: wantSameDay},
		{name: "different day", ts: &diffDayTS, want: wantDiffDay},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := ResetTimeUnix(tt.ts, now)
			if got != tt.want {
				t.Errorf("ResetTimeUnix() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCompactName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		input  string
		maxLen int
		want   string
	}{
		{
			name:   "short name unchanged",
			input:  "main",
			maxLen: 30,
			want:   "main",
		},
		{
			name:   "exactly at limit",
			input:  strings.Repeat("a", 30),
			maxLen: 30,
			want:   strings.Repeat("a", 30),
		},
		{
			name:   "truncated with ellipsis",
			input:  "backup/feat-support-cc-limitline-progress-tracker",
			maxLen: 30,
			want:   "backup/feat-su…rogress-tracker",
		},
		{
			name:   "empty string",
			input:  "",
			maxLen: 30,
			want:   "",
		},
		{
			name:   "multibyte unicode",
			input:  "日本語テスト文字列",
			maxLen: 5,
			want:   "日本…字列",
		},
		{
			name:   "maxLen 3",
			input:  "abcdef",
			maxLen: 3,
			want:   "a…f",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := compactName(tt.input, tt.maxLen)
			if got != tt.want {
				t.Errorf("compactName(%q, %d) = %q, want %q", tt.input, tt.maxLen, got, tt.want)
			}
			if len([]rune(got)) > tt.maxLen {
				t.Errorf("compactName(%q, %d) rune length = %d, exceeds maxLen", tt.input, tt.maxLen, len([]rune(got)))
			}
		})
	}
}

func TestBuild_CacheMiss(t *testing.T) {
	t.Parallel()

	pct := 25.0
	base := Params{
		LoginType:      "Pro",
		Model:          "Opus",
		ContextUsedPct: &pct,
	}

	t.Run("cache miss shows indicator", func(t *testing.T) {
		t.Parallel()
		p := base
		p.CacheMiss = true
		got := Build(p)
		if !strings.Contains(got, "🥊") {
			t.Errorf("Build() with CacheMiss=true should contain 🥊, got %q", got)
		}
	})

	t.Run("cache hit hides indicator", func(t *testing.T) {
		t.Parallel()
		p := base
		p.CacheMiss = false
		got := Build(p)
		// Replace NBSP back to space for comparison.
		normalized := strings.ReplaceAll(got, "\u00A0", " ")
		if strings.Contains(normalized, "🥊") {
			t.Errorf("Build() with CacheMiss=false should not contain 🥊, got %q", got)
		}
	})
}

func TestCwdName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		cwd    string
		maxLen int
		want   string
	}{
		{
			name:   "simple path",
			cwd:    "/Users/fredrik/code/public/cc-limitline",
			maxLen: 30,
			want:   "cc-limitline",
		},
		{
			name:   "root path",
			cwd:    "/",
			maxLen: 30,
			want:   "",
		},
		{
			name:   "empty cwd",
			cwd:    "",
			maxLen: 30,
			want:   "",
		},
		{
			name:   "trailing slash",
			cwd:    "/Users/fredrik/code/cc-limitline/",
			maxLen: 30,
			want:   "cc-limitline",
		},
		{
			name:   "long name truncated",
			cwd:    "/home/user/my-very-long-project-name-that-exceeds-limit",
			maxLen: 20,
			want:   "my-very-l…eeds-limit",
		},
		{
			name:   "windows path",
			cwd:    `C:\Users\oa\code\cc-limitline`,
			maxLen: 30,
			want:   "cc-limitline",
		},
		{
			name:   "home directory",
			cwd:    "/Users/fredrik",
			maxLen: 30,
			want:   "fredrik",
		},
		{
			name:   "windows root C:\\",
			cwd:    `C:\`,
			maxLen: 30,
			want:   "",
		},
		{
			name:   "windows root C:/",
			cwd:    "C:/",
			maxLen: 30,
			want:   "",
		},
		{
			name:   "bare windows drive letter",
			cwd:    "C:",
			maxLen: 30,
			want:   "",
		},
		{
			name:   "dot cwd",
			cwd:    ".",
			maxLen: 30,
			want:   "",
		},
		{
			name:   "backslash only",
			cwd:    `\`,
			maxLen: 30,
			want:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := cwdName(tt.cwd, tt.maxLen)
			if got != tt.want {
				t.Errorf("cwdName(%q, %d) = %q, want %q", tt.cwd, tt.maxLen, got, tt.want)
			}
		})
	}
}

func TestBuild_ScopedModelSubBars(t *testing.T) {
	t.Parallel()

	pct := 25.0
	// The identity segment echoes Model, so keep it clear of the sub-bar
	// labels below — otherwise the ordering assertion matches the wrong
	// occurrence of the name.
	base := Params{
		LoginType:      "Max",
		Model:          "Sonnet 4.6",
		ContextUsedPct: &pct,
	}

	t.Run("renders a sub-bar per scoped model, sorted by name", func(t *testing.T) {
		t.Parallel()

		p := base
		p.Usage = &usage.Response{Limits: []usage.Limit{
			{Kind: "session", Group: "session", Percent: 7},
			{Kind: "weekly_all", Group: "weekly", Percent: 40},
			// Deliberately out of alphabetical order — output must be sorted.
			{
				Kind: "weekly_scoped", Group: "weekly", Percent: 47, IsActive: true,
				Scope: &usage.Scope{Model: &usage.ModelScope{DisplayName: "Fable"}},
			},
			{
				Kind: "weekly_scoped", Group: "weekly", Percent: 12,
				Scope: &usage.Scope{Model: &usage.ModelScope{DisplayName: "Ant"}},
			},
		}}

		got := strings.ReplaceAll(Build(p), " ", " ")

		if !strings.Contains(got, Dim+"Fab"+Reset+Green+"▄47") {
			t.Errorf("Build() missing Fable sub-bar at 47%%, got %q", got)
		}
		if !strings.Contains(got, Dim+"Ant"+Reset+Green+"▁12") {
			t.Errorf("Build() missing Ant sub-bar at 12%%, got %q", got)
		}
		if strings.Index(got, "Ant") > strings.Index(got, "Fab") {
			t.Errorf("sub-bars not sorted by display name, got %q", got)
		}
	})

	t.Run("aggregate limits fall back to limits[] when stdin has none", func(t *testing.T) {
		t.Parallel()

		p := base
		p.Usage = &usage.Response{Limits: []usage.Limit{
			{Kind: "session", Group: "session", Percent: 7},
			{Kind: "weekly_all", Group: "weekly", Percent: 40},
		}}

		got := strings.ReplaceAll(Build(p), " ", " ")

		if !strings.Contains(got, Dim+"5h"+Reset+Green+"▁7") {
			t.Errorf("Build() missing 5h bar from limits[], got %q", got)
		}
		if !strings.Contains(got, Dim+"wk"+Reset+Green+"▄40") {
			t.Errorf("Build() missing 7d bar from limits[], got %q", got)
		}
	})

	t.Run("scoped limit without a model scope is skipped", func(t *testing.T) {
		t.Parallel()

		p := base
		p.Usage = &usage.Response{Limits: []usage.Limit{
			{Kind: "weekly_scoped", Group: "weekly", Percent: 99, Scope: nil},
			{Kind: "weekly_scoped", Group: "weekly", Percent: 98, Scope: &usage.Scope{Model: nil}},
		}}

		got := strings.ReplaceAll(Build(p), " ", " ")

		if strings.Contains(got, "99") || strings.Contains(got, "98") {
			t.Errorf("Build() rendered a scoped limit with no model, got %q", got)
		}
	})
}

func TestBuild_Effort(t *testing.T) {
	t.Parallel()

	pct := 25.0
	base := Params{
		LoginType:      "Max",
		Model:          "Fable",
		ContextUsedPct: &pct,
		Effort:         "high",
	}

	t.Run("shown when enabled", func(t *testing.T) {
		t.Parallel()
		p := base
		p.ShowEffort = true
		if got := Build(p); !strings.Contains(got, Dim+"hi"+Reset) {
			t.Errorf("Build() with ShowEffort=true should contain effort segment, got %q", got)
		}
	})

	t.Run("hidden when disabled", func(t *testing.T) {
		t.Parallel()
		if got := Build(base); strings.Contains(got, Dim+"hi"+Reset) {
			t.Errorf("Build() with ShowEffort=false should not contain effort, got %q", got)
		}
	})

	t.Run("hidden when level empty", func(t *testing.T) {
		t.Parallel()
		p := base
		p.ShowEffort = true
		p.Effort = ""
		normalized := strings.ReplaceAll(Build(p), " ", " ")
		if strings.Contains(normalized, "│ "+Cyan+Reset) {
			t.Errorf("Build() with empty Effort should not add empty segment, got %q", normalized)
		}
	})
}
