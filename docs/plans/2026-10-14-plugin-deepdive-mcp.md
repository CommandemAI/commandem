# MCP servers + plugin galleries: implementation deep-dive for Commandem

Research only. Nothing installed, no server run, no sign-in performed. Read-only
clones under `/tmp/mcpsrv/` (playwright-mcp, chrome-devtools-mcp, context7,
github-mcp-server, mcp-servers [official reference, archived Slack server],
mcp-registry, sentry-mcp, slack-mcp, supabase-mcp) and the pre-existing
`/tmp/paseo-src` clone (v0.11.2). Builds on, and deliberately does not repeat,
the demand-signal survey already in `docs/plans/2026-10-14-plugin-demand.md`
and the architecture comparison in `docs/paseo-analysis-2026-10-13.md` +
`docs/plans/2026-10-14-paseo-superiority.md`. This document goes one layer
deeper: the actual transport/auth/tool/safety mechanics needed to write real
`mcpCatalogEntry` Go struct literals and real plugin-API comparisons, not just
"people install this a lot."

Commandem code read directly as part of this research (not secondhand):
`cmd/commandem/mcpcatalog.go` (the `mcpCatalogEntry` struct + the 6 existing
presets), `cmd/commandem/mcpattach.go` (`mcpSpecFor`, `ensureMCPServer`, the
`mcp add <project> <preset>` dispatch), `cmd/commandem/mcpplugins.go` (the
plugin->MCP bridge), `docs/plugin-security.md`, `internal/triggers/triggers.go`
(the closed `Action` enum + threshold-event precedent), `internal/webshot/
webshot.go` (confirmed: pixel-screenshot-only, no a11y/console capture today),
`cmd/commandem/analyze.go`, `internal/recipe/recipe.go` (the TOML/YAML
frontmatter facet mechanism: `tags`/`stack`/`level`).

---

## Part 1: MCP servers

### 1. microsoft/playwright-mcp

- **Transport**: stdio by default; also SSE/HTTP (`--port`), a Docker image
  (headless Chromium only), and `--extension`/`--cdp-endpoint` to attach to an
  already-running browser. Source: `/tmp/mcpsrv/playwright-mcp/README.md`.
- **Install**: `{"command":"npx","args":["@playwright/mcp@latest"]}`. Node 18+.
- **Auth**: none — drives a local/managed browser, not a cloud API. Login
  state lives in a per-workspace persistent profile or `--isolated` in-memory.
- **Scopes / read-only**: no single flag, but every tool carries a per-tool
  `Read-only: true/false` flag in the generated reference, and whole
  capability groups are opt-in via `--caps <vision,pdf,devtools,testing,...>`
  (only `core` ships by default). `--allow-unrestricted-file-access` is off
  by default (file access confined to workspace roots; `file://` nav blocked).
  `--allowed-hosts`/`--allowed-origins`/`--blocked-origins` exist but the
  README explicitly disclaims them as *not* a security boundary.
- **Notable tools** (76 total, verified from the generated reference):
  `browser_snapshot` (the accessibility-tree dump, read-only), `browser_click`/
  `_type`/`_navigate`/`_hover`/`_drag`/`_fill_form`/`_file_upload`/
  `_handle_dialog`/`_wait_for` (core, mutating), `browser_take_screenshot`/
  `browser_console_messages`/`browser_network_request(s)` (read-only),
  `browser_evaluate` and **`browser_run_code_unsafe`** (arbitrary JS in the
  Playwright server process — the README calls this literally
  "RCE-equivalent"), storage/cookie get-set-list-delete-clear tool families,
  tracing/video/PDF tools (`--caps=devtools`/`pdf`), coordinate-based mouse
  tools (`--caps=vision`), and test-assertion tools (`--caps=testing`).
- **Safety risks**: README states plainly, "Playwright MCP is not a security
  boundary." The structural risk for Commandem's use: `browser_navigate` to an
  attacker-controlled page, then `browser_snapshot`/`browser_evaluate` feeds
  that page's adversarial DOM/text straight into agent context — classic
  web-content prompt injection. `browser_run_code_unsafe` is an explicit,
  named RCE-equivalent tool a catalog description should call out.
- **Commandem preset**:
  ```go
  {
      Name: "playwright", Title: "Playwright (browser automation)",
      Description: "Drive and inspect a real browser via Playwright's accessibility tree (clicks, forms, navigation, screenshots, network).",
      Category: "dev", Remote: false,
      Command: []string{"npx", "@playwright/mcp@latest"},
      DocsURL: "https://github.com/microsoft/playwright-mcp",
  }
  ```
  `NeedsToken: false`, no `URL`.
- **Pattern worth borrowing**: accessibility-snapshot-first, not
  screenshot-first ("no vision models needed, operates purely on structured
  data"). Directly relevant to `analyze --against`, which today
  (`internal/webshot/webshot.go`, confirmed by direct read, 194 LOC) is a
  pixel-screenshot-only pipe to headless Chrome with **no** DOM/a11y capture
  and no console-log capture. See Mission 6 below.

### 2. ChromeDevTools/chrome-devtools-mcp

- **Transport**: stdio (default), or attach to a running Chrome via
  `--browserUrl`/`--wsEndpoint`.
- **Install**: `{"command":"npx","args":["-y","chrome-devtools-mcp@latest"]}`.
  A `--slim --headless` mode ships a minimal 3-tool footprint
  (`navigate`/`evaluate`/`screenshot`).
- **Auth**: none for the core server. Two disclosure-worthy side channels:
  performance tools optionally call Google's public CrUX API for field data
  (`--no-performance-crux` disables), and **Google collects opt-out usage
  telemetry by default** (`--no-usage-statistics` or
  `CHROME_DEVTOOLS_MCP_NO_USAGE_STATISTICS`/`CI` env var disables it) — worth
  naming in the catalog description since it's enabled-by-default telemetry
  to a third party.
- **Scopes / read-only**: no single read-only flag; a **category** system
  gates whole tool groups as boolean flags/env vars — `input`/`navigation`/
  `emulation`/`performance`/`network`/`debugging` on by default,
  `extensions`/`experimentalThirdParty`/`experimentalWebmcp`/`pwa` off by
  default (opt-in). `--no-javascript-evaluation` disables `evaluate_script`
  but is explicitly NOT a JS sandbox (page-owned scripts still run).
- **Notable tools** (55 total across 10 categories, verified from
  `docs/tool-reference.md`): Input (10: `click`/`fill`/`fill_form`/...),
  Navigation (6), Emulation (2), **Performance (3)**: `performance_start_trace`/
  `performance_stop_trace`/`performance_analyze_insight` (named insights like
  `LCPBreakdown`), Network (2), **Debugging (9)**: `evaluate_script`,
  `list_console_messages`, `get_css_styles`, **`lighthouse_audit`**
  (a11y/SEO/best-practices scores), `take_snapshot`, screencast; Memory (14:
  full heap-snapshot capture + 13 analysis tools); Extensions (5, opt-in);
  Third-party (2, opt-in, lets the *inspected page itself* register tools —
  a direct prompt-injection-to-tool-execution path, which is why it's off by
  default); WebMCP (2, opt-in); PWA (4).
- **Safety risks**: SECURITY.md is explicit — web content returned as-is is
  not sanitized, and output changes from page content are not treated as
  vulnerabilities ("make sure your client takes precautions against prompt
  injections"). The Third-party/WebMCP categories are the sharpest named risk
  (arbitrary page registers tools the agent then calls).
- **Commandem preset**:
  ```go
  {
      Name: "chrome-devtools", Title: "Chrome DevTools (perf + debugging)",
      Description: "Control a live Chrome: performance traces/Core Web Vitals, network/console inspection, Lighthouse audits, screenshots.",
      Category: "dev", Remote: false,
      Command: []string{"npx", "-y", "chrome-devtools-mcp@latest"},
      DocsURL: "https://github.com/ChromeDevTools/chrome-devtools-mcp",
  }
  ```
  `NeedsToken: false`. A slim variant (`chrome-devtools-slim`) is a one-line
  `Command` change.
- **Patterns worth borrowing**:
  1. `performance_start_trace`/`_stop_trace`/`_analyze_insight` +
     `lighthouse_audit` is a ready-made Core-Web-Vitals/Lighthouse pipeline —
     the project's own docs recommend building a "browser subagent" on top of
     it rather than reimplementing trace capture (route-never-rebuild, in the
     literal words of the upstream maintainers).
  2. `docs/design-principles.md`'s "Reference over Value" rule — heavy assets
     (screenshots/traces/video) return a file path or resource URI, never the
     raw stream — matches and validates Commandem's own existing discipline
     (FilesPane's `previewDisplayCap`, the diff pane's byte caps); worth
     citing in doctrine, not a build item.
  3. The category-flag model (coarse, declarative, off-by-default for
     anything with wider blast radius) is a simpler sibling of GitHub's
     toolset system (#4 below) — a reusable shape if Commandem's catalog ever
     wants a `Toolsets []string` field.

### 3. upstash/context7 (already in Commandem's catalog — going deeper)

- **Transport**: both. Remote (recommended): `https://mcp.context7.com/mcp`
  with `Authorization: Bearer <key>`. stdio: `npx -y @upstash/context7-mcp
  [--api-key KEY]`. A third, newer, non-MCP path (`npx ctx7 setup`) installs a
  CLI+Skill instead of registering an MCP server at all.
- **Auth**: `CONTEXT7_API_KEY`/`--api-key`/`Authorization: Bearer`, but
  **confirmed not required** — works unauthenticated at IP-based rate limits
  (confirmed in three places in the repo: `packages/pi/README.md`,
  `skills/find-docs/SKILL.md`, `skills/context7-cli/references/docs.md`). A
  free key (context7.com/dashboard) raises the limit and unlocks private-repo
  indexing.
- **Key finding — NOT self-hostable**: the repo's own disclaimer states "the
  API backend, parsing engine, and crawling engine are private and not part
  of this repository." Running the stdio package locally only self-hosts the
  thin protocol adapter; every call still leaves the machine to
  `context7.com/api`. There is no offline/local-index mode. This is the one
  server among the four in Part 1 that is structurally vendor-hosted-only
  (Playwright, Chrome DevTools, and GitHub-local are all fully self-runnable).
- **Tool names — a drift correction**: current tools (v4.4.1, verified in
  `packages/mcp/src/index.ts`) are `resolve-library-id` and **`query-docs`**.
  Older blog posts and some cached docs cite `get-library-docs`, which no
  longer exists — the same "external contract, re-verify on upgrade"
  discipline Commandem already applies to Claude/Codex/Gemini CLI stream
  formats applies here too.
- **Safety**: lowest-risk of the four (read-only docs fetch). The real
  caveat: library-docs entries are community-contributed; the README itself
  disclaims accuracy/security guarantees — a compromised or malicious entry
  could feed misleading or injected "official docs" into context.
- **Catalog gap found**: `NeedsToken` is a binary field; Context7 is
  "optional but beneficial," a tier the struct doesn't represent today. The
  terse catalog printer (`cmdMCPCatalog` in `mcpcatalog.go`) only shows
  `TokenHint` when `NeedsToken` is true, so today's entry's rate-limit upgrade
  path isn't surfaced to a CLI user at all (only via `--json`). See Mission 1.
- **Pattern worth borrowing**: the two-step resolve-then-retrieve model
  (free-text name -> stable `/org/project[/version]` ID -> `query-docs(id,
  query, language)`) separates "which corpus" from "what in it," and is
  explicitly version-scoped. `commandem context` (code RAG) is single-corpus,
  unversioned, per-project — a capability gap worth naming if `context` ever
  needs to answer "docs for the exact version pinned in go.mod," not
  necessarily worth building today.

### 4. github/github-mcp-server (already in Commandem's catalog — going deeper)

- **Transport**: both, explicitly positioned as remote-first/local-fallback.
  Remote: `https://api.githubcopilot.com/mcp/`. Local: stdio via Docker
  (`ghcr.io/github/github-mcp-server`) or a Go binary (`github-mcp-server
  stdio`).
- **Auth — three mechanisms, PAT takes precedence over OAuth when both are
  set**: (1) OAuth, browser-based, local server keeps the token **in memory
  only, never on disk**; (2) `GITHUB_PERSONAL_ACCESS_TOKEN` env var (min
  scopes: `repo`, `read:packages`, `read:org`); (3) GitHub App installation
  auth (`GITHUB_APP_ID`/`_INSTALLATION_ID`/`_PRIVATE_KEY_PATH`, stdio-only,
  no browser needed, mints short-lived installation tokens — docs explicitly
  warn the private key can mint tokens for everything the installation can
  touch).
- **Toolsets + read-only — the deepest permission model of any server
  researched**: `--toolsets`/`GITHUB_TOOLSETS` picks an allow-list (default
  unset = `context,repos,issues,pull_requests,users`; `all` = everything).
  Remote mirrors this via **URL path, not just headers**:
  `https://api.githubcopilot.com/mcp/x/{toolset}`. **Read-only is a one-line
  URL/flag change, not a separate server config**: local `--read-only`/
  `GITHUB_READ_ONLY=1`, remote **append `/readonly` to any toolset URL** —
  e.g. `https://api.githubcopilot.com/mcp/readonly` (default toolset,
  read-only) or `.../x/all/readonly` (everything, read-only). Read-only mode
  **takes priority over an explicit `--tools` request** — a write tool is
  skipped even if named explicitly, a clean "deny beats allow" precedent that
  independently validates Commandem's own `RiskyToolDenylist` design.
  Available toolsets: `context, actions, code_quality, code_security,
  copilot, dependabot, discussions, gists, git, governance, issues, labels,
  notifications, orgs, projects, pull_requests, repos, secret_protection,
  security_advisories, stargazers, users` (+ remote-only `copilot_spaces`,
  `github_support_docs_search`).
- **Lockdown mode** (`--lockdown-mode`, remote `X-MCP-Lockdown`): a *content
  filter*, not an access boundary — filters content authored by users without
  push access, to reduce prompt-injection risk from untrusted issue/PR/comment
  text. Docs are explicit that it's best-effort, non-authoritative, and the
  underlying credential's read/write scope is unchanged.
- **Safety risks**: write-capable tools (`delete_repository`, `delete_file`,
  `merge_pull_request`, `push_files`) are real, hard-to-undo mutations gated
  only by token scope — no per-tool confirmation inside the server itself.
  Separately, any `issue_read`/`pull_request_read`/discussion-comment tool
  reads untrusted-author content straight into agent context (Lockdown mode's
  target, honestly disclaimed as best-effort).
- **Commandem preset — a read-only variant is free**:
  ```go
  {
      Name: "github-readonly", Title: "GitHub (read-only)",
      Description: "Read-only GitHub: repos, issues, PRs, actions, code search -- no write/mutate tools exposed.",
      Category: "dev", Remote: true,
      URL: "https://api.githubcopilot.com/mcp/readonly",
      NeedsToken: true,
      TokenHint: "A GitHub token: `gh auth token` or a fine-grained PAT.",
      DocsURL: "https://github.com/github/github-mcp-server/blob/main/README.md#read-only-mode",
  }
  ```
  Zero new code: same `mcpCatalogEntry` shape as the existing `github` entry,
  just a different `URL`.
- **Pattern worth borrowing**: toolset-and-readonly-as-URL-suffix, not as a
  separate server config, is the reference design if Commandem's catalog ever
  wants a general "variants of one server" concept — `mcpCatalogEntry`
  already has the right shape (`Remote bool` + `URL string`) to mirror this
  with zero new fields, one entry per variant.

### 5. Supabase MCP

- **Transport**: both. Remote (OAuth 2.1): `https://mcp.supabase.com/mcp`.
  stdio: `@supabase/mcp-server-supabase` (npx), which itself also has an
  `--http`/`--port` self-serve mode.
- **Auth**: remote = OAuth 2.1 browser flow, token held by the client. stdio
  = a Supabase **Personal Access Token** via `--access-token=` CLI flag
  (confirmed in `src/cli.ts`'s `parseArgs` — no documented env-var alias).
- **Scopes / read-only**: a real `--read-only` boolean flag (mirrored as
  `?read_only=true` on the remote URL) — confirmed threaded through
  `database-operation-tools.ts`'s SQL execution call. Also `--features=` to
  select feature groups: `docs, account, database, debugging, development,
  functions, branching, storage`.
- **Notable tools** (grouped, from `src/tools/*.ts`): account (`list_projects`,
  `create_project`, `pause_project`), database (`list_tables`, `execute_sql`,
  `apply_migration`), branching (`create_branch`, `merge_branch`,
  `rebase_branch`), debugging (`get_logs`, `get_advisors`), development
  (`generate_typescript_types`), edge functions (`deploy_edge_function`),
  storage (`list_storage_buckets`).
- **Safety risks**: `execute_sql`/`apply_migration` run **arbitrary SQL/DDL**
  against a real project — the headline risk. `get_advisors`/`get_logs` can
  surface sensitive query/error payloads. `--read-only` is the mitigating
  lever a Commandem default should use.
- **Commandem preset** (remote default, read-only):
  ```go
  {
      Name: "supabase", Title: "Supabase",
      Description: "Supabase database, auth, storage, and edge functions (read-only by default).",
      Category: "database", Remote: true,
      URL: "https://mcp.supabase.com/mcp?read_only=true",
      NeedsToken: true, // OAuth, client-handled; no static token to paste
      TokenHint: "First connection opens a browser OAuth prompt. For project-scoped/local use, create a Personal Access Token at supabase.com/dashboard/account/tokens.",
      DocsURL: "https://supabase.com/docs/guides/getting-started/mcp",
  }
  ```
  A self-hosted/stdio variant needs `Remote: false`, `Command:
  []string{"npx","-y","@supabase/mcp-server-supabase@latest","--read-only",
  "--access-token=<token>"}` — **blocked today**: `mcpSpecFor` builds stdio
  specs from `Command`/`args` only; there's no mechanism to splice a
  user-supplied token into a stdio arg/env at `mcp add` time without baking
  the secret into the catalog's static `Command` slice. See Mission 2.

### 6. Sentry MCP

- **Transport**: remote HTTP (Cloudflare Workers) at `https://mcp.sentry.dev/mcp`
  is primary ("for Sentry SaaS there is nothing to install"); stdio exists but
  the README calls it "still a work in progress."
- **Auth**: remote supports full MCP OAuth, **or** a direct upstream API
  token via a custom header `Authorization: Sentry-Bearer <token>`
  (deliberately distinct from `Bearer`, reserved for MCP-OAuth; the worker
  never stores/refreshes this token). stdio: `--access-token=`/
  `SENTRY_ACCESS_TOKEN`. Required User Auth Token scopes for stdio (verbatim
  from README): `org:read, project:read, project:write, team:read,
  team:write, event:write`.
- **Scopes / read-only**: no blanket flag; tools group into "skills"
  (`inspect`, `seer`, `project-management`, search) selectable via
  `--skills=`/`?skills=` or excluded via `--disable-skills=`. `seer` (AI
  root-cause analysis) auto-excluded for self-hosted unless re-enabled.
- **Notable tools** (~70 total, representative): `find_issues`,
  `get_issue_details`, `get_event_stacktrace`, `get_trace_details`,
  `search_events`/`search_errors`/`search_traces`, `create_alert_rule`,
  `analyze_issue_with_seer`, plus a meta-tool pair
  `search_sentry_tools`/`execute_sentry_tool` wrapping the whole catalog.
- **Safety risks**: stack traces/breadcrumbs/replays can carry **PII**
  straight into agent context. `*:write` scopes let a compromised token
  mutate alerting rules/monitors/team membership, not just read errors.
  `analyze_issue_with_seer` sends issue data to Sentry's own AI backend.
- **Commandem preset**:
  ```go
  {
      Name: "sentry", Title: "Sentry",
      Description: "Sentry error tracking: inspect issues, traces, and releases.",
      Category: "monitoring", Remote: true,
      URL: "https://mcp.sentry.dev/mcp",
      NeedsToken: true,
      TokenHint: "Create a User Auth Token at sentry.io/settings/account/api/auth-tokens/ with org:read, project:read, team:read (add *:write only to let the agent mutate Sentry state); pass as header Authorization: Sentry-Bearer <token>.",
      DocsURL: "https://mcp.sentry.dev",
  }
  ```
  Note: Sentry's auth header is **not** the standard `Bearer` scheme
  `mcpHeadersFromFlags`/`--bearer` assumes — confirm `--bearer` lets a caller
  set an arbitrary header name/value pair, not just literally `Authorization:
  Bearer`, or this preset's `--bearer` usage silently produces the wrong
  header.

### 7. Linear MCP

- **Verdict**: Linear ships a genuine **first-party remote MCP server** —
  not a community wrapper. This directly answers Commandem's open question.
- **Transport**: remote Streamable HTTP, `https://mcp.linear.app/mcp` (SSE
  fallback at `/sse` for legacy clients). No stdio/local option.
- **Auth**: OAuth 2.1 with dynamic client registration (browser flow on first
  connect); a direct bearer/API-key path is also documented for non-interactive
  setups. Enterprise workspaces can gate via Okta SAML.
- **Scopes / read-only — the clean answer for Commandem's "agent reads AND
  writes live" requirement**: a dedicated read-only endpoint,
  `https://mcp.linear.app/mcp/readonly`. Default the preset there; offer the
  full `/mcp` URL as an explicit write-enabled opt-in (mirrors Supabase's
  `read_only=true` pattern).
- **Notable tools** (corroborated across three secondary sources, not
  Linear's raw API reference — re-verify exact spelling once wired up):
  `list_issues`, `get_issue`, `create_issue`, `update_issue`,
  `list_my_issues`, `list_projects`, `create_project`, `list_teams`,
  `list_comments`, `create_comment`, `list_issue_statuses`,
  `search_documentation`.
- **Safety risks**: issue/comment/document bodies are user-authored free text
  — a prompt-injection vector once read into agent context. `create_issue`/
  `update_issue`/`create_comment` write live, visible-to-the-team artifacts —
  worth a confirm-before-write posture at Commandem's dispatch layer, since
  Linear's own scope won't prevent a misfired call.
- **Commandem preset**:
  ```go
  {
      Name: "linear", Title: "Linear",
      Description: "Linear issues, projects, and comments -- read and write live during chat.",
      Category: "project-management", Remote: true,
      URL: "https://mcp.linear.app/mcp/readonly", // write preset: "https://mcp.linear.app/mcp"
      NeedsToken: true, // OAuth, client-handled
      TokenHint: "First connection opens a browser OAuth prompt against your Linear workspace.",
      DocsURL: "https://linear.app/docs/mcp",
  }
  ```
  Distinct from and complementary to the existing one-way `commandem sync
  linear` (status push OUT only) — this preset is bidirectional and live
  during chat, which is the actual gap the already-staged Mission names.

### 8. GitLab MCP

- **Verdict**: GitLab has an official, first-party, **generally available**
  MCP server ("changed from beta to GA in GitLab 19.5"). Ignore community
  wrappers and the older `glab mcp serve` stdio form — GitLab's current docs
  describe only the native HTTP endpoint below.
- **Transport**: HTTP, **directly on the GitLab instance itself** —
  `https://<host>/api/v4/mcp` (a `mcp-remote` Node proxy exists for
  stdio-only clients, but HTTP-direct is recommended). This is the one
  server in this research where **the URL is per-instance, not fixed** —
  `gitlab.com` or any self-managed host.
- **Auth**: OAuth 2.0 with Dynamic Client Registration (token must carry the
  `mcp` scope), OR a **fine-grained personal access token** with the "MCP
  tool" resource + Execute permission explicitly granted. **Important
  gotcha**: legacy classic PATs, project tokens, and group tokens are
  explicitly rejected with 403 — this is not a generic `GITLAB_TOKEN`
  drop-in.
- **Scopes / read-only**: tools organize into toolsets (issues, merge_requests,
  pipelines, code_security) but there's **no blanket read-only flag** —
  scoping is per-token-permission only (mint a token with only read-capable
  fine-grained permissions for a "read-only" posture).
- **Notable tools** (grouped): repo (`get_project`, `add_commit`,
  `fork_repository`), work items (`save_work_item`, `list_work_items`), merge
  requests (`save_merge_request`, `save_merge_request_review`,
  `accept_merge_request`, `get_merge_request_diffs`), CI/CD (`get_pipeline`,
  `save_pipeline`, `get_job`), **GitLab Duo Agent Platform**
  (`start_duo_session`, `send_duo_session_input` — GitLab's own agentic runs,
  reachable through this MCP server), security (Ultimate tier:
  `list_vulnerabilities`, `save_vulnerability`), search
  (`search`/`semantic_search`).
- **Safety risks**: `accept_merge_request` lets an agent merge code — the
  GitLab analogue of Commandem's careful posture around `git push`/GitHub PR
  actions; default a token scoped away from merge/write toolsets. Issue/MR/
  note text is again user-authored free text (prompt-injection vector).
  `start_duo_session` is a second orchestrator reachable through the preset —
  worth naming explicitly in the catalog description.
- **Commandem preset** (needs a new mechanism — the URL isn't static):
  ```go
  {
      Name: "gitlab", Title: "GitLab",
      Description: "GitLab issues, merge requests, and pipelines on your own GitLab instance.",
      Category: "dev", Remote: true,
      URL: "https://{{gitlab_host}}/api/v4/mcp", // needs per-project host substitution; default gitlab.com
      NeedsToken: true,
      TokenHint: "Create a fine-grained personal access token with the 'MCP tool' resource and Execute permission (Settings > Access Tokens). Legacy/classic PATs and project/group tokens are rejected (403).",
      DocsURL: "https://docs.gitlab.com/user/model_context_protocol/mcp_server/",
  }
  ```

### 9. Slack MCP

- **Verdict**: **no first-party Slack MCP server exists.** The MCP steering
  group's own reference implementation
  (`modelcontextprotocol/servers/src/slack`) is **archived** and its README
  states it is "now maintained by Zencoder" at
  `github.com/zencoderai/slack-mcp-server` — the credible successor, same
  license, direct continuation (not an arbitrary fork). The catalog
  description should say "community-maintained successor" explicitly.
- **Transport**: both stdio and Streamable HTTP.
- **Install**: `npm install -g @zencoderai/slack-mcp-server`, or
  `docker pull zencoderai/slack-mcp:latest`. (The old `npx -y
  @modelcontextprotocol/server-slack` is dead/archived — do not use.)
- **Auth**: `SLACK_BOT_TOKEN` (`xoxb-...`) + `SLACK_TEAM_ID` as env vars, from
  a Slack app created at api.slack.com/apps. Optional `SLACK_CHANNEL_IDS`
  (channel allowlist) and `AUTH_TOKEN` (a separate bearer gating the server's
  own HTTP transport).
- **Scopes / read-only**: no server-side flag; scoping is via the Slack app's
  own OAuth scopes at creation. Required: `channels:history, channels:read,
  chat:write, reactions:write, users:read, users.profile:read`. Omitting
  `chat:write`/`reactions:write` at the Slack-app level is the practical
  read-only posture, plus `SLACK_CHANNEL_IDS` to scope reachable channels.
- **Notable tools**: `slack_list_channels`, `slack_post_message`,
  `slack_reply_to_thread`, `slack_add_reaction`, `slack_get_channel_history`,
  `slack_get_thread_replies`, `slack_get_users`, `slack_get_user_profile`.
- **Safety risks**: channel history is user-authored free text from an
  entire workspace — a strong prompt-injection vector. `slack_post_message`
  posts as the bot into real channels visible to the whole team — a misfire
  is immediately visible and social. `users:read`/`users.profile:read` pull
  real names/emails into agent context.
- **Commandem preset** (needs the env-var mechanism, Mission 2):
  ```go
  {
      Name: "slack", Title: "Slack",
      Description: "Slack channels, messages, and users (community-maintained successor to Anthropic's archived reference server).",
      Category: "web", Remote: false,
      Command: []string{"npx", "-y", "@zencoderai/slack-mcp-server"},
      NeedsToken: true,
      TokenHint: "Create a Slack app at api.slack.com/apps, add scopes channels:history/channels:read/chat:write/reactions:write/users:read/users.profile:read, install to workspace, copy the Bot User OAuth Token (xoxb-...) as SLACK_BOT_TOKEN, and set SLACK_TEAM_ID.",
      DocsURL: "https://github.com/zencoderai/slack-mcp-server",
  }
  ```

### 10. The official MCP Registry (registry.modelcontextprotocol.io)

- **Base/version**: `https://registry.modelcontextprotocol.io`, current API
  surface is **`/v0.1/servers`** — not `/v0`, which is an earlier, superseded
  version number (confirmed from the registry repo's own OpenAPI spec,
  `info.version: "2025-12-01"`).
- **List endpoint params** (all optional): `cursor` (opaque pagination,
  must echo `metadata.nextCursor`), `limit`, `search` (**case-insensitive
  substring match on server NAME only — not description**), `updated_since`
  (RFC3339, forces `include_deleted=true` when set), `version` (`"latest"` or
  exact semver), `include_deleted` (bool, default false).
- **Companion endpoints**: `GET /v0.1/servers/{name}/versions`,
  `.../versions/{version}` (`version` can be `latest`); `{name}` must be
  URL-encoded (a `/` in a scoped name becomes `%2F`).
- **Auth — confirmed anonymous read**: `GET /v0.1/servers*` carries no
  `security:` requirement in the OpenAPI spec. Only publish-side endpoints
  (`POST /v0.1/publish`, version/status mutations) require `bearerAuth`
  (GitHub OAuth/OIDC or DNS/HTTP domain verification). This confirms
  `commandem mcp search` can be a plain unauthenticated stdlib `net/http` GET.
- **Response shape**: `{ servers: [ServerResponse, ...], metadata: {
  nextCursor?, count } }` — an object with a named array field, matching
  Commandem's own `--json` convention (never a bare array). Server entry
  fields (required: `name`, `description`, `version`): `packages[]`
  (`registryType: npm|pypi|oci|nuget|mcpb`, `transport: stdio`,
  `environmentVariables`, `fileSha256`), `remotes[]` (`transport:
  streamable-http|sse` + URL), `status: active|deprecated|deleted`, an
  open `_meta` extension point.
- **Popularity signal — confirmed definitively absent**: the only place
  `download_count` appears anywhere in the registry's own repo is as an
  *illustrative example* of what a third-party aggregator's custom `_meta`
  key *might* carry — never a field the official registry populates itself.
  `commandem mcp search` has no built-in ranking signal to sort by; it must
  rank by name-match relevance, not popularity.

---

## Part 2: Plugin / extension galleries

### Paseo's plugin extension API

Source: `/tmp/paseo-src/docs/plugins.md`, `packages/plugin/src/{client,server}/
contracts.ts`, `public-docs/plugins/reference.md`, several `plugin-examples/*`.

**Headline, stated by Paseo itself**: *"Plugin code is trusted and
unsandboxed... Backend contributions run in a subprocess with access to the
daemon machine, including its files, processes, credentials, and network."*
No capability box, no moderation-gated capability disclosure, no interpreter
allowlist, no sandbox-exec, no env allowlist. The manifest (`paseo-plugin.json`)
is bare — every example read (catppuccin, buttons, modal-ui, lifecycle-actions,
provider-direct, linear, settings, agent-configuration) has only `id` +
`requirements`; there is no permissions field anywhere in the schema.

**Extension points**: UI (`addScreen`/`addSurface`, sidebar/header items,
`addSlashCommand`, `addComposerPill`, `addTheme` — declarative color JSON,
zero code risk); server (`registerSettings(zodSchema)` — typed settings
form; `registerProvider(...)` — a plugin can become a **full agent backend**;
`server.handle`/`server.on`/`server.before` — typed RPC + lifecycle hooks).
Lifecycle events: `workspace.create/created/archived`, `agent.create`,
`agent.session_open`, `agent.turn_started/turn_ended/permission_requested/
permission_resolved/archived`. `before()` hooks can **mutate the request** —
`lifecycle-actions/index.server.ts` rewrites `workspace.create` into a
worktree and swaps a provider mid-flight. Most consequentially,
`agent.permission_requested` + `agent.respondToPermission({behavior:"allow"|
"deny"})` lets a plugin **silently auto-approve or auto-deny tool calls** —
zero disclosure, no moderation of runtime behavior, no capability declaration
that a plugin even touches permissions.

Distribution: directory/git/npm, or a registry (`paseo plugin add
owner/slug`) that pins an npm sha512 or git commit hash with a `reviewedAt`
timestamp — a real review+hash-pin step, comparable to Commandem's SHA-256
pin, but review gates nothing about runtime capability; the plugin still
runs fully unsandboxed regardless of review.

**Worth adopting** (staying inside `docs/plugin-security.md`'s model):
`addTheme`'s pattern (pure declarative data, no execution) as a zero-risk
plugin artifact kind; the lifecycle event *names* (`turn_started/turn_ended`,
`permission_requested/resolved`) as a vocabulary for widening
`internal/triggers`' event sources beyond `rules.Bucket` — safe to adopt
because Commandem triggers never auto-execute regardless of event source
(closed action set); `registerSettings`'s typed-schema idea as an additive,
disclosure-only manifest facet for the install review sheet.

**NOT portable**: `registerProvider` (contradicts per-agent guardrail-parity
doctrine) and `respondToPermission` auto-approve/deny (exactly the "no silent
execution" line `docs/plugin-security.md` draws; the `COMMANDEM_PLUGIN` fleet
gate already refuses plugins the unattended-execution verbs for this reason).

### TokenLedger, Progress, Bots, Skills (Paseo's top installs — architecture, not just counts)

- **TokenLedger**: a composer pill + agent panel + sidebar overview + settings
  panel, hooking `turn_completed`-class lifecycle events to record per-turn
  cost locally (optionally fetching OpenRouter's public price catalog).
  Commandem already has the underlying data (`internal/tokens`, `commandem
  tokens --by-session --json`) — the gap is a **menubar UI surface**, not a
  plugin capability (Commandem plugins are scripts with no UI contribution
  point today, by design).
- **Progress**: a per-worktree dashboard populated by the agent itself
  writing state to a file via a `paseo-progress` CLI command. Maps almost
  exactly onto Commandem's existing `roadmap --set N --add-task/--toggle-task`
  — nothing new to adopt mechanically.
- **Bots**: each bot has its own instructions, provider/model, approval mode,
  memory, scheduled "routines," and MCP servers — Paseo's closest analog to
  `triggers`/`automations`, but with per-bot, plugin-configured, unsandboxed
  approval mode and MCP server set. Not adoptable (unsandboxed exec+network
  per bot, exactly what plugin-security.md refuses).
- **Skills**: lists + renders `SKILL.md` and can **invoke** a skill directly
  via the agent reference API — one step past Commandem's observation-only
  `commandem skills`. Not adoptable (contradicts the plugin-fleet gate's
  refusal of agent dispatch from plugins).

### Gemini CLI extensions gallery

Source: geminicli.com/docs/extensions/, geminicli.com/docs/extensions/reference/.

Gallery at geminicli.com/extensions/, 70+ extensions ranked by GitHub stars
(partners: Figma, Postman, Snyk, Shopify, Canva, Dynatrace, Elastic, Harness,
Stripe). Install: `gemini extensions install <github-url-or-local-path>` — no
moderation queue; trust derives from "it's a public repo with stars."

**Manifest** (`gemini-extension.json`): `name`, `version`, `description`,
`mcpServers` (a map of bundled MCP server configs), `contextFileName`
(defaults to `GEMINI.md`), **`excludeTools`** (array — can only *narrow* the
model's tool surface, never widen it), `settings` (user-provided config),
`themes`, plus file-based `commands/`/`skills/` dirs.

**The one load-bearing security mechanism**: *"all MCP server configuration
options are supported except for `trust`"* and *"Gemini CLI ignores any
`allow` decisions or `yolo` mode configurations in extension policies. This
ensures that an extension cannot automatically approve tool calls or bypass
security measures."* This is exactly the hole Paseo's `respondToPermission`
hook leaves open — Gemini CLI structurally forbids an extension from
self-granting trust.

**Worth adopting**: the one-directional `excludeTools`-narrowing rule and the
"extension cannot set trust/auto-approve" invariant are a worked precedent
for `internal/policy`'s manifest-level `[policy]` table — a plugin's declared
`exec`/`network` fields should be enforceable as subtract-only, never
widen-ambient-policy, the same way `floor_mode`/`unsafe_allow` already refuses
project-manifest escalation. The MCP+commands+context **bundling** idea (one
manifest -> MCP servers + slash commands + context file together) is worth
adopting as an additive facet in `internal/recipe`'s TOML frontmatter (joining
the existing `tags`/`stack`/`level`), composing with the already-shipped
`commandem mcp add` write path — pure data, no new execution surface.

**Not adopting**: the stars-only, no-moderation trust model (weaker than
Commandem's moderation queue — "an approval gate that cannot audit is
theater," `docs/plugin-security.md`'s own words) and bundled, unsandboxed
npm/npx MCP server binaries as a *marketplace* artifact (fine as Commandem's
existing user-added `commandem mcp add`, a disclosed BYO mechanism the user
trusts directly; not fine as something a reviewed marketplace plugin ships).

### Cursor rules and hooks

Source: cursor.com/docs/rules, cursor.com/docs/hooks, cursor.directory.

**Rules** (`.cursor/rules/*.mdc`): YAML frontmatter with `description`,
`globs` (comma-separated path patterns), `alwaysApply` (bool). Behavior:
`alwaysApply:true` -> every session; `globs` set -> auto-attached when a
matching file is in context; `description` only -> agent decides relevance;
neither -> manual mention. Pure prompt context — **no execution, so no
permission model applies at all**. cursor.directory's most-copied community
entries are framework convention sets (e.g. Next.js App Router + TypeScript
strict + Server Components conventions), not automations.

**Hooks** (the actual execution/permission surface, distinct from Rules):
shell scripts keyed to events — `preToolUse`, `beforeShellExecution`,
`beforeMCPExecution`, `afterFileEdit`, `sessionStart/End`, `preCompact`,
`stop`, etc. Only `beforeShellExecution`/`beforeMCPExecution` can veto, via
stdout JSON `{permission:"allow"|"ask"|"deny", user_message, agent_message}`.
**Default fail-OPEN** on hook crash/timeout/nonzero exit unless the hook sets
`failClosed:true` per-hook.

**Worth adopting**: the `globs`-scoped auto-attach idea maps cleanly onto
`internal/recipe`'s TOML frontmatter — an additive `globs` facet so a recipe
can self-suggest when a rendered project's diff touches matching files, pure
data, same risk class as the existing `tags`/`stack`/`level` facets, no new
execution. The `allow/ask/deny` + dual-message hook schema is a useful
*reference shape*, but Commandem's own Claude PreToolUse hook contract
already implements this shape and goes further (it always fails closed, no
opt-in fail-open escape hatch) — this is validation that Commandem's existing
choice should not be loosened to match Cursor's weaker default, not an
adoption candidate.

**Not portable**: Cursor Hooks are themselves arbitrary shell scripts with
full exec and default fail-open semantics — adopting the execution mechanism
(as opposed to just the schema) would import a weaker default than
Commandem's existing PreToolUse + plugin dispatch already provide.

---

## Sources consulted

**Cloned repos** (read-only, `git clone --depth 1`, left on disk, not
modified): `/tmp/mcpsrv/playwright-mcp` (microsoft/playwright-mcp),
`/tmp/mcpsrv/chrome-devtools-mcp` (ChromeDevTools/chrome-devtools-mcp),
`/tmp/mcpsrv/context7` (upstash/context7), `/tmp/mcpsrv/github-mcp-server`
(github/github-mcp-server), `/tmp/mcpsrv/supabase-mcp`
(supabase-community/supabase-mcp), `/tmp/mcpsrv/sentry-mcp`
(getsentry/sentry-mcp), `/tmp/mcpsrv/slack-mcp` (zencoderai/slack-mcp-server),
`/tmp/mcpsrv/mcp-servers` (modelcontextprotocol/servers, the archived
reference including the dead Slack server), `/tmp/mcpsrv/mcp-registry`
(modelcontextprotocol/registry); `/tmp/paseo-src` (getpaseo/paseo v0.11.2,
pre-existing clone from earlier research).

**Fetched docs/pages** (WebFetch/WebSearch, no sign-in): linear.app/docs/mcp,
remote-mcp.com/servers/linear, mcpservers.org/remote-mcp-servers/linear,
docs.gitlab.com/user/model_context_protocol/mcp_server/ and
.../mcp_server_tools/, geminicli.com/docs/extensions/ and .../reference/,
cursor.com/docs/rules, cursor.com/docs/hooks, cursor.directory,
context7.com (disclaimer/rate-limit pages), supabase.com/docs/guides/
getting-started/mcp, mcp.sentry.dev docs.

**Commandem source read directly**: `cmd/commandem/mcpcatalog.go`,
`cmd/commandem/mcpattach.go`, `cmd/commandem/mcpplugins.go`,
`docs/plugin-security.md`, `internal/triggers/triggers.go`,
`internal/webshot/webshot.go`, `cmd/commandem/analyze.go`,
`internal/recipe/recipe.go`, `docs/plans/2026-10-14-plugin-demand.md`,
`docs/paseo-analysis-2026-10-13.md`, `docs/plans/2026-10-14-paseo-superiority.md`,
and a fresh `commandem roadmap Commandem --json` pull (2026-10-14) to confirm
which Missions already exist before proposing new ones.

---

## Proposed Missions

### MCP catalog: concrete, verified preset entries for playwright, chrome-devtools, context7-token-hint, github-readonly, supabase, sentry, slack, linear, gitlab
- status: now
- estimate: S
- why: refines the already-staged "Expand the MCP catalog" Mission (m-f4579220, status now) by replacing demand-signal citations with the exact mechanics each preset needs. Verified by direct source read (not inference): Playwright and Chrome DevTools MCP both need `Remote: false` + a plain `npx` `Command`, zero tokens (confirmed in their own READMEs/SECURITY.md); Context7's existing entry under-communicates its optional-but-beneficial API key (today's `TokenHint` only prints when `NeedsToken` is true, so the free-tier-upgrade path is invisible outside `--json`); GitHub's read-only mode is a one-line URL change (`/readonly` suffix) with zero new code, currently absent from the catalog entirely; Supabase and Linear both ship dedicated read-only endpoints/params (`?read_only=true`, `/mcp/readonly`) that should be the DEFAULT URL, with write access an explicit opt-in; Sentry's auth header is the non-standard `Sentry-Bearer` scheme, not `Bearer` — a naive `--bearer` reuse would silently send the wrong header name.
- scope: add `mcpCatalogEntry` rows for `playwright` (stdio, `npx @playwright/mcp@latest`, no token), `chrome-devtools` (stdio, `npx -y chrome-devtools-mcp@latest`, no token), `github-readonly` (remote, URL `https://api.githubcopilot.com/mcp/readonly`, same token as `github`), `supabase` (remote, URL `https://mcp.supabase.com/mcp?read_only=true`), `sentry` (remote, URL `https://mcp.sentry.dev/mcp`, needs `--bearer` to support a non-"Bearer" header name/value pair — verify `mcpHeadersFromFlags` already allows an arbitrary header key, not just `Authorization: Bearer`), `slack` (stdio, `npx -y @zencoderai/slack-mcp-server`, description names it as a community successor to Anthropic's archived reference server), `linear` (remote, URL `https://mcp.linear.app/mcp/readonly` default). Also: fix `cmdMCPCatalog`'s terse printer to show `TokenHint` whenever it's non-empty, not only when `NeedsToken` is true (unblocks surfacing Context7's optional-key upgrade path without flipping `NeedsToken`). `gitlab` is deliberately OUT of this Mission's scope — it needs the host-templating mechanism in the next Mission first.
- acceptance: `commandem mcp catalog --json` lists all 7 new entries with the exact URLs/commands above; a test asserts each resolves via `mcpCatalogLookup` and that `sentry`'s preset, once added, round-trips a header named something other than literally `Authorization` through `--bearer` (fails today if `mcpHeadersFromFlags` is hardcoded to the `Authorization: Bearer` shape — verify before assuming it isn't). A second test asserts `commandem mcp catalog` (non-JSON) prints Context7's `TokenHint` text even though `NeedsToken` is false.
- depends: MCP server phase 2 (m-a76bf581, shipped); extends and supersedes the generic citations in "Expand the MCP catalog" (m-f4579220)

### MCP catalog: env-var auth for stdio presets (not just --bearer headers for remote ones)
- status: next
- estimate: S
- why: a genuine, code-verified mechanism gap, not a demand-signal gap. `mcpSpecFor` (`cmd/commandem/mcpattach.go:66-90`) builds a stdio spec from `Command`/`args` only — there is no `env` key anywhere in the function, and `mcpCatalogEntry` has no field for declaring which env vars a preset needs. `--bearer`/`mcpHeadersFromFlags` only ever produces an HTTP `headers` map for `Remote: true` targets. This silently blocks three of the presets this research spec'd: Supabase's stdio variant authenticates via `--access-token=<flag>` (confirmed in `src/cli.ts`), and Slack authenticates via `SLACK_BOT_TOKEN`/`SLACK_TEAM_ID` env vars (confirmed in its README) — neither has anywhere to go in today's struct without baking a secret into the catalog's static `Command` slice, which would leak it into every project's checked-in `.mcp.json`.
- scope: add an `EnvVars []string` field to `mcpCatalogEntry` (the declared variable names a preset needs, mirroring `NeedsToken`/`TokenHint`'s disclosure role but for env rather than headers); add a repeatable `--env KEY=VALUE` flag to `mcp add` paralleling `--bearer`; extend `mcpSpecFor` to accept an env map and write it under `spec["env"]` for stdio targets (the standard MCP client config shape, confirmed already tolerated as pass-through by `mcp_install_safety_test.go`'s fixture, which has an unrelated server's `env` key preserved on merge — so the `.mcp.json` schema already supports this, only the writer path doesn't). A preset with declared `EnvVars` and no `--env` supplied errors with the same UX as today's `NeedsToken`-without-`--bearer` case.
- acceptance: a test adds the Slack preset via `mcp add <project> slack --env SLACK_BOT_TOKEN=xoxb-test --env SLACK_TEAM_ID=T1` and asserts `.mcp.json`'s `mcpServers.slack.env` contains both keys; a second test asserts `mcp add <project> slack` with no `--env` refuses with a clear "needs --env SLACK_BOT_TOKEN,SLACK_TEAM_ID" message instead of writing a broken server entry. Fails today: no `EnvVars` field, no `--env` flag, `mcpSpecFor` has no env parameter.
- depends: none (unblocks the Supabase-stdio and Slack rows in the catalog-expansion Mission above)

### MCP catalog: host-templated URLs for self-hosted, per-instance servers (GitLab)
- status: next
- estimate: S
- why: another genuine mechanism gap found by going deep on GitLab specifically. GitLab's official, GA MCP server lives at `https://<your-gitlab-host>/api/v4/mcp` — a per-instance URL (`gitlab.com` or any self-managed host), not a fixed vendor-hosted endpoint like every other remote preset in today's catalog (`figma`, `github`, `context7` are all single fixed URLs). `mcpCatalogEntry.URL` is a plain string with no substitution mechanism, so a literal `gitlab.com`-only entry would be wrong for the likely-common self-managed case, and there's nowhere to plug in a per-project host today.
- scope: define a `{{host}}` placeholder convention in `mcpCatalogEntry.URL` (a preset-level opt-in — only entries that declare one are affected, so this is purely additive for every existing entry); add a `--host <hostname>` flag to `mcp add`, defaulting to a preset's own `DefaultHost` field (new, e.g. `"gitlab.com"` for the gitlab entry) when omitted; `mcpCatalogTarget`/`mcpSpecFor` substitute `{{host}}` before building the spec. A preset with no `{{host}}` in its URL ignores `--host` with a clear "this preset has no configurable host" message rather than silently no-op'ing.
- acceptance: a test asserts `mcp add <proj> gitlab --host gitlab.example.com` writes `https://gitlab.example.com/api/v4/mcp`; a second test asserts `mcp add <proj> gitlab` (no `--host`) defaults to `https://gitlab.com/api/v4/mcp`; a third asserts `mcp add <proj> github --host anything` errors (github has no templated host). Fails today: no `{{host}}`/`DefaultHost` concept exists, and the gitlab preset can't be added correctly at all without it.
- depends: none (unblocks adding `gitlab` to the catalog-expansion Mission above)

### `commandem mcp search`: pin the exact, verified registry contract
- status: next
- estimate: S
- why: refines the already-staged Mission (m-e942587e, status next) with facts that change its implementation, not just its motivation. Direct read of the registry's own OpenAPI spec and schema (not secondhand): the live endpoint is **`/v0.1/servers`**, not `/v0` as the existing Mission's note assumes; `search` is a case-insensitive substring match on server NAME ONLY (not description — a query for "browser automation" would match nothing even though `playwright-mcp`'s description mentions it); read access is confirmed anonymous (no `security:` requirement on any `GET /v0.1/servers*` route in the spec); the response is `{servers:[...], metadata:{nextCursor,count}}`, not a bare array; and the registry's own repo confirms `download_count`/any popularity signal is definitively absent (the only occurrence anywhere is as an aggregator-hypothetical example, never a field the registry itself populates) — so a result ordering by anything other than name-match relevance would be fabricating a signal that doesn't exist.
- scope: implement the stdlib `net/http` client against `GET https://registry.modelcontextprotocol.io/v0.1/servers?search=<query>&limit=N`, parsing the exact `ServerList`/`ServerDetail` shape (fields: `name`, `description`, `version`, `packages[]`, `remotes[]`, `status`); print name + repository + version, explicitly NOT a popularity-sorted list (sort by exact-name-match first, then substring position, then alphabetical — never implying a ranking the data can't support).
- acceptance: an e2e case hits a seeded fixture shaped exactly like the real `/v0.1/servers` response (object with `servers`/`metadata`, not an array) and asserts `mcp search playwright` prints the matching entry; a second test asserts the parser rejects/warns on a bare-array response (catching if the endpoint version ever reverts), and a third confirms no network call carries any auth header (since reads are anonymous, an accidentally-added `--bearer` requirement would be a regression, not a fix).
- depends: none (sharpens m-e942587e's scope before implementation starts)

### `commandem mcp add --bundle`: concrete starter bundles using the now-verified presets
- status: next
- estimate: XS
- why: refines the already-staged Mission (m-967a10fe, status next), which named the mechanism but deferred bundle membership until "the catalog has enough presets." The catalog-expansion Mission above now provides exactly the ingredients: `playwright`, `chrome-devtools`, `github-readonly`, `filesystem`, and `context7` are all zero-token or already-tokened via an existing flow, making a genuinely one-command "web-dev" bundle both useful and low-friction (no mid-bundle token prompt interrupts the flow for 4 of 5 members).
- scope: define `web-dev` = `filesystem` + `github-readonly` + `context7` + `playwright` + `chrome-devtools` (mirrors the `app-api`/`site-*` recipe starter-prefix grouping already in `internal/recipe`); define a second, smaller `review` bundle = `github-readonly` + `context7` for a read-only-by-construction code-review setup. Each bundle member is still shown individually before confirming (no silent multi-attach, per the existing Mission's acceptance criteria).
- acceptance: `commandem mcp add <project> --bundle web-dev --json` writes all 5 members to `.mcp.json` in one call, each reported attached/skipped individually; a test asserts a partial failure (simulate `github-readonly` needing a token the fixture project doesn't supply) still attaches the other 4 members and reports exactly which one was skipped and why, without corrupting the file.
- depends: MCP catalog concrete presets Mission above; env-var auth Mission above (not strictly required for `web-dev`/`review` specifically, but needed before a `data` bundle including Supabase/Slack could be added later)

### Agent-run-lifecycle trigger events (borrowed from Paseo's lifecycle/heartbeat event taxonomy)
- status: next
- estimate: S
- why: Paseo's plugin lifecycle hooks (`agent.turn_started/turn_ended/permission_requested/permission_resolved`) name a taxonomy Commandem's own `internal/triggers` doesn't have on the EVENT side — today's `Event` field (`internal/triggers/triggers.go:43-45,85-128`) covers only `rules.Bucket` attention state (`""`/`attention`/`stalled`/`idle`) and four `measured >= count` threshold events (`failing_checks`/`unpushed`/`behind`/`dirty_files`), all sourced from the snapshot. The already-staged "scheduled nudge" Mission (m-2d675ee1) adds a fourth ACTION (`do = "nudge"`) but doesn't touch events; this Mission is the event-side complement, and it stays inside the doctrine precedent the threshold events already set: no new event SOURCE, just new fields read off data commandem already computes (`agents.json`/the agent run store), reacting the same closed notify/slack/enqueue(/nudge) action set.
- scope: add `run_finished`, `run_failed`, and `approval_pending` as new `triggers.Event` values, each reading the existing `agents.Store`'s run/approval state (the same source `commandem queue`/`commandem approvals` already read) rather than inventing anything. `run_finished`/`run_failed` fire once per run reaching that terminal phase (dedup by run id, mirroring the threshold events' re-arm-on-drop discipline); `approval_pending` fires when a run has a pending tool approval older than `For` (reusing the existing duration-threshold mechanism). This gives a genuinely new, useful trigger shape ("notify me when any fleet run fails" or "enqueue a follow-up task when a run finishes") that today requires manually watching `commandem queue`.
- acceptance: a test rule with `event = "run_failed"` fires `notify` exactly once when a seeded `AgentRun` transitions to `failed`, and does not re-fire on a second poll of the same terminal state; a second test confirms `approval_pending` with `for = "10m"` does not fire before the threshold and does fire after, identically to how `For` already gates attention/stalled/idle events. Fails today: none of these three `Event` values exist, and `measure`/`thresholdEvents` have no run-store-backed case.
- depends: none (complements, does not duplicate, "Scheduled nudge" m-2d675ee1)

#### Accepted lifecycle integration reconciliation (2026-10-20)

The `status: next` and “fails today” statements above describe the October 14
proposal and remain historical context. Mission `m-99d5cafe` and its remaining
task `t-9dd1f438` are implemented and integrated. Initial lifecycle commit
`f490d208ee40ff518c61c192f7190c372cc5da30` added run events and their existing
closed actions. Follow-up `a77e51ad0de598ebc1044832e4fd891c47ea3ee2` added
`verify_failed`; it entered the integration branch through merge
`482049a8407776243c8675a868df321b68bafb94` and accepted integrate6
`13a77d24e1cc1d182e615d0091d13fdbc85d518f`. All are current-main ancestors.

The follow-up adds the optional `AgentRun.VerifyFailed` field, sets it at the
queue and runner's own failing verify-command branches, and carries it through
`runStatesFromStore`. `MatchRuns` requires both phase `failed` and that flag.
An ordinary agent failure, a gate-contract failure, or a successful phase with
the flag cannot become this event. The existing watcher deduplicates firings
per rule, project and run; the action vocabulary remains notify/slack/enqueue.

The accepted matcher, adapter, run-schema and queue source files and their
focused tests remain byte-identical to the follow-up. Its runner verify path
and `TestTriggersLifecycle` body also remain exact; subsequent edits elsewhere
in those files concern a Managed Agents help string and Windows fixture
portability. The E2E fixture seeds the real run store with one verify-gated
failure and one ordinary failure, then checks the real JSON trigger preview
selects only the former. Existing source tests retain phase/flag opposites,
unknown-event rejection, closed actions and repeated-poll deduplication.

The original commit reports passing focused trigger/CLI/E2E tests and a build.
Its stated pre-change RED was a missing-field/event compilation failure, not
a semantic runtime negative; this reconciliation does not upgrade that claim.
No original standalone READY/raw test packet was located in the scoped retained
evidence search, so no exact historical run counts, hook timings or fresh test
verdict are asserted here. Accepted Git ancestry establishes delivery to main.
This documentary closure performs no rerun or source treatment and certifies
neither OS notification delivery, provider behavior, installed-runtime uptake
nor new approval authority.

### Borrow Playwright/Chrome DevTools' structural inspection signals for `analyze --against`
- status: later
- estimate: M
- why: direct read of `internal/webshot/webshot.go` (194 LOC) confirms it is pixel-screenshot-only — one `chrome --headless --screenshot` shell-out, no DOM/accessibility capture, no console-log capture. Playwright MCP's headline design choice is the opposite: "fast and lightweight, uses the accessibility tree, not pixel-based input... no vision models needed, deterministic tool application" (its README, verbatim) — precisely because pixel-diffing is noisy (font rendering, anti-aliasing, timing) where a structural diff (missing ARIA role, wrong heading level, absent form label) is deterministic. Chrome DevTools MCP's `list_console_messages` similarly shows that console errors are a cheap, deterministic signal `analyze --against` currently can't see at all — a broken implementation that throws a JS error on load today only shows up as "the screenshot looks different," not "here is the actual error."
- scope: add an optional capture mode to `internal/webshot` (same headless-Chrome shell-out doctrine, no new dependency — Chrome's own `--dump-dom` flag or a minimal CDP `Accessibility.getFullAXTree` call) that returns a structured accessibility summary (role/name/value triples) and captured console errors alongside the existing PNG. Wire a `--structural` flag on `analyze --against` that includes this summary in the prompt sent to the model, as a deterministic corroborating signal alongside the vision diff — not a replacement. Explicitly do NOT reimplement Playwright/Chrome DevTools MCP's full tool surface in Go; a user who wants interactive browser automation during chat should use the `playwright`/`chrome-devtools` catalog presets from the Missions above (route-never-rebuild) — this Mission is only the narrow, non-interactive capture `analyze --against` already performs without an agent loop.
- acceptance: a test against a fixture HTML page with a known missing `<label>` and a deliberate `console.error` call asserts the structural summary surfaces both (role/name mismatch + the console message text) even when the pixel screenshot looks visually unchanged; a second test confirms `analyze --against` without `--structural` is byte-identical to today's output (no regression to the existing pipeline).
- depends: none

### Recipe TOML frontmatter facets: `mcp_servers` and `globs` (borrowed from Gemini CLI bundling + Cursor rule auto-attach)
- status: later
- estimate: S
- why: ties Part 1 and Part 2 together. Gemini CLI's extension manifest bundles MCP servers + commands + context under one declaration; Cursor's `.mdc` rules auto-attach via a `globs` pattern match against files in context. Both are additive, execution-free DATA facets — exactly the risk class `internal/recipe/recipe.go`'s existing `tags`/`stack`/`level` frontmatter facets already occupy (parsed, never executed, surfaced in `recipe ls --json`). Today a recipe that genuinely needs, say, the `playwright` MCP preset to do its job (a visual-regression recipe, a scraping recipe) has no way to declare that dependency; `commandem suggest` also has no way to know a recipe is relevant to the specific files currently dirty in a project, the way Cursor's `globs` auto-attach works for its rules.
- scope: add two optional fields to `recipeFacets` (`internal/recipe/recipe.go:92-95`): `mcp_servers []string` (catalog preset names this recipe expects, e.g. `["playwright"]`) and `globs []string` (path-glob patterns; a non-empty, matching glob against the project's current dirty files nudges `commandem suggest`'s ranking, mirroring Cursor's auto-attach-on-matching-files behavior, never auto-wiring or auto-executing anything). `recipe run` prints a one-line note ("this recipe expects MCP server(s): playwright -- not currently added; `commandem mcp add <project> playwright` to add it") when a declared `mcp_servers` entry is missing from the project's `.mcp.json`, but never adds it automatically (recipes stay prompt templates, not a dispatch mechanism).
- acceptance: a golden-output test asserts a recipe fixture with `mcp_servers = ["playwright"]` and no `.mcp.json` entry prints the missing-preset note verbatim; a second test asserts `commandem suggest`'s ranking for a project with dirty files matching a recipe's `globs` pattern surfaces that recipe above an equally-recent but non-matching one. Fails today: `recipeFacets` has no `mcp_servers`/`globs` fields, and `recipe run`/`suggest` have no code path reading them.
- depends: MCP catalog concrete presets Mission above (the missing-preset note needs real preset names to check against)
