# Commandem project contract (SPEC)

The authoritative format every project follows to be coordinated by
commandem. If something here disagrees with code, the code is the bug.

Versioned with the spec: **contract v3** (v3 adds `[[environment]]`; v2
added `run_command`; v1 manifests remain valid — both are optional).

## 1. How a project joins commandem

A project declares itself with a **`commandem.toml` manifest committed at
its root**. This file is the authoritative self-description — it travels
with the code, is versioned with it, and is what "adopting the commandem
format" means concretely.

```
cd ~/code/my-project
commandem init                 # scaffolds ./commandem.toml
$EDITOR commandem.toml         # uncomment a mode, fill required fields
commandem add .                # validates + registers; re-run to re-sync
```

The central registry (`~/Library/Application Support/polaris/projects/`)
is a **materialized index**, not the source of truth: `commandem add`
copies the validated manifest there under a `<slug>.toml`. Editing the
in-repo `commandem.toml` and re-running `commandem add .` re-syncs. (Beacon's
old TOMLs bootstrap-import via `commandem migrate`.)

## 2. `commandem.toml` schema

| field | type | required | meaning |
|---|---|---|---|
| `name` | string | **yes** | Display name; also the registry slug source. |
| `manifest_schema` | integer | no (absent means 1) | Layout version of this file. A commandem that understands only an older version reads the file but refuses to rewrite it (roadmap, manifest fields, health seed). Written as `1` by `commandem init`. |
| `working_dir` | string | no (defaults to the manifest's dir) | Absolute path the project runs in. |
| `icon_emoji` | string | no | Menubar/display glyph. |
| `check_command` | string | mode A | Shell command run on an interval (periodic mode). |
| `check_interval_minutes` | int | no (default 15) | Periodic cadence. |
| `process_pattern` | string | mode B | `pgrep -f` pattern identifying the long-running job. |
| `log_glob` | string | no | Glob (relative to `working_dir`) for the job's logs. |
| `completion_marker` | string | no | Substring in the latest log meaning "finished". |
| `progress_regex` | string | no | Regex with **exactly one capture group** around the progress count. |
| `progress_total` | int | no | Denominator for progress display. |
| `queue_file` | string | no | Path to a queued-runs file (informational today). |
| `run_command` | string | no (v2) | Shell command `commandem run` starts (detached, in `working_dir`). Enables process control without changing the project's mode. |
| `deploy_command` | string | no | Shell command `commandem deploy` runs to ship the project (in `working_dir`). Mutually exclusive with `[[environment]]` (see §2.1b) -- declare one or the other, never both. |
| `health_url` | string | no | Single endpoint `commandem monitor` GETs (up = any 2xx). Shorthand for one `[[check]]`. |
| `[[check]]` | array of tables | no | Synthetic monitoring checks (see §2.1). Multiple entries = multi-endpoint. Orthogonal to the mode. |
| `[[environment]]` | array of tables | no (v3) | Named deploy environments (staging/production/...), each with its own `deploy_command` and checks (see §2.1b). |
| `links_check_command` | string | no | Hook `commandem links` runs (in `working_dir`): exit 0 = clean, non-zero = broken links (output = the list). Commandem owns the schedule + reporting; the repo only exposes the hook. Orthogonal to the mode. |
| `[privacy]` | table | no | Project data classification and local sensitivity-scan policy (see §2.2). |
| `[memory]` | table | no | Cross-project recall visibility opt-out (see §2.3). |

### Mode is optional and exclusive

A project declares **at most one** mode:

- **Mode A — periodic** (`check_command` set): commandem's daemon runs the
  command every `check_interval_minutes`.
- **Mode B — long-running** (`process_pattern` set): commandem tracks the
  process via pgrep + log inspection.
- **Observe-only** (neither set): commandem still tracks the project via its
  other sources (git, gh PRs, claude sessions, VS Code focus) -- it just
  runs no checks and tracks no long-run. This is the "watch git/PRs until
  it declares itself" state, and the shape `commandem init` scaffolds, so the
  init -> add flow works without first hand-editing a mode in.

Declaring **both** modes is a validation error (`commandem add` rejects it):
the scheduler/longrun split must stay unambiguous. Declaring neither is
fine.

### 2.1 Synthetic checks (`[[check]]`)

Orthogonal to the mode: any project can declare HTTP checks that
`commandem monitor` runs and rolls up (a project is **down** if **any** of
its checks fails; the legacy `health_url`, if set, is one default check).

| field | type | default | meaning |
|---|---|---|---|
| `url` | string | **required** | Endpoint to GET (10s timeout, one redirect followed). |
| `expect_status` | int | any 2xx | Required exact status code. |
| `expect_body` | string | — | Substring the response body must contain. |
| `ssl_expiry_days` | int | off | Fail if the TLS cert expires within this many days. |
| `name` | string | — | Optional label shown in the per-check breakdown. |

```toml
[[check]]
url = "https://api.example.com/health"
expect_status = 200
expect_body = "\"ok\":true"
ssl_expiry_days = 14

[[check]]                       # multi-endpoint: just add more
url = "https://example.com/"
```

### 2.1b Named deploy environments (`[[environment]]`)

A project with exactly one deployment target (the common case) keeps the
top-level `deploy_command` + `health_url`/`[[check]]` from §2 and §2.1
unchanged -- `commandem deploy <project>` behaves exactly as it always has.

A project that ships to more than one target (staging + production, say)
declares one `[[environment]]` block per target instead. Declaring **both**
a top-level `deploy_command` **and** any `[[environment]]` block is a
validation error at `commandem add` time (ambiguous: which one wins?) --
migrate fully to `[[environment]]` or stay on the top-level field, never
both.

| field | type | required | meaning |
|---|---|---|---|
| `name` | string | **yes** | Unique (case-insensitive) within the project. May not contain `->` (reserved for `deploy --promote A->B`). |
| `deploy_command` | string | no | Shell command run to ship THIS environment. |
| `rollback_command` | string | no | Shell command `deploy --rollback` runs instead of re-deploying. Empty = fall back to re-running `deploy_command` against the previous successful commit. |
| `rollback_copy_files` | string array | no | Project-relative files (e.g. `.env.production`) copied into the throwaway rollback worktree before `deploy_command` runs there. A missing file refuses the rollback before anything runs. |
| `promote_window` | string | no | How long a successful deploy here stays eligible to promote FROM (a Go duration like `24h`). Empty inherits the machine-wide `promote_window_default` preference, else a built-in 24h. |
| `health_url` | string | no | This environment's single check endpoint. Shorthand for one `[[environment.check]]`. |
| `[[environment.check]]` | array of tables | no | This environment's synthetic checks -- same shape as `[[check]]` (§2.1), scoped to this environment instead of the project. |
| `url` | string | no | The environment's own live URL, for display only (e.g. in a deploy/promote confirmation). Independent of `health_url`. |

```toml
[[environment]]
name = "staging"
deploy_command = "./scripts/deploy-staging.sh"
url = "https://staging.example.com"

  [[environment.check]]
  url = "https://staging.example.com/health"
  expect_status = 200

[[environment]]
name = "production"
deploy_command = "./scripts/deploy-prod.sh"
rollback_command = "./scripts/rollback-prod.sh"
rollback_copy_files = [".env.production"]
promote_window = "48h"
url = "https://example.com"

  [[environment.check]]
  url = "https://example.com/health"
  expect_status = 200
```

Once any `[[environment]]` block exists, `commandem deploy <project>`
**requires** `--env <name>`; a bare `deploy` refuses and lists the declared
names (there is no implicit "default" environment once any are declared).
`commandem deploy <project> --promote staging->production` ships the EXACT
commit already validated on staging to production -- see `commandem deploy
-h` and CLAUDE.md's verb index for the full gate (receipt age, staging
checks passing, HEAD match).

### 2.2 Privacy policy (`[privacy]`)

Privacy policy is committed project metadata; it contains no sensitive values.
`commandem privacy scan <project>` evaluates it locally and emits finding kinds
and locations without matched content. `privacy evaluate` additionally checks a
named provider Profile, but does not launch one.

| field | type | default | meaning |
|---|---|---|---|
| `classification` | string | `internal` | `public`, `internal`, `confidential`, or `restricted`. |
| `minimum_posture` | string | derived | Optional override: `unknown`, `attested_no_training`, `verified_no_training`, or `local`. |
| `restricted_paths` | string array | empty | Project-relative files/globs whose inclusion elevates the context to restricted. |
| `categories` | string array | empty | Declared categories such as `customer_data`, `health`, or `financial`. |
| `sensitive_patterns` | string array | empty | Operator regexes evaluated locally; patterns and matches are not included in findings. |

Classification defaults require an attested no-training Profile for
`confidential`, and verified no-training (or local) for `restricted`.

Provider execution is mediated by the same no-egress decision at the agents
and model-query spawn seams. Interactive chat may satisfy a reviewable
`require_ack` result from the Mac app (a `privacy_ack` answer bound to the
refused text) or, at a terminal, with `--privacy-ack` for one refused request;
unattended, scheduled, mobile, web, shared-session and remote work cannot
manufacture an acknowledgement and therefore blocks. A
hard block and all credential-like findings remain non-overridable. Refusal
messages contain classification, provider, Profile name, and reason, but never
the prompt or matched value. Provider-native clients are evaluated as opaque
workspace readers; a configured restricted path therefore applies before
process creation even when the typed prompt does not mention that path.

### 2.3 Cross-project memory visibility (`[memory]`)

Commandem's cross-project memory (`commandem remember`/`commandem recall`,
`autopilot --seed`, the MCP `commandem_recall` tool) is fleet-wide by
default: a lesson recorded for one project is retrievable from any other.
`[memory]` controls whether THIS project's own lessons may be recalled by
OTHER projects -- it never hides a project's lessons from itself.

| field | type | default | meaning |
|---|---|---|---|
| `share` | bool | derived | Explicit `true`/`false` always wins. Unset defaults to `false` when `[privacy].classification` is `confidential` or `restricted` (a privacy-sensitive project opts out without a second knob), and `true` otherwise. |

```toml
[memory]
share = false   # this project's lessons are never recalled by OTHER projects
```

This is a VISIBILITY opt-out, orthogonal to the recall SCOPE a caller
requests (the global `recall_scope` setting, `recall --scope`, or an agent
definition's declared `--projects`): a project always sees its own lessons
when it recalls, and a scope that would otherwise include another project's
lessons still excludes one that opted out.

### 2.4 Incognito chat (`--incognito`)

`commandem chat --incognito <project>` starts a fresh Claude session with
provider session persistence disabled. Resume/fork and sidecar sessions are
refused; Commandem does not write last-session, handoff, Mission-anchor,
re-seed, or refusal-content records; attachments live under a 0700 session
root. End & Purge removes and verifies that root. A 0600 content-free tombstone
lets the next Commandem process remove an abandoned root after a crash. Codex,
Gemini, Local, Antigravity, and Goose chat adapters currently report Incognito
as unsupported because they lack a verified ephemeral conversation mechanism;
they never silently fall back to normal retention. Incognito does not erase
repository changes, external effects, user-redirected output, or content
already sent to a provider.

## 3. Check output contract (mode A)

`check_command` MUST:

- Print to stdout a JSON array: `[{"name": string, "ok": bool, "msg": string}, ...]`
- Exit `0` iff **every** element has `"ok": true`; non-zero otherwise.

```json
[{"name":"go_build","ok":true,"msg":""},
 {"name":"go_test","ok":false,"msg":"FAIL: TestFoo"}]
```

**Fallback:** if stdout is not a JSON array, commandem synthesizes a single
result `{"name":"(stdout)","ok":<exit==0>,"msg":<trimmed output>}`. So a
check that just exits 0/1 still works — it just won't have per-check
granularity. `msg` is truncated to 400 chars in fallback.

`scripts/commandem_check.sh` in this repo is the reference implementation.

## 4. Long-running conventions (mode B)

- `log_glob` is resolved relative to `working_dir`; the **most recently
  modified** match is "the current log".
- `completion_marker` is matched against the **last 64KB** of that log
  (tail-only, so a 100MB log stays cheap to scan).
- `progress_regex` must have one capture group; the **last** match's
  group is parsed as the progress integer.
- A live process (pgrep hit) → `active`; a completed run with no live
  process → `attention` (awaiting your review).

## 5. Consumption surfaces (read side)

Anything consuming commandem uses one of:

- `commandem status --json` — `{"sources": {...}}` envelope, merged per
  project, augmentations nested (`git`, `gh`, `claude`).
- `commandem stream` — long-lived NDJSON: `hello` → `snapshot` →
  `attention_enter` / `attention_leave` / `error`. Schema-versioned in
  the `hello` event.

These are stable contracts; breaking them is a major version bump.

## 6. Process control (v2, phase 15a)

Opt-in via `run_command`. These are **explicit verbs only** — never
triggered by the daemon, status, or stream:

- `commandem run <project>` — starts `run_command` detached in
  `working_dir`, in its own process group (survives the CLI exiting).
  Output appended to `~/Library/Logs/polaris-run-<slug>.log`.
- `commandem stop <project>` — `SIGTERM`s processes matching the
  project's `process_pattern` (the same pattern longrun uses for
  liveness). No `process_pattern` → nothing to stop.

Mode is unchanged by `run_command`: a long-running project still
declares `process_pattern`; `run_command` just gives commandem the verb
to start it.

## 7. What's NOT in the contract (deliberately)

- Agent orchestration (roadmap 15b) ships **dry-run-first** and is
  outside the project contract (it needs no manifest fields): `commandem
  ask <project> "<task>"` runs a headless `claude` agent in
  `--mode plan` (read-only — proposes, changes nothing), stores the
  plan, and `commandem approve <project>` executes it with write
  permission. `commandem ask --mode acceptEdits|dontAsk|bypassPermissions`
  is the explicit opt-in "approve in advance" / full-auto path (no
  approve step). No new dependency — drives the `claude` CLI already
  on PATH; `--max-budget-usd` is passed as a hard backstop. A
  non-overridable risky-op denylist (`--disallowedTools`) applies in
  every mode: an agent can do anything locally reversible but can
  never `git push`/`reset`/`rebase`/`filter-repo`/`remote`/`tag` —
  you review its commits and push yourself. A `planned` task surfaces
  in the attention bucket until approved.
- The desktop window shell and `commandem chat` live proxy (roadmap 16)
  are likewise outside the project contract — no manifest fields.
  `commandem chat <project>` proxies a live `claude` stream-json session
  (stdin: `{"text":"..."}` user turns; stdout: `ChatEvent` NDJSON,
  schema-versioned in `hello` like `commandem stream`). It runs behind
  the *same* floor as agent orchestration above: the non-overridable
  `--disallowedTools` denylist in every mode, the `--max-budget-usd`
  backstop, and the single-flight quota lock (a live chat cannot run
  concurrently with `ask`/`approve`/another chat). `--resume <id>`
  continues a prior session. These NDJSON I/O surfaces are stable
  contracts (the Swift window is a pure renderer); breaking them is a
  major version bump, same as `status --json` / `stream`.
- `commandem config` and `commandem stats` (roadmap 16 follow-ons) are
  read-only inspectors, also outside the project contract (no
  manifest fields): `config` lists/prints a project's Claude
  config/instruction files (CLAUDE.md, `.claude/settings*`,
  `.mcp.json`, commandem.toml) — project-scoped, never the user's
  global `~/.claude`; `stats` aggregates Claude usage (your vs agent
  messages, tokens) + cheap git facts. `--json` shapes back the
  window's Config/Stats tabs (stable contracts, same bump rule).
  `commandem remove` deletes only the materialized registry entry; the
  in-repo commandem.toml (the source of truth, §1) is never touched.
- Notion / external sinks are downstream of `status --json`, never a
  source — the local-first stance is contractual. `commandem sync notion`
  (phase 12, shipped) is **strictly one-way**: it upserts one page per
  unmuted project and the only read it performs against Notion is a
  by-Name lookup for upsert idempotency — Notion data is never mapped
  back into commandem state. Config: `POLARIS_NOTION_TOKEN` +
  `POLARIS_NOTION_DB` (or `notion.toml` in the support dir). The
  target database must have these properties: **Name** (title),
  **State** (select), **Action** (rich_text), **WorkingDir**
  (rich_text), **Updated** (date). `--dry-run` previews without a
  token or any API call. No SDK dependency (stdlib `net/http`).
