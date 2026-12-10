# cc-limitline

A minimalistic [Claude Code status line](https://code.claude.com/docs/en/statusline).

```
Max │ Fab-5 hi │ project main │ ctx▅56  5h▆83 ↻17:29  wk▄41  Fab▁0 │ gpt mo▁3
```

It shows your subscription plan, the current model and effort, context window
usage, and quota usage as one-cell vertical gauges (`▁` empty to `█` full) —
including **a gauge per model** you have a scoped weekly limit on, and
optionally your ChatGPT plan's Codex windows. A gauge shows its reset time
(`↻`) only once it reaches 50%. Written in Go, stdlib only, no external
dependencies.

## Why this exists

Anthropic's OAuth usage API used to report per-model quota in flat fields:
`seven_day_sonnet`, `seven_day_opus`, and friends. It doesn't anymore. Those
fields are still in the response, but they are always `null`. Per-model quota
now arrives in a generic, self-describing `limits[]` array:

```json
{
  "kind": "weekly_scoped",
  "percent": 47,
  "resets_at": "2026-07-16T04:59:59+00:00",
  "scope": { "model": { "display_name": "Fable" } },
  "is_active": true
}
```

Status lines that still read the old fields render no per-model bar at all — not
for Sonnet, not for Opus, and they have nowhere to put a newer model like Fable.

`cc-limitline` reads `limits[]` directly. Every `weekly_scoped` entry becomes a
sub-bar, labeled from `scope.model.display_name` and sorted by that name. Any
model Anthropic adds later shows up with no code change.

| `limits[]` entry | Renders as |
| ---------------- | ---------- |
| `kind: session` | the 5-hour bar |
| `kind: weekly_all` | the 7-day bar |
| `kind: weekly_scoped` | one sub-bar per model, appended to the 7-day bar |

The 5-hour and 7-day bars prefer the rate-limit data Claude Code passes on
stdin, which costs no network call and never rate-limits. The usage API is only
consulted for the per-model bars, and as a fallback when stdin omits the
aggregates. If the API is unreachable, you still get every bar except the
per-model ones.

> [!NOTE]
>
> The quota bars require a Claude Code subscription (Pro, Max, or Team). They are
> not available to Enterprise or API-key users. Bars may also disappear if the
> usage API is temporarily down or rate limited — run with `-debug` to diagnose.

## Indicator legend

| Indicator            | Meaning                                                                                                                                                              |
| -------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `⚡️`                 | Peak hours: the 5-hour limit burns faster than normal                                                                                                                |
| `⚠️`                 | Approaching the auto-compaction threshold                                                                                                                            |
| `🥵`                 | Extended context (>200k tokens) — model quality may degrade                                                                                                          |
| `🥊`                 | [Prompt cache](https://platform.claude.com/docs/en/build-with-claude/prompt-caching#how-prompt-caching-works) miss — this turn was not served from cache (costs more) |

## ChatGPT plan gauges

With `-codex`, the status line also shows your ChatGPT plan's usage, read from
the Codex CLI login. The group starts with `gpt` in cyan and adds one gauge per
window the plan reports, labelled by its length:

```
│ gpt mo▁3            Go plan: one 30-day window, 3% used
│ gpt 5h▆83 ↻14:10  wk▂20   a plan with a 5-hour and a weekly window
```

A 5-hour window matters most when you generate images, which use it up
quickly; once a gauge reaches 50% it shows its reset time. The group is hidden
when there is no Codex login, the plan is free, or the login has expired. Log
in once with `codex login` and add `-codex` to the status line command.

## Installation

Build the binary:

```bash
git clone https://github.com/shourovrm/cc-limitline.git
cd cc-limitline
go build -o ~/.local/bin/cc-limitline .
```

No Go installed? `./pok go-test` bootstraps a pinned, checksum-verified Go
toolchain into `.pocket/tools/` on first run, and you can build with it directly:

```bash
.pocket/tools/go/1.26.3/go/bin/go build -o ~/.local/bin/cc-limitline .
```

Then point your status line at it in `~/.claude/settings.json`:

```json
{
  "statusLine": {
    "type": "command",
    "command": "/home/you/.local/bin/cc-limitline"
  }
}
```

Restart Claude Code.

## Flags

| Flag                  | Default | Description                                          |
| --------------------- | ------- | ---------------------------------------------------- |
| `-debug`              | `false` | Write warnings/errors to `/tmp/cc-limitline/debug.log` |
| `-cwd`                | `false` | Show the working directory name                      |
| `-cwd-max-len`        | `30`    | Max display length for the working directory name    |
| `-git-branch`         | `false` | Show the git branch                                  |
| `-git-branch-max-len` | `30`    | Max display length for the git branch                |
| `-cost`               | `false` | Show estimated session cost (always on for API-key users) |
| `-effort`             | `false` | Show the model effort level (e.g. `high`)            |
| `-codex`              | `false` | Show the ChatGPT plan's usage windows from the Codex CLI login |
| `-usage-file`         |         | Read usage data from a file instead of the API       |
| `-version`            | `false` | Print the version and exit                           |

```json
{
  "statusLine": {
    "type": "command",
    "command": "cc-limitline -cwd -git-branch"
  }
}
```

## Architecture

Single binary. `main.go` orchestrates the `internal/` packages.

**Data flow:** stdin JSON → parse input + read credentials → fetch usage
(cached) + fetch ChatGPT usage (cached, with `-codex`) → render ANSI → stdout

- **Credential resolution:** detects an API provider from the environment,
  following [Claude Code's authentication precedence](https://code.claude.com/docs/en/authentication#credential-management)
  (`CLAUDE_CODE_USE_MANTLE`, `CLAUDE_CODE_USE_BEDROCK`, `CLAUDE_CODE_USE_VERTEX`,
  `CLAUDE_CODE_USE_FOUNDRY`, `ANTHROPIC_API_KEY` / `ANTHROPIC_AUTH_TOKEN`,
  `CLAUDE_CODE_OAUTH_TOKEN`) and displays the provider name instead of a plan.
  Otherwise it reads OAuth credentials from the macOS Keychain, falling back to
  `~/.claude/.credentials.json` — so it works on any platform. Failure is
  non-fatal; the quota bars are simply omitted.
- **Usage API:** `GET https://api.anthropic.com/api/oauth/usage` with an OAuth
  bearer token, 5-second timeout. Cached in `/tmp/cc-limitline/usage.json` (60s
  TTL on success, 15s on failure) with backoff on 429.
- **Context gauge:** one vertical cell in four color zones, after
  [Dax Horthy's "dumb zone" theory](https://www.youtube.com/watch?v=rmvDxxNubIg&t=493s)
  of context-window quality degradation — smart (green, 0–40%), dumb (yellow,
  41–60%), danger (orange, 61–80%), near-compaction (red, 80%+).
- **Quota gauges:** one vertical cell each (green under 50%, yellow to 79%, red
  from 80%) for the 5-hour (`5h`) and weekly (`wk`) quotas, then one per
  scoped model, labelled with a short name (`Fab`, `Op`, `Son`, `Hk`). Extra usage appears as `$used/$limit` (hidden at $0, red
  past 80% of the limit).
- **Context gauge and compaction warning:** `ctx` is `total_input_tokens` as a
  share of the full `context_window_size`, not Claude Code's `used_percentage`,
  which is measured against the auto-compact window (400k on a 1M model). The
  gauge turns red with a yellow `⚠️` from 350k tokens, 50k before that
  compaction.
- **ChatGPT usage (`-codex`):** `GET https://chatgpt.com/backend-api/wham/usage`
  with the login in `~/.codex/auth.json` (or `$CODEX_HOME`), the source Codex's
  `/status` reads. Not a public API. Cached in `/tmp/cc-limitline/codex-usage.json`
  (5 minutes on success, 1 minute on failure). Each window the plan reports
  becomes a gauge after `gpt`, labelled by length (`5h`, `wk`, `mo`); the
  group is hidden without a paid plan. The login is never refreshed here, so an
  expired one hides the group until Codex runs again.
- **Session cost:** `$X.XX` from stdin's `cost.total_cost_usd`. Real spend for
  API-key users; an estimate against public API rates for everyone else.
- **Debug mode:** `-debug` writes to `/tmp/cc-limitline/debug.log`.

Set `CLAUDE_CONFIG_DIR` to use a non-default `.claude` folder.

## Development

Uses [Pocket](https://github.com/fredrikaverpil/pocket), a Makefile-like task
runner. `./pok` runs formatting, linting, and tests; it downloads a pinned Go
toolchain if the system has none.

```bash
./pok           # format, lint, test, vulncheck
./pok go-test   # tests only
```

### Capture and render

The status line can be exercised fully offline:

1. **Capture** (needs credentials + network): run Claude Code with
   `cc-limitline -debug` at least once, then `./pok capture`. This reads your
   credentials, calls the usage API, and writes the responses to
   `testdata/` directories under `internal/`.
2. **Render** (no credentials, no network): `./pok render` renders the status
   line from those captured files. Target one payload with
   `./pok render -json internal/stdin/testdata/stdin_max_fable.json`.

### Schema guards

Each API this talks to has a `Test*Schema` test that decodes the captured
testdata with `DisallowUnknownFields`. When Anthropic changes a payload, that
test fails loudly instead of the status line silently rendering nothing — which
is exactly the failure mode that motivated this fork. If one fails, update the
matching struct and re-run `./pok capture`.

The legacy `seven_day_*` fields are mapped only in the test-only `usageResponse`
struct, to keep the guard passing against the live payload. Production code does
not read them.

## Credits

A fork of [fredrikaverpil/claudeline](https://github.com/fredrikaverpil/claudeline),
which is MIT licensed and does most of the hard work here. This fork rewrites the
usage schema onto the `limits[]` array and drops the upstream update checker.

Itself inspired by [claude-hud](https://github.com/jarrodwatts/claude-hud).

Developed with the help of [Claude Code](https://claude.com/claude-code).

### The usage endpoint

The quota bars call `GET https://api.anthropic.com/api/oauth/usage` with an
`Anthropic-Beta: oauth-2025-04-20` header. This endpoint is **undocumented** and
not part of Anthropic's public API. It was reverse-engineered from Claude Code's
own OAuth flow and is used by several third-party projects, including
[JetBrains' ClaudeQuotaService](https://github.com/JetBrains/intellij-community/blob/master/plugins/agent-workbench/sessions/src/claude/ClaudeQuotaService.kt)
and [claude-hud](https://github.com/jarrodwatts/claude-hud/blob/main/src/usage-api.ts).
It can change or break without notice — as it already did, which is why this fork
exists.

## License

MIT. See [LICENSE](LICENSE).
