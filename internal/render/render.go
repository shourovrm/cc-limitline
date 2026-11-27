package render

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shourovrm/cc-limitline/internal/codexusage"
	"github.com/shourovrm/cc-limitline/internal/policy"
	"github.com/shourovrm/cc-limitline/internal/stdin"
	"github.com/shourovrm/cc-limitline/internal/usage"
)

// ANSI color constants.
const (
	Green   = "\033[32m"
	Yellow  = "\033[33m"
	Red     = "\033[31m"
	Magenta = "\033[35m"
	Cyan    = "\033[36m"
	Orange  = "\033[38;5;208m"
	Dim     = "\033[2m"
	Reset   = "\033[0m"
)

// resetShownPct is the usage from which a gauge shows its reset time; below
// it the time is noise that costs width.
const resetShownPct = 50

// Params holds all data needed to build the statusline.
type Params struct {
	LoginType          string
	Model              string
	ContextUsedPct     *float64 // nil when unavailable
	ContextWindowSize  int      // context_window.context_window_size from stdin
	CompactWindow      string   // raw CLAUDE_CODE_AUTO_COMPACT_WINDOW value
	CompactPctOverride string   // raw CLAUDE_AUTOCOMPACT_PCT_OVERRIDE value
	Exceeds200kTokens  bool
	Usage              *usage.Response
	StdinRateLimits    *struct {
		FiveHour *stdin.RateLimit `json:"five_hour"`
		SevenDay *stdin.RateLimit `json:"seven_day"`
	}
	SubscriptionType string // raw subscription type for peak hours check
	Codex            *codexusage.Response
	ShowCwd          bool
	Cwd              string // raw working directory path
	CwdMaxLen        int
	ShowBranch       bool
	Branch           string // current git branch name
	BranchMaxLen     int
	CacheMiss        bool
	ShowCost         bool
	CostUSD          float64
	ShowEffort       bool
	Effort           string // effort.level from stdin, e.g. "high"
}

// Build assembles the complete statusline string from all collected data.
func Build(p Params) string {
	now := time.Now()
	identity := Identity(p.LoginType, ShortModel(p.Model))
	if p.ShowEffort && p.Effort != "" {
		identity += " " + Dim + ShortEffort(p.Effort) + Reset
	}

	var location []string
	if p.ShowCwd {
		if name := cwdName(p.Cwd, p.CwdMaxLen); name != "" {
			location = append(location, Yellow+name+Reset)
		}
	}
	if p.ShowBranch {
		if name := compactName(p.Branch, p.BranchMaxLen); name != "" {
			location = append(location, Magenta+name+Reset)
		}
	}

	// Context gauge.
	contextPct := 0
	if p.ContextUsedPct != nil {
		contextPct = int(math.Round(*p.ContextUsedPct))
	}
	warnPct := contextWarnPct(p.CompactWindow, p.ContextWindowSize, p.CompactPctOverride)
	contextGauge := Gauge("ctx", contextPct, ContextColorFunc(warnPct)(contextPct), "")
	if contextPct >= warnPct {
		contextGauge += " ⚠️"
	}
	if p.Exceeds200kTokens {
		contextGauge += " 🥵"
	}
	if p.CacheMiss {
		contextGauge += " 🥊"
	}

	// Quota gauges.
	// Aggregate 5h/7d gauges come from stdin rate_limits (instant, no network).
	// Per-model gauges and extra usage come from the usage API (when available).
	var usage5h, usage7d, usageExtra string
	var scopedGauges []string

	if p.StdinRateLimits != nil && p.StdinRateLimits.FiveHour != nil &&
		p.StdinRateLimits.FiveHour.UsedPercentage != nil {
		pct := int(math.Round(*p.StdinRateLimits.FiveHour.UsedPercentage))
		usage5h = Gauge("5h", pct, LevelColor(pct), ResetTimeUnix(p.StdinRateLimits.FiveHour.ResetsAt, now))
	}
	if p.StdinRateLimits != nil && p.StdinRateLimits.SevenDay != nil &&
		p.StdinRateLimits.SevenDay.UsedPercentage != nil {
		pct := int(math.Round(*p.StdinRateLimits.SevenDay.UsedPercentage))
		usage7d = Gauge("wk", pct, LevelColor(pct), ResetTimeUnix(p.StdinRateLimits.SevenDay.ResetsAt, now))
	}

	// Usage API: fall back for aggregate gauges when stdin doesn't provide them,
	// plus per-model gauges and extra usage. The API's limits[] array is
	// self-describing: aggregate limits carry no scope, per-model limits name
	// their model in scope.model.display_name.
	if p.Usage != nil {
		var scoped []usage.Limit

		for _, l := range p.Usage.Limits {
			pct := int(math.Round(l.Percent))
			switch l.Kind {
			case "session":
				if usage5h == "" {
					usage5h = Gauge("5h", pct, LevelColor(pct), ResetTime(l.ResetsAt, now))
				}
			case "weekly_all":
				if usage7d == "" {
					usage7d = Gauge("wk", pct, LevelColor(pct), ResetTime(l.ResetsAt, now))
				}
			case "weekly_scoped":
				if l.Scope != nil && l.Scope.Model != nil && l.Scope.Model.DisplayName != "" {
					scoped = append(scoped, l)
				}
			}
		}

		// The API does not guarantee array order; sort so the line is stable.
		slices.SortFunc(scoped, func(a, b usage.Limit) int {
			return strings.Compare(a.Scope.Model.DisplayName, b.Scope.Model.DisplayName)
		})
		for _, l := range scoped {
			pct := int(math.Round(l.Percent))
			label := ShortModel(l.Scope.Model.DisplayName)
			scopedGauges = append(scopedGauges, Gauge(label, pct, LevelColor(pct), ResetTime(l.ResetsAt, now)))
		}

		if e := p.Usage.ExtraUsage; e != nil && e.IsEnabled && e.MonthlyLimit != nil && e.UsedCredits != nil {
			usageExtra = ExtraUsage(int(*e.UsedCredits)/100, int(*e.MonthlyLimit)/100)
		}
	}
	if usage5h != "" && policy.IsPeakHours(now, p.SubscriptionType) {
		usage5h = "⚡️" + usage5h
	}

	quota := []string{contextGauge}
	for _, gauge := range append([]string{usage5h, usage7d}, scopedGauges...) {
		if gauge != "" {
			quota = append(quota, gauge)
		}
	}

	var costStr string
	if p.ShowCost && p.CostUSD > 0 {
		costStr = Cost(p.CostUSD)
	}

	out := Output(identity, strings.Join(location, " "), strings.Join(quota, "  "), CodexGauges(p.Codex, now), costStr, usageExtra)
	// Leading reset clears stale ANSI state from previous renders.
	// Non-breaking spaces prevent the terminal from collapsing whitespace.
	return Reset + strings.ReplaceAll(out, " ", "\u00A0")
}

func contextWarnPct(compactWindow string, contextWindowSize int, compactPctOverride string) int {
	pct := int(math.Round(
		float64(compactWindowPct(compactWindow, contextWindowSize)) *
			float64(warnPctOfCompactWindow(compactPctOverride)) / 100,
	))
	return max(1, pct)
}

func compactWindowPct(compactWindow string, contextWindowSize int) int {
	windowTokens, err := strconv.Atoi(compactWindow)
	if err != nil || windowTokens <= 0 || contextWindowSize <= 0 {
		return 100
	}

	pct := int(math.Round(float64(windowTokens) / float64(contextWindowSize) * 100))
	if pct < 1 {
		return 1
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func warnPctOfCompactWindow(compactPctOverride string) int {
	pct, err := strconv.Atoi(compactPctOverride)
	if err != nil || pct <= 0 || pct > 100 {
		return 50
	}
	return max(1, pct-5)
}

// verticalLevels are the eight heights of a one-cell gauge, empty to full.
var verticalLevels = []rune("▁▂▃▄▅▆▇█")

// VerticalBar renders pct as a single cell whose height follows the usage.
func VerticalBar(pct int) string {
	pct = max(0, min(100, pct))
	return string(verticalLevels[min(len(verticalLevels)-1, pct*len(verticalLevels)/100)])
}

// Gauge renders a dim label, a one-cell bar and the percentage, e.g. "ctx▅56".
// The reset time follows once usage reaches resetShownPct.
func Gauge(label string, pct int, color, resetTime string) string {
	pct = max(0, min(100, pct))
	s := Dim + label + Reset + color + VerticalBar(pct) + strconv.Itoa(pct) + Reset
	if resetTime != "" && pct >= resetShownPct {
		s += " " + Dim + "↻" + resetTime + Reset
	}
	return s
}

// ContextColorFunc returns a color function for context window usage zones:
//   - Smart (green):  0–40%  — model performs at full capability
//   - Dumb (yellow):  41–60% — quality starts to degrade
//   - Danger (orange): 61%–warnPct — significant quality loss
//   - Near compaction (red): ≥warnPct — approaching auto-compaction
func ContextColorFunc(warnPct int) func(int) string {
	return func(pct int) string {
		switch {
		case pct >= warnPct:
			return Red
		case pct > 60:
			return Orange
		case pct > 40:
			return Yellow
		default:
			return Green
		}
	}
}

// LevelColor colours a quota by how close it is to its limit.
func LevelColor(pct int) string {
	switch {
	case pct >= 80:
		return Red
	case pct >= 50:
		return Yellow
	default:
		return Green
	}
}

// Identity returns the "Login Type | Model" segment.
func Identity(loginType, model string) string {
	switch {
	case model != "" && loginType != "":
		return Cyan + loginType + Reset + Dim + " │ " + Reset + Cyan + model + Reset
	case model != "":
		return Cyan + model + Reset
	default:
		return ""
	}
}

// modelAbbreviations shortens model family names for the narrow line.
var modelAbbreviations = map[string]string{
	"Opus":   "Op",
	"Sonnet": "Son",
	"Haiku":  "Hk",
	"Fable":  "Fab",
}

// ShortModel shortens a display name: "Opus 5.5 (1M context)" becomes "Op-5.5"
// and a bare family name such as "Fable" becomes "Fab". Unknown families are kept.
func ShortModel(name string) string {
	fields := strings.Fields(name)
	if len(fields) == 0 {
		return ""
	}
	short := fields[0]
	if abbreviation, ok := modelAbbreviations[short]; ok {
		short = abbreviation
	}
	if len(fields) > 1 && !strings.HasPrefix(fields[1], "(") {
		short += "-" + fields[1]
	}
	return short
}

// effortAbbreviations shortens effort levels; unknown levels are kept.
var effortAbbreviations = map[string]string{
	"low":    "lo",
	"medium": "med",
	"high":   "hi",
	"xhigh":  "xhi",
}

// ShortEffort shortens an effort level, e.g. "medium" becomes "med".
func ShortEffort(level string) string {
	if abbreviation, ok := effortAbbreviations[level]; ok {
		return abbreviation
	}
	return level
}

// CodexGauges renders the ChatGPT plan's windows after a "gpt" label, e.g.
// "gpt mo▁3". It returns "" when there is no paid plan to show.
func CodexGauges(codex *codexusage.Response, now time.Time) string {
	if codex == nil || codex.PlanType == "" || codex.PlanType == "free" {
		return ""
	}
	windows := codex.Windows()
	if len(windows) == 0 {
		return ""
	}
	gauges := []string{Cyan + "gpt" + Reset}
	for _, w := range windows {
		pct := int(math.Round(w.UsedPercent))
		gauges = append(gauges, Gauge(windowLabel(w.LimitWindowSeconds), pct, LevelColor(pct), formatReset(time.Unix(w.ResetAt, 0), now)))
	}
	return strings.Join(gauges, " ")
}

// windowLabel names a usage window by its length: "5h", "wk", "mo" or "<n>d".
func windowLabel(seconds int64) string {
	const day = 24 * 60 * 60
	switch {
	case seconds < day:
		return fmt.Sprintf("%dh", seconds/3600)
	case seconds == 7*day:
		return "wk"
	case seconds >= 28*day && seconds <= 31*day:
		return "mo"
	default:
		return fmt.Sprintf("%dd", seconds/day)
	}
}

// Output joins the non-empty groups of the status line with separators.
func Output(identity, location, quota, codex, cost, usageExtra string) string {
	out := identity
	for _, group := range []string{location, quota, codex, cost, usageExtra} {
		if group != "" {
			out += Dim + " │ " + Reset + group
		}
	}
	return out
}

// ResetTime formats an RFC 3339 reset timestamp with formatReset.
func ResetTime(iso string, now time.Time) string {
	if iso == "" {
		return ""
	}
	target, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return ""
	}
	return formatReset(target, now)
}

// ResetTimeUnix formats a Unix reset timestamp with formatReset.
// Returns "" when ts is nil.
func ResetTimeUnix(ts *float64, now time.Time) string {
	if ts == nil {
		return ""
	}
	return formatReset(time.Unix(int64(*ts), 0), now)
}

// formatReset shows just the time for a reset today, the weekday and time
// within a week, and the date for anything later (monthly windows).
func formatReset(target, now time.Time) string {
	local := target.Local()
	y1, m1, d1 := now.Local().Date()
	y2, m2, d2 := local.Date()
	switch {
	case y1 == y2 && m1 == m2 && d1 == d2:
		return local.Format("15:04")
	case local.Sub(now) < 7*24*time.Hour:
		return local.Format("Mon 15:04")
	default:
		return local.Format("2 Jan")
	}
}

// Cost formats a USD cost value for display (e.g. "$1.23").
func Cost(usd float64) string {
	return fmt.Sprintf("$%.2f", usd)
}

// ExtraUsage returns the "$used/$limit" string for pay-as-you-go overage.
// Returns "" when used is zero. Colors red when 80%+ of limit is used.
func ExtraUsage(used, limit int) string {
	if used == 0 {
		return ""
	}
	s := fmt.Sprintf("$%d/$%d", used, limit)
	if limit > 0 && used*100/limit >= 80 {
		return Red + s + Reset
	}
	return s
}

// cwdName extracts the last path segment from cwd as the folder name.
func cwdName(cwd string, maxLen int) string {
	// Normalize separators for cross-platform support.
	name := filepath.Base(strings.ReplaceAll(cwd, `\`, "/"))
	switch {
	case name == "." || name == "/" || name == `\`:
		return ""
	case len(name) == 2 && name[1] == ':':
		// Bare Windows drive letter (e.g. "C:") — root of a drive.
		return ""
	}
	return compactName(name, maxLen)
}

// compactName truncates a name to maxLen runes using a Unicode ellipsis.
func compactName(name string, maxLen int) string {
	runes := []rune(name)
	if len(runes) <= maxLen {
		return name
	}
	half := (maxLen - 1) / 2
	return string(runes[:half]) + "…" + string(runes[len(runes)-(maxLen-1-half):])
}
