---
mission_id: m-ce3d2612
---

# Mobile-first web client

Design, 2026-10-14. Status: draft, planning only. No product code ships
with this document. The Mission is "Mobile-first web client at iOS
parity (covers Android and any browser)".

## Causal chain

- **Trigger.** The owner compared Commandem's `commandem web` page against
  Paseo (`paseo-analysis-2026-10-13` (internal, not in this repo)), whose single Expo/React
  Native codebase reaches iOS, Android, web, and an Electron desktop shell.
  Commandem answers Android with nothing today: iOS is native, the web
  page is a 2026-07 "status-only" de-scope. Commit `1c8eee95` ("docs:
  reverse the PWA de-scope; build a mobile-first web client") reversed
  that de-scope and named this document as the next step.
- **Evidence.** A headless-Chrome capture of the live page over real
  production data (`/tmp/cm-orch/webshots/`, console.txt + phone.txt,
  captured 2026-10-14 against the owner's own 80-project registry) found,
  verbatim from the roadmap Mission note (`m-ce3d2612`):
  - **~25s first paint** from overlapping, unguarded 5-second polls: the
    network log shows a fresh `GET /api/status` and `GET /api/queue`
    firing every tick regardless of whether the prior call has returned
    (`REQ` at t=56002 while the `GET /api/queue` issued at t=51001 had not
    yet resolved; `REQ` at t=61006/66001 racing responses that land at
    t=62098/66664) — there is no in-flight guard anywhere in
    `webDashboardHTML`'s poll loop.
  - **`/api/queue` measured ~305KB**, 4-9 seconds per call in-browser, with
    **no server-side paging** — it dumps all 227 queued/running/done runs
    plus the last 15 receipts inline, some rows showing raw agent prompt
    text.
  - **244 idle rows** rendered inline on first load, mostly idle
    per-task workbenches — exactly the "227-run queue dump" and "`244`
    idle rows" the Mission note calls out.
  - Row text is **literal CLI strings and backtick shell commands**
    (`` `commandem nudge Exampleapp` to continue it ``, `<agent: killed>`,
    `{claude: 68 sessions, 49s ago}`) and action controls are
    **unlabeled emoji buttons** (🔇 🕔 ↗) — see `phone.txt`.
  - The server, meanwhile, already serves chat (`/api/chat`, NDJSON
    streaming), approvals (`/api/approvals`), the unified inbox
    (`/api/inbox`), diff (`/api/run/diff`), roadmap (`/api/roadmap`), and
    conduct (`/api/conduct/*`) — the same endpoints the iOS app already
    uses for full parity. Only the web page never grew to use them.
- **Mechanism.** `webDashboardHTML` (`cmd/commandem/web_ui.go`) is one
  ~880-line Go string of hand-built `innerHTML +=` JS from the 2026-07
  status-only de-scope. Every endpoint added since (chat, approvals,
  inbox, diff, conduct, themes) was wired into the iOS app and the
  Swift menubar but never into this page, because the page was
  deliberately out of scope for anything beyond status. The de-scope
  froze the page's ambition; it did not freeze the server's growth.
- **Change.** Replace `webDashboardHTML` with a real mobile-first,
  installable, offline-capable single-page app at iOS-app parity:
  same endpoints, same `--allow-dispatch` gate, same no-free-form-shell
  floor, served from the SAME `commandem web` binary with no new
  process, no CDN, and no Node dependency in the shipped build. It
  becomes Commandem's answer to Android (an installable PWA; Web Push
  already ships) and to "any browser" generally; iOS and the Mac menubar
  stay native, per owner decision.
- **Confidence.** The performance numbers above are measured
  (`/tmp/cm-orch/webshots/`), not estimated. The iOS screen inventory and
  endpoint map (section 2) is read directly from `ios/Sources/*.swift`.
  The `/api/*` route table (section 3) is read directly from
  `cmd/commandem/web*.go`. The stack recommendation (section 1) and the
  bundle/perf budgets (section 3) are design judgment informed by those
  facts, not measurements yet — section 6 defines the acceptance tests
  that will convict or correct them once code exists.

## 0. Positioning: why this passes the power-user test

- **Can a plain browser do this?** A plain browser can render a
  status page. It cannot: speak Commandem's `--allow-dispatch`/scoped-
  token gate, render the same urgency-ranked Needs You inbox the CLI and
  iOS already compute server-side, stream a live agent turn over NDJSON
  with mid-turn steering, or honor the cross-medium theme/vocabulary
  contract (`contract/vocab.json`, `/api/themes`). Those are the
  differentiators this design must not dilute by reinventing a generic
  dashboard.
- **Route, never rebuild.** The web client renders state and dispatches
  actions the Go core already computes and already exposes to iOS. It
  adds **zero new business logic** beyond two small, disclosed server
  changes (queue paging and an inbox-decision scope check, sections 3.4
  and 4.3). Attention policy, urgency ranking, the denylist floor, and
  the inbox merge stay exactly where they are: `internal/rules`,
  `internal/snapshot`, `cmd/commandem/web_inbox.go`.
- **What this is not.** Not a second iOS app written in TypeScript —
  iOS keeps the things React Native (what Paseo uses) cannot give it
  natively: widgets, Live Activities, App Intents, Keychain, a true
  system share sheet. Not a general web framework adoption — the stack
  choice in section 1 is scoped tightly to "one installable SPA talking
  to one JSON API," not "we now do web development." Not a new
  authority — the same `--allow-dispatch` gate and hard floor apply;
  nothing here can run a free-form shell command from a browser tab,
  ever (section 4.8).

## 1. Stack

### 1.1 Constraints, restated precisely

1. Commandem is stdlib-first and dependency-averse (CLAUDE.md
   "Dependencies"); a dependency is added only when stdlib "genuinely
   doesn't fit" and a trigger fired.
2. The built client must be **embedded in the `commandem` binary** via
   `go:embed` — no CDN fetch, works fully offline once installed,
   works over Tailscale/LAN with zero external network calls.
3. The build must be **reproducible**: the same source produces
   byte-identical output on any machine/architecture.
4. **`go install github.com/CommandemAI/commandem/cmd/commandem@latest`
   must never require Node**, npm, or any JS runtime. This is the line
   CLAUDE.md's Install section already promises ("No interpreter, no
   venv") and it must hold for the web client too.
5. A strict, numeric **bundle budget** (section 3.5) so the client
   cannot regress into the 305KB-per-poll problem it exists to fix.

### 1.2 Framework options evaluated

| Option | Runtime cost (gzip, approx.) | Fit for this app | Cost |
|---|---|---|---|
| **No-framework TypeScript + native Web Components** | 0KB (no runtime) | Full control, zero lock-in | This is close to what `webDashboardHTML` already is (hand-built DOM strings), and that approach is *what produced the current bug class* (no structured reactivity meant no one noticed the poller had no in-flight guard, because nothing made "a render depends on exactly this state" explicit). Re-implementing fine-grained updates, routing, and component lifecycle by hand for 7+ screens plus live NDJSON streaming is real, ongoing maintenance cost with no library to blame or upgrade. |
| **Preact + TypeScript + `@preact/signals`** | ~10KB (preact + hooks + signals-core + signals) | Component model (JSX) + fine-grained reactive state (signals update only the DOM nodes that read them, not a full tree re-render) — directly answers the render-performance doctrine's "equatable child structs, not full-tree re-render on every poll tick" lesson, translated to the DOM. Mature, stable API (React-compatible subset), huge prior art for exactly this app shape (dashboards, chat UIs). | Smallest mainstream framework runtime; JSX needs a transform, which esbuild does natively with zero plugins. |
| **Lit** | ~7-8KB (lit-html + reactive-element + lit-element) | Native Web Components (Shadow DOM) + reactive properties. Shadow DOM isolates styling well, and CSS custom properties (needed anyway for the `/api/themes` token system, section 5.3) pierce Shadow DOM boundaries cleanly by design. | Decorator-based API (`@property`, `@state`) needs either TS `experimentalDecorators` or the newer TC39 decorator transform — one more moving build piece than Preact's plain functions. Shadow DOM also complicates a few things this app wants simple: global keyboard shortcuts, a single document-level focus trap for approval dialogs, and reusing one global stylesheet without `::part`/`::slotted` plumbing. |
| **Svelte** | ~0KB framework runtime (compiles away), small per-component code | Smallest *shipped* code for equivalent UI, since there's no VDOM or framework runtime at all. | Needs a dedicated Svelte compiler, not just esbuild's transform — an *additional* build-time dependency class beyond "esbuild strips TS/JSX." `esbuild-svelte` exists but is itself another npm-shaped dependency to vendor correctly into a Go-only generate step, and Svelte's reactivity model (`$:`, stores, runes) is a second thing to learn and keep in sync with the rest of the fleet's Swift/Go idioms, for a maintainer who is not already a Svelte user. |

**Decision D1 (recommended): Preact + TypeScript + `@preact/signals`.**
Smallest mainstream-framework bundle that still gives real component
composition and fine-grained reactivity; JSX needs no extra build
tooling beyond esbuild itself (esbuild transforms JSX/TSX natively,
`jsxFactory`/`jsxImportSource` are plain `tsconfig.json`/esbuild
options, no babel, no SWC). Signals map directly onto this app's worst
measured failure (section 3): a poll tick updates a `status` signal,
and only the 3-4 components that read `status` re-render — the rest of
the tree (chat transcript, diff viewer, settings) is untouched, which
is the DOM equivalent of the menubar's "equatable child structs, never
methods on the pane" render doctrine.

```options
Preact + TypeScript + signals (recommended)
Lit (Web Components, Shadow DOM)
Svelte (smallest shipped code, second compiler)
No-framework TypeScript + Web Components (zero runtime, most DIY)
```

### 1.3 Build toolchain: esbuild's Go API at `go generate` time

**Decision D2: use `github.com/evanw/esbuild/pkg/api` from a small Go
generator, following the exact precedent `internal/agentdef/gen/main.go`
already shipped this week** (`//go:generate go run ./gen -out
../../schema/commandem.agent.v1.json` in `internal/agentdef/schema.go`,
guarded by `TestAgentSchemaInSync`). esbuild is itself written in Go —
the npm `esbuild` package is a thin wrapper that downloads a
*pre-compiled* native binary built from that same Go source; importing
`pkg/api` directly is the same bundler with zero Node, zero npm, zero
native-binary-per-platform matrix. This also make the build **more**
reproducible than the npm path, not just Node-free: the npm
distribution fetches a different prebuilt binary per OS/arch from the
npm registry (a non-determinism vector across contributor machines by
design), where the Go API cross-compiles like any other Go program from
one pinned `go.sum` entry.

**Layout** (new top-level `web/` directory — a fourth rendering shell
beside `menubar/` and `ios/`, consistent with CLAUDE.md's "three
programmatic contact surfaces" framing for the CLI/stream/MCP triad,
here applied to the three *rendering* shells plus this one):

```
web/
  src/
    api/           # fetch() client: one function per /api/* route, typed
    state/         # @preact/signals stores (status, queue, chat, theme)
    components/    # shared UI: cards, chips, option-block renderer, diff view
    screens/       # NeedsYou, Projects, Chat, Fleet, Roadmap, Settings
    vocab.ts       # GENERATED from contract/vocab.json (section 5.1)
    styles/        # one global stylesheet, CSS custom properties
    main.tsx       # entry point, router, service-worker registration
  gen/
    main.go        # esbuild Go-API generator; go:generate target
  dist/            # COMMITTED build output: app.js, app.css, app.js.gz, ...
  assets.go        # package web; //go:embed dist var FS embed.FS
  tsconfig.json    # dev-only: `tsc --noEmit` type-check gate (section 1.4)
```

`web/assets.go` carries `//go:generate go run ./gen`; `make
web-client-build` wraps `go generate ./web/...` as the documented entry
point (matching `make gallery`, `make snapshots` — a human or agent
runs it deliberately, it is not part of `make install`). `cmd/commandem`
imports `github.com/CommandemAI/commandem/web` and serves `web.FS` in place
of `webDashboardHTML`.

**Why this stays out of `go install`'s build graph, concretely:** Go's
module graph pruning (shipped since Go 1.17, and this repo is on 1.26+)
means `go install ./cmd/commandem` only downloads and compiles modules
actually imported by `cmd/commandem`'s transitive package graph.
`web/gen/main.go` is a separate `package main` that `cmd/commandem`
never imports — exactly like `internal/agentdef/gen/main.go` already
isn't imported by `cmd/commandem` today despite `go.yaml.in/yaml/v3`
being a real dependency of the *schema generator*, not of the shipped
binary's hot path. The claim is made a **regression test**, not just an
assertion:

```go
// TestGoInstallExcludesWebBuildTooling fails if cmd/commandem's import
// graph ever pulls in the esbuild Go API — proving `go install` stays
// Node-free and esbuild-free by construction, not by convention.
func TestGoInstallExcludesWebBuildTooling(t *testing.T) {
    out, err := exec.Command("go", "list", "-deps",
        "./cmd/commandem").Output()
    // ...
    if strings.Contains(string(out), "evanw/esbuild") {
        t.Fatal("cmd/commandem imports the esbuild Go API; " +
            "move the import behind web/gen, which go install must never build")
    }
}
```

**Alternative considered:** a fully separate `web/gen/go.mod` submodule,
isolating esbuild's `go.sum` entries from the root module entirely
(belt-and-suspenders beyond the pruning guarantee + the test above).
Tradeoff: an extra `go.mod` to maintain, and `go generate` across module
boundaries needs an explicit `cd web/gen && go run .` rather than a
plain `go generate ./web/...` — more ceremony for a guarantee the test
above already proves empirically. **Recommendation: single root
go.mod**, matching the agentdef precedent exactly; revisit only if a
real `go.sum` hygiene complaint shows up in practice.

**Determinism knobs set explicitly in `web/gen/main.go`:** a pinned
`Target` (e.g. `esbuild.ES2020`, never `ESNext`, since "latest" is a
moving target across esbuild versions), `MinifyWhitespace` /
`MinifyIdentifiers` / `MinifySyntax` all `true`, `Sourcemap:
esbuild.SourceMapLinked` (committed alongside, for readable stack
traces without shipping unminified code), and no timestamp or
build-path embedding (esbuild does not inject either by default, but
the generator asserts a byte-identical rebuild in CI, see
`TestWebClientDistInSync` below).

**Precompression.** The generator also writes a `.gz` (and optionally
`.br` if `compress/gzip`'s zlib-level isn't enough — start with gzip
only, stdlib-only) sibling next to every committed asset. `web.go`'s
handler serves the pre-built `.gz` bytes directly when the request's
`Accept-Encoding` includes `gzip` (effectively every browser), avoiding
any per-request compression CPU — consistent with the "sub-10ms
cold-start" / hot-path performance doctrine already governing the Go
core.

### 1.4 TypeScript type-checking stays a dev-only, optional gate

esbuild **transpiles** TypeScript (strips types fast) but does **not
type-check** it. Full type-checking needs `tsc`, which is an npm
package — there is, as of this writing, no mature, stable, stdlib-only
Go or pure-binary TypeScript type-checker to lean on instead (Microsoft's
Go-ported `tsgo` compiler project exists but its production-readiness as
of October 2026 is unverified here and should be re-checked before
depending on it).

**Decision D3: type-checking is a dev-only Node gate, exactly like the
already-shipped `scripts/check_docs_findability.cjs` /
`check_docs_voiceover.cjs` (`make docs-a11y`) — Node is already an
optional, disclosed toolchain dependency per `commandem doctor --deps`
("app toolchain (node/swift/xcodegen)"), never required for `go
install` or `make install`.** `make web-client-typecheck` runs `npx -y
typescript@<pinned> --noEmit -p web/tsconfig.json` (or a locally
installed `tsc` if present) and is wired into `make ci-local` and
server CI (which already has Node available for the website/docs
checks) but is **not** part of the pre-commit/pre-push hook chain that
every contributor's machine must satisfy, matching this repo's existing
"Node for website tooling only" posture.

```options
Keep TypeScript, type-check in CI/ci-local only (recommended)
Keep TypeScript, also require tsc locally via a new pre-commit hook
Drop TypeScript, plain JS + JSDoc (still needs tsc for checking)
Drop TypeScript and type-checking entirely, rely on tests only
```

### 1.5 Bundle budget (numbers; enforced, not aspirational)

| Artifact | Gzip budget | Enforcement |
|---|---|---|
| Critical first-paint chunk (shell + Needs You screen) | ≤ 60KB | `TestWebClientBundleBudget` reads `web/dist/app.js.gz` size |
| Each lazy-loaded screen chunk (chat, fleet, roadmap, settings) | ≤ 30KB | same test, per chunk |
| Global stylesheet | ≤ 15KB | same test |
| Full app, all chunks summed | ≤ 250KB | same test |
| Total `web/dist/` embedded (uncompressed, binary size growth) | ≤ 500KB | sanity bound only, not perf-relevant |

A failing budget test names the offending file and its measured size —
"measured, not asserted," matching the router-accuracy/retrieval-quality
doctrine elsewhere in this codebase.

## 2. Information architecture (iOS as the parity baseline)

### 2.1 What iOS actually ships (researched from `ios/Sources/*.swift`)

| iOS tab (order) | Screen | Key endpoints |
|---|---|---|
| 1. Status | Attention-bucketed project list (attention / active / idle, server-computed via `rules.Bucket`) | `GET /api/status` |
| 2. Chat | Project → session list → transcript → compose/send/stream | `GET /api/chat/options`, `GET /api/sessions`, `GET /api/session`, `POST /api/chat`, `POST /api/chat/decision`, `POST /api/chat/steer` |
| 3. Fleet | Agent run queue (in-flight + receipts), kill, conduct, enqueue, diff review | `GET /api/queue`, `POST /api/dispatch`, `GET /api/run/diff`, `GET /api/groups`, `POST /api/conduct/plan`, `POST /api/conduct/execute` |
| 4. Roadmap | Cross-project Missions, local comments | `GET /api/roadmap`, `GET/POST /api/comments`, `GET /api/planning-sync` |
| 5. Review | Unified tool approvals + inbox (plans, failed/killed runs, PRs) | `GET /api/approvals`, `POST /api/approvals/decision`, `GET /api/inbox`, `POST /api/inbox/decision` |
| (sheet) Settings | Connected Macs, theme, pairing revoke | `GET /api/themes`, `DELETE /api/pair/current`, `GET /api/health` |
| (sheet) Setup | QR scan-to-pair, manual entry | `POST /api/pair` |

Reachability (`GET /api/health` every 15s, non-blocking banner) and a
`demo` mode (fully simulated against local fixtures, zero network — used
for App Review) wrap every screen.

### 2.2 The web client's home screen deviates from iOS's tab order — on purpose, flagged for owner confirmation

iOS puts **Status first, Review (the inbox) last**. The task that
triggered this document, and the roadmap Mission note itself, both
specify **"Needs-you inbox ... first, then projects/status."** These
disagree, and the disagreement is worth resolving explicitly rather than
silently picking one:

- iOS's "Review" tab already does the hard part: it merges
  `/api/approvals` (live tool-approval gates) with `/api/inbox` (plans,
  failed/killed runs, PRs) into one urgency-ranked list — this document
  proposes **reusing that exact merge**, not inventing a new one.
- The evidence this document is built on (section's Causal chain) is
  specifically that the current page buries what needs the user under
  244 idle rows and a 227-run dump. A browser session is more often a
  "glance from my phone, see if anything needs me" visit than a project
  browse — the Mission note's ordering matches that use case.
- iOS's Status tab's own *attention* section is functionally
  "needs-you-ish" already (it is the same `rules.Bucket` output), so the
  proposed change is really: **promote iOS's Review tab's content to the
  landing screen, with the Status tab's attention section folded in**,
  not a wholesale IA invention.

**Decision D4 (recommended): the web client's home screen is "Needs
You" — a single merged, urgency-ranked view combining `/api/inbox`
(plans/approvals/failed/killed/PRs) with the `attention` bucket from
`/api/status`.** A secondary "Projects" screen (reachable from the nav)
shows the full active/idle project list for browsing, same as iOS's
Status tab today.

```options
Needs You first, Projects/Status second (recommended — matches the roadmap Mission note and the measured pain point)
Match iOS exactly: Status first, Review (inbox) last
```

### 2.3 Navigation shell

Mobile (< 768px, iOS's "compact"): bottom tab bar, 5 tabs — **Needs
You · Projects · Chat · Fleet · Roadmap** — mirroring iOS's `TabView`
count and reachable-in-one-tap philosophy; Settings/Pairing reachable
from a profile icon in the top bar (sheet), same as iOS's Settings
sheet-from-Status pattern.

Desktop breakpoint (≥ 768px): a persistent left sidebar (Needs You /
Projects / Chat / Fleet / Roadmap / Settings) + a detail pane — the web
equivalent of iOS's `NavigationSplitView` on iPad, triggered by the same
kind of `MobileLayoutPolicy` compact/regular switch, here a CSS media
query plus a `matchMedia` listener driving a signal (`isWide`) that
components read to choose tab-bar-vs-sidebar chrome. No separate code
path for "desktop mode" beyond that one signal — the screens themselves
are identical; only the navigation chrome around them changes, keeping
the render-performance doctrine's "short, shallow list is fine, don't
convert what doesn't need it" spirit (the nav list itself is 5-6 items;
no virtualization needed there).

### 2.4 Screen specs

| Screen | Content | Notes |
|---|---|---|
| **Needs You** | Merged `/api/inbox` + attention bucket, urgency-sorted, each row: plain-language kind label (section 5.2), project, one-line detail, age, primary action button | Approve/Deny/kill buttons disabled with an explanatory tooltip until scoped pairing tokens land (section 4.3) in P1; enabled in P2 |
| **Projects** | Active/idle project list, same grouping as iOS Status, tap → project detail (git/checks/suggest, `ack`/`snooze`/`open`) | Client-side text filter over cached data, matching the one genuinely good pattern already in `webDashboardHTML` |
| **Chat** | Project → session list → transcript → compose | Section 2.5 |
| **Fleet** | Paged run queue + receipts, kill (single/all), conduct, enqueue | Section 2.7 |
| **Diff** | One run's diff (from Fleet or Needs You) | Section 2.8 |
| **Roadmap** | Cross-project Missions, board/list toggle, local comments | Thin wrapper over `/api/roadmap` + `/api/comments`, same shape as iOS |
| **Settings** | Connected server, theme, pairing (new device via web-native flow, section 4.2), notifications (Web Push toggle), paired-device list + revoke | Section 4 |

### 2.5 Chat: session list, transcript, streaming, steer, option chips

- **Session list**: `GET /api/sessions?project=&provider=`, provider
  filter chips mirroring iOS's "All agents"/per-provider chips sourced
  from `GET /api/chat/options`.
- **Transcript load**: `GET /api/session?project=&id=&provider=&before=&limit=`
  — already paged server-side (`limit` default 200, max 500) with ETag/
  `If-None-Match` support; the web client reuses both exactly as iOS
  does (a 304 short-circuits a re-fetch with no re-render).
- **Send + stream**: `POST /api/chat`. **The response is NDJSON over a
  chunked HTTP body, not SSE** — critically, this must be consumed via
  `fetch()` + `response.body.getReader()` + a line-splitting decoder,
  **not** the browser's native `EventSource` API. `EventSource` cannot
  set an `Authorization` header (browsers only let it send cookies),
  and this server deliberately has no cookie-based auth (section 4.6) —
  so a native-`EventSource` implementation would force the bearer token
  into the URL query string, which the server doesn't even support
  today and which is a real regression (tokens leak into server/proxy
  access logs, browser history, and `Referer` headers). `fetch()` +
  `ReadableStream` supports arbitrary headers and is the correct,
  already-proven-pattern match for this server's actual wire format
  (`agents.ChatEvent`, one JSON object per line).
- **Event types switched on** (mirroring `ios/Sources/ChatModels.swift`
  exactly): `hello`, `delta` (append), `message`/`assistant` (final,
  replaces streaming buffer), `thinking` (collapsible), `tool` /
  `tool_result` (paired by `tool_id`, expandable rows), `session`
  (adopt new id to resume), `result` (usage + end of turn), `confirm`
  (pauses for Allow/Deny → `POST /api/chat/decision`), `ratelimit`,
  `queued`, `accepted_mid_turn`, `plan`, `error`, `sidecar_*`. Unknown
  events are ignored (forward-compatible by contract, matching the
  Swift decoders' "degrade, don't blank" doctrine).
- **Steer**: while a turn streams and the session's `capabilities`
  array (on the `hello`/turn-start event) includes `mobile_steer`, the
  composer accepts a short correction sent via `POST /api/chat/steer`;
  only a 202 with a matching `id` is treated as accepted, exactly
  mirroring `MobileChatSteering.swift`'s honesty discipline (no silent
  retry on an unconfirmed correction).
- **Markdown/code rendering is XSS-safe by construction, not by
  sanitization** (section 4.5): a small hand-rolled markdown-to-Preact-
  VNode renderer (bold/italic/inline-code/fenced-code/links/lists/
  headers/blockquote — the subset agents actually produce) builds a
  VNode tree directly; it never calls `innerHTML` or
  `dangerouslySetInnerHTML`, so there is no HTML-string-parsing step
  for untrusted agent output to escape from, structurally matching how
  iOS gets this for free from `AttributedString(markdown:)` never
  touching a `WKWebView`.

### 2.6 Option chips (`options` / `options-multi`) — new work, not a parity gap

**Neither iOS nor the web page implements this today** — only the Mac
menubar does (`ChatTierRouting.swift`'s `optionBlocks`,
`ChatTranscriptDoc.swift`'s `optionChips`). The CLAUDE.md standing
directive requires every agent reply to emit tappable
` ```options `/` ```options-multi ` fences; the web client is well
positioned to be the SECOND client to honor them (after the menubar),
closing a real gap iOS also has.

Parsing mirrors the menubar's logic exactly: scan the message for a
fenced block whose info string is `options` or `options-multi`; one
option per line. `options` renders tap-to-send chips (tapping sends that
exact line as the next message, matching the "single choice" directive).
`options-multi` renders checkboxes plus a "Use N selected" button that
joins the checked lines and sends them together. No markdown is
interpreted *inside* an option line — it is sent verbatim, matching the
directive's "selectable options... never prose questions" intent.

### 2.7 Fleet: paged queue, kill

`GET /api/queue` today has **no server-side paging** and is the
single largest measured contributor to the 25-second first paint
(305KB, 4-9s per call). Section 3.4 proposes the server-side fix; this
screen consumes it: an "In flight" section (queued/planning/executing,
live-updating via the single poller) and a "Recent" receipts section
(paged, 20 per page, "Load more"), each receipt showing reason, relative
finish time, branch + diffstat, cost, and a "Review changes" link into
the Diff screen — matching `FleetView.swift`'s section split exactly.
Kill (single run or "Stop all") dispatches through `POST /api/dispatch`
with a confirmation dialog, same as iOS.

### 2.8 Diff viewer

`GET /api/run/diff?project=&branch=|run=`, already capped server-side
at 512KB. Render-performance translation of the "a scrolled region
renders as a document, never as a stack of composed rows" rule (CLAUDE.md):
the diff is rendered as **one syntax-highlighted text block per file**
(a single DOM text node with span-wrapped color runs, built once from
the diff text), not one `<div>`/row per line. This is the direct web
analog of the menubar's `DiffText.colorize` fix (229x measured) — N row
elements participating in layout is the expensive part on any
DOM-based UI, not just SwiftUI's. A long diff gets the same
line-count/byte cap discipline as the Mac client (truncate with a
banner + "view full diff" fallback, not an unbounded render).

### 2.9 Roadmap

Thin wrapper over `GET /api/roadmap` + `GET/POST /api/comments`, board
(kanban later/next/now/done) or list toggle, matching iOS and the
`webDashboardHTML` page's existing (and reasonable) `rmboard` rendering
— this is the one part of the current page worth porting forward
largely as-is, just re-skinned in the new component system.

### 2.10 Settings and pairing (web-native flow)

A browser **cannot scan a QR code with itself** the way a phone camera
can — section 4.2 defines a web-specific pairing entry (a browser
opens a pairing URL directly, rather than decoding a `commandem://`
deep link). Settings also shows: connected server URL, paired-device
list with revoke (reusing `DELETE /api/pair/current` for self, and a
read of the device list for "other devices" management — note: today's
`pair --list`/`--revoke` are CLI-only with no `/api/` equivalent for
listing *other* devices; this is a small, disclosed server gap to close
in P3, see section 7), theme selection (consuming `/api/themes`,
section 5.3), and a Web Push opt-in toggle (reusing the fully-shipped
`webpush.go` subscribe flow verbatim).

## 3. Data and performance

### 3.1 The one poller, with an in-flight guard and backoff

The entire P1 failure mode traces to one missing guard. The fix,
precisely:

```ts
class Poller {
  private inFlight = false;
  private backoffMs = 0;
  async tick(fn: () => Promise<void>) {
    if (this.inFlight) return;           // <-- the guard the bug lacked
    this.inFlight = true;
    try {
      await fn();
      this.backoffMs = 0;                 // success resets backoff
    } catch {
      this.backoffMs = Math.min(this.backoffMs ? this.backoffMs * 2 : 2000, 30000);
    } finally {
      this.inFlight = false;
    }
  }
}
```

One `Poller` instance for the whole app (not one per screen), driving a
single `status` signal and a single `queue` signal at a shared interval
(default matches the server's `refresh_ms`, same as today), with
`document.visibilitychange` pausing the interval entirely when the tab
is backgrounded (a PWA left open in a background tab should not keep
polling — this alone would have prevented part of the measured
overlap, since a backgrounded tab's timers can fire in bursts on
resume).

### 3.2 Stream endpoint: polling now, SSE-shaped evaluated for later

`internal/stream` already defines a stable NDJSON protocol
(`hello`/`snapshot`/`attention_enter`/`attention_leave`/`approvals`/
`monitor_snapshot`/`monitor_delta`/`error`) consumed today only by
`commandem stream`'s CLI stdout. A server-sent-events-shaped `/api/stream`
reusing `stream.Encoder` verbatim would let the Needs You screen update
on real deltas instead of a fixed poll interval — but it has the same
`EventSource`-can't-set-`Authorization`-header problem as chat
streaming (section 2.5), so it would need the same `fetch()` +
`ReadableStream` consumption, not the native `EventSource` API, and the
server would need to hold one long-lived connection per connected
browser tab (a new resource-management concern `commandem web` doesn't
have today: every other endpoint is request/response).

**Decision D5 (recommended): ship the disciplined poller in P1 (section
3.1); do not add `/api/stream` until there is a measured reason to.**
The poller with a guard + backoff + visibility-pause is simple, costs
nothing new server-side, and directly fixes the measured bug. A stream
endpoint is a real future option — `internal/stream` already being
reusable is a gift — but adding a persistent-connection code path to
`commandem web` before the simpler fix has even shipped and been
measured would be solving a problem that may not reproduce with the
guard in place.

```options
Poll with guard + backoff only, revisit SSE later if measured (recommended)
Build /api/stream (reusing internal/stream.Encoder) in this phase
```

### 3.3 Server-side paging and slimming (small, disclosed server changes)

| Endpoint | Today | Proposed change | Why |
|---|---|---|---|
| `GET /api/queue` | No paging; 305KB measured; embeds full `agents.Receipt` structs (gate evidence, diffstat, etc.) for the last 15 receipts | Add `?limit=&cursor=` for runs (default 20) and `?receipts_limit=` (default 10, summary fields only: id, project, reason, finished_at, cost, branch — NOT the full gate-evidence struct); add a `?summary=1` mode returning only per-phase counts for a lightweight badge | Directly fixes the measured 305KB/4-9s hot spot; iOS already renders a bounded "In flight" + paged "Recent" UI, so this doesn't regress iOS if iOS also adopts the params (non-breaking: old params absent = old unbounded behavior, so this is additive) |
| `GET /api/roadmap` | Full cross-project rollup + all mission/campaign cards, no cap observed | No change needed for P1; revisit only if a real project count makes this measurably slow (unlike `/api/queue`, no field in the evidence names this one) | Don't fix what wasn't measured broken |
| `GET /api/inbox` | 48h cutoff, no explicit count cap | No change needed for P1; it is already the deliberately-small "what needs you" surface by design | Already fit for purpose |
| `GET /api/session` | Already paged (`before`/`limit`) + ETag | No change | Already the right shape; reuse as-is |
| **New**: `GET /api/pair/devices` | Does not exist (`pair --list` is CLI-only) | Add a token-gated listing of paired devices (name, created, last-seen — never the token hash, matching `pair --list --json`'s existing non-leaking shape) | Needed for the Settings screen's device-management list (section 2.10); currently a real, disclosed gap between the CLI and the web/iOS surfaces |

All four additive changes are backward compatible (new optional query
params / a new GET route); none change an existing response shape, so
no `--json` contract breaks.

### 3.4 First-paint budget

**Target: first meaningful paint of the Needs You screen in ≤ 1.5s on a
warm server** (process already running, no cold-start, LAN/Tailscale
latency, no cellular). Composed of: ≤ 60KB critical JS/CSS (section
1.5) + one `GET /api/inbox` call sized by the (already-bounded) inbox,
not the queue. This replaces the measured ~25s baseline by removing
both causes at once: the overlapping-poll bug (section 3.1) and the
305KB queue payload the *old* page fetched unconditionally on load even
though Fleet wasn't the landing screen (the new IA, section 2.2, makes
Needs You the landing screen and defers `/api/queue` entirely until the
Fleet tab is opened).

### 3.5 Cached last-good state

Mirrors iOS's explicit pattern (`StatusView.load()`,
`FleetView.load()`: "keep stale data on a failed background poll, only
surface the error when there's nothing on screen yet"):

- In-memory signals hold the last-good payload per screen; a failed
  poll updates only an `error`/`stale` signal, never clears the data
  signal.
- `localStorage` holds a small, bounded snapshot (status + inbox only,
  not the full queue) written on every successful poll, read
  synchronously on app boot **before** the first network call resolves
  — so a reload shows the last-known state instantly instead of a blank
  loading screen, then reconciles when the live fetch returns. This is
  the direct answer to "cached last-good state for instant load."
- A `StalenessLabel`-equivalent component (iOS precedent) shows "updated
  Nm ago" wherever cached data might be stale, so the UI never silently
  claims freshness it can't back up — the honesty discipline, not just
  the caching mechanism.

### 3.6 Render-performance lessons translated to the web

| Mac/SwiftUI lesson (CLAUDE.md) | Web translation |
|---|---|
| Equatable child structs, never methods on the pane | Preact components with `useMemo`/signals reads scoped to the smallest subtree that actually changed; no component reads the whole `status` signal when it only needs one project's row |
| A scrolled region renders as a document, never a stack of composed rows | Diff viewer (section 2.8) and the Chat transcript's historical-message window both build one text block, not N row components; the transcript additionally **windows** to the last ~60 messages visible, with a "load earlier" expansion, matching `ChatTranscriptView.maxVisibleCount` |
| Per-message content folding (6000-char threshold) | Same threshold ported: a single oversized tool-dump or pasted file folds to a preview + "Show full message" toggle |
| A render path must never block (no XPC/subprocess/whole-file read in a body) | No synchronous `localStorage` read/write inside a hot render path beyond the one-time boot read (section 3.5); all `fetch()` calls are async and gated by the single poller |
| @AppStorage-style "every write invalidates everything" footgun | Signals are the direct fix: a `localStorage` write is NOT itself observed by components (unlike a blanket UserDefaults subscription) — only explicit signal reads re-render, so there is no equivalent footgun to guard against by construction |
| A row count is itself a cost (the diff pane regression) | Fleet's "Recent" receipts list and the Projects list use pagination (section 3.3) and a plain `<ul>`/CSS `content-visibility: auto` for off-screen rows rather than a virtualization library — "don't add a dependency for what CSS already does" at this list size (tens, not thousands, of rows per page) |

## 4. Security

### 4.1 Token storage

| Option | XSS exposure | CSRF exposure | Verdict |
|---|---|---|---|
| **`localStorage`** (today's behavior, kept) | JS-readable by any script on the page (an XSS bug reads it) | None — never auto-attached by the browser, so a foreign page can't trigger an authenticated request with it | Matches the existing, already-shipped iOS/Mac mental model of "a bearer token, not a cookie"; the real mitigation is reducing *what* can read it (strict CSP, section 4.4) and *what it's worth* if stolen (scoped tokens, section 4.3), not changing where it sits |
| `sessionStorage` | Same as localStorage | None | Worse UX for an installable PWA — cleared on tab close, defeats "stays signed in" |
| `IndexedDB` | Practically identical exposure to localStorage (still a JS-readable store) | None | No real security improvement over localStorage; adds async-API complexity for no payoff |
| HttpOnly cookie | Not JS-readable (real XSS mitigation) | **Reintroduces CSRF** — a cookie auto-attaches to any request from any origin, requiring a CSRF token on every mutating route, which this server deliberately does not have today (bearer-only is itself the CSRF mitigation, per the web-API audit: "the server relies entirely on bearer-token auth... itself a CSRF mitigation") | Trades one risk for another; not a strict improvement, and reopens a whole mitigation class (CSRF tokens, `SameSite` cookie attributes) this server never needed before |
| Web Crypto-encrypted localStorage | Defeats itself — the decryption key has to live somewhere JS can read it unprompted (there is no secure enclave in a browser tab), so an XSS bug that can read the encrypted blob can also read the key | None | Theater, not protection |

**Decision D6 (recommended): keep `localStorage`, same as today.**
Spend the security budget on reducing the token's attack surface and
blast radius instead: a strict CSP with no `'unsafe-inline'` script
(section 4.4) closes most realistic XSS vectors structurally, and
scoped read-only tokens (section 4.3) mean a stolen *browser* token is
never automatically a dispatch-capable one.

### 4.2 Pairing for the web (new flow — a browser can't scan its own QR)

Transport and the certificate pin carried by the pairing payload (owner
decision 2026-11-24) are specified in `docs/pairing-transport.md`.

iOS pairs via a `commandem://pair?u=&c=` custom-scheme deep link opened
by the Camera app. A **browser tab cannot be the thing scanning a QR
code shown on the same browser's screen** — the web client needs its
own entry, used from a *different* device's camera (typically the same
phone that will then use the web app, scanning a QR the Mac shows):

- `commandem pair` (unchanged) prints/shows a QR, but for a web target
  it should encode an **`https://` URL**, not a `commandem://` one:
  `https://<host>:7375/pair?c=<code>` (the existing `--url`/`--show-url`
  plumbing already resolves the right host). Scanning with any phone
  camera opens that URL directly in the default browser.
- The page at `/pair` (served from the same embedded bundle, a thin
  route with no auth) reads `?c=` from `location.search` **once**,
  immediately calls `POST /api/pair` with `{code}`, receives
  `{token, name, allow_dispatch}`, stores the token, and redirects to
  `/`. The code is single-use and already 5-minute-TTL server-side
  (`pair.go`), so this is a one-shot exchange, not persistent
  query-param auth — the token never lives in the URL after this one
  redirect, and the URL itself is never logged with meaningful
  lifetime value once the code is consumed.
- Manual fallback (no camera available): a Settings → "Add this device"
  flow with a text field for the URL + 9-digit code, mirroring iOS's
  manual-entry fallback and `pair.go`'s own printed manual-entry text.
- `commandem pair` gains no new flags for this — it already prints both
  a QR and the manual URL/code; only the **payload format** needs a
  web-reachable variant (`commandem pair --web` to force the
  `https://` QR encoding, or auto-detect: if `--agent`/target implies a
  browser vs the iOS app — simplest is an explicit `--web` flag,
  avoiding guesswork).

```options
Add `commandem pair --web` for an https:// QR payload (recommended)
Always encode both schemes in one QR (not standard QR behavior, drop)
Web pairing is manual-entry only, no QR path
```

### 4.3 Scoped pairing tokens (prerequisite for dispatch on the web)

The roadmap Mission note is explicit and this document treats it as a
hard constraint, not a suggestion: *"Security: same `--allow-dispatch`
gate; depends on scoped pairing tokens (read-only vs dispatch) before
dispatch ships to the web."* The reasoning, stated precisely: iOS
already ships with one all-or-nothing token (a stolen Keychain entry
requires physical device compromise or a jailbreak-class exploit); a
browser's token sits in `localStorage`, reachable by any successful XSS
bug on the page itself — a materially larger realistic attack surface
for the **same** blast radius today (today, `AllowDispatch` is one
server-wide boolean; a device token and the static token are
functionally interchangeable for every mutating route per the web-API
audit). Shipping full dispatch to a browser before narrowing that
blast radius would be a real regression in the floor this project
otherwise holds hard (CLAUDE.md's "no silent escalation" guardrail
doctrine, applied here to a new client surface rather than a new agent
capability).

**Design**: extend `Device` (`devices.go`) with a `scope` field
(`"read"` or `"dispatch"`), set by `pair --scope read|dispatch` at mint
time (default `read`, so pairing a new web device is read-only unless
explicitly elevated). Every mutating handler (`/api/dispatch`,
`/api/conduct/*`, `/api/approvals/decision`, `/api/inbox/decision`,
`/api/chat` when it would spend quota, `/api/chat/decision`,
`/api/chat/steer`) checks `s.cfg.AllowDispatch && device.Scope ==
"dispatch"` (the static `--token-file` token keeps today's behavior —
it is a deliberately trusted, operator-held credential, not a paired
device). The device list (section 3.3's new `/api/pair/devices`) shows
each device's scope so the Settings screen can surface it honestly.

**P1 consequence** (section 7): the web client's Needs You / Chat /
Fleet screens render fully, but every dispatch action (approve/deny,
kill, ack/snooze/open, send-a-chat-turn-that-spends-quota) is visible
with a disabled state and an explanatory message ("Approve from your
Mac or iPhone until scoped pairing tokens ship") **until** this Mission
lands, matching the roadmap note's explicit dependency. P2 turns
dispatch on once scoped tokens exist.

```options
P1 ships read-only (no dispatch) until scoped tokens land, per the roadmap note (recommended)
P1 ships full dispatch now via the existing all-or-nothing token, same exposure iOS already accepts
```

### 4.4 Content-Security-Policy

**None exists today** (confirmed by grep across every `web*.go` file).
Proposed header on every authenticated HTML/API response:

```
Content-Security-Policy:
  default-src 'self';
  script-src 'self';
  style-src 'self';
  img-src 'self' data:;
  connect-src 'self';
  base-uri 'none';
  frame-ancestors 'none';
  object-src 'none';
  form-action 'self'
```

No CDN, no inline `<script>`, no inline `<style>` attribute anywhere in
the shipped markup — so this is achievable with **no** `'unsafe-inline'`
and **no** nonce machinery. The one place this needs a precise note:
applying the `/api/themes` palette at runtime (section 5.3) via
`document.documentElement.style.setProperty('--cmd-accent', value)` is
**not** restricted by `style-src` without `'unsafe-inline'` — CSP's
style-src governs `<style>` elements, `style=""` HTML attributes, and
`cssText` assignment parsed from markup, not individual CSSOM property
mutations from already-trusted script. This is a real, slightly
non-obvious CSP nuance worth getting right once rather than reaching
for `'unsafe-inline'` out of caution later.

### 4.5 XSS-safe rendering of agent text and markdown

Covered in detail in section 2.5: a hand-rolled, allowlist
markdown-to-VNode renderer that never calls `innerHTML` is the
recommendation, because it is structurally safe (no HTML string ever
exists to sanitize or fail to sanitize) rather than safe-if-correctly-
configured (the DOMPurify-class alternative). **Alternative considered:**
`marked` (parser) + `DOMPurify` (sanitizer) — a well-trodden, heavily
audited pair, but two more dependencies against the dependency-averse
doctrine for a problem a ~150-line allowlist renderer already solves
for the actual subset of markdown agents produce (no raw HTML passthrough
needed, ever — agents don't emit `<script>` tags expecting them to
render, they emit it as an *attack*, which an allowlist renderer simply
has no code path to execute).

```options
Hand-rolled allowlist VNode renderer, no innerHTML ever (recommended)
marked + DOMPurify (two more dependencies, broader markdown coverage)
```

### 4.6 CSRF posture

Bearer-token-only auth (no cookies) is itself the mitigation, confirmed
unchanged by this design: a foreign page cannot read `localStorage`
across origins and cannot make the browser auto-attach an
`Authorization` header the way it auto-attaches cookies. This is also
*why* section 3.2 and 2.5 insist on `fetch()`-based streaming instead
of `EventSource`: `EventSource` could only authenticate via a
cookie or a URL query-string token, either of which would reintroduce
exactly the CSRF/token-leak surface this design otherwise avoids for
free. No CSRF token is added; none is needed while auth stays
bearer-only.

### 4.7 The `--allow-dispatch` gate, unchanged

The web client adds no new dispatch surface beyond what `/api/dispatch`,
`/api/conduct/*`, `/api/approvals/decision`, and `/api/inbox/decision`
already gate. Nothing in this design proposes a new mutating endpoint
beyond the two additive, disclosed changes in section 3.3 (queue paging
is read-only; the new `/api/pair/devices` listing is read-only).

### 4.8 No free-form shell, ever

Restated because it is the one invariant every surface in this project
shares: the web client has no terminal, no arbitrary-command input, and
no code path that could grow into one. Every action it can take is one
of the existing named, argv-validated `/api/dispatch` actions
(ack/snooze/open/run/stop/kill/enqueue) or a structured POST to a
purpose-built endpoint (chat, conduct, approvals, inbox decisions). This
matches CLAUDE.md's "a bearer token must not be a remote shell"
invariant verbatim.

## 5. Shared vocabulary with iOS/Mac

### 5.1 `contract/vocab.json` gains a third consumer, and a gap it should close

`contract/vocab.json` is already the tested source of truth for
attention buckets, agent phases, check/monitor statuses, and stream
event names, asserted against both a Go test and a Swift test. The web
client becomes a **third** consumer: `web/vocab.ts` is **generated**
(not hand-written) from `contract/vocab.json` as part of the same
`web/gen/main.go` step that runs esbuild (one generator, two outputs:
the bundled app and the vocab constants), with a Go test
(`TestWebVocabInSync`, same shape as `TestAgentSchemaInSync`) failing
the build if `web/vocab.ts` drifts from the JSON source — the third
leg of the existing "a rename on either side fails its test" contract.

One real gap this surfaces: **`agents.ChatEvent`'s `Event` field (the
NDJSON event-type strings section 2.5 switches on) is not currently in
`contract/vocab.json` at all** — today it's enforced only by a Go
doc-comment. Recommend adding a `chat_events` array to
`contract/vocab.json` as part of this work (a small, additive,
test-pinned change to an existing shared file, not a new contract
mechanism), so the web client's event-type switch is asserted the same
way every other wire enum already is, closing a drift surface that
predates this document.

### 5.2 Plain-language labels, not CLI strings

Every row, button, and status the current page renders as a raw CLI
string (`` `commandem nudge Exampleapp` ``, `<agent: killed>`) or an
unlabeled emoji becomes a plain-language label with an accessible name,
using the existing product vocabulary (`docs/design-531-commandem-
product-language.md`) rather than inventing new terms:

| Raw today | Web client label |
|---|---|
| `` `commandem nudge Exampleapp` to continue it `` | "Idle 8h since its last reply" + a labeled "Continue" button |
| `<agent: killed>` | "Run stopped" badge |
| `🔇` / `🕔` / `↗` icon buttons | "Mute", "Snooze", "Open" — icon **plus** visible/ARIA text label, never icon-only |
| Agent Queue / 227 runs dumped | "Fleet" screen, paged, each run's `task` field shown as its actual sentence, not a raw struct dump |
| Needs Attention / Active / Idle | "Needs You" (merged with inbox, section 2.2) / "Active" / "Idle" — matching the product-language table's "Needs You = Approvals, review, and blockers" entry exactly |

Every interactive control gets a real accessible name (`aria-label` or
visible text, never an icon alone) — directly answering the "unlabeled
emoji buttons" finding from the evidence capture, and a baseline
accessibility requirement independent of it.

### 5.3 `/api/themes` as the real, already-shipped design-token system

There is **no `tokens.json` file** anywhere in this repo today (checked
directly) — the "cross-medium unity" memory note describes a plan that
never shipped as a committed artifact. What **did** ship, and is the
actual cross-platform design-token system in production, is
`GET /api/themes` → `MobileTheme{background, foreground, accent,
status{good,warn,bad,info}, surfaces{base,surface,elevated,sidebar,
inset}}`, already consumed identically by iOS (`MobileThemePrefs.swift`)
and the Mac menubar (`AppTheme.swift`), both built on the same
Okabe-Ito colorblind-safe palette. The web client's CSS defines custom
properties (`--cmd-bg`, `--cmd-fg`, `--cmd-accent`, `--cmd-status-good`,
etc.) with static defaults matching the built-in theme, then
`document.documentElement.style.setProperty(...)` overrides them from
`GET /api/themes`'s response at boot and on theme change — the *exact
same* schema iOS and the Mac already render from, making this the
natural third platform for a system that already exists rather than a
new one to invent. The theme response is also cached (`localStorage`,
matching iOS's explicit "survives a temporarily unreachable Mac"
rationale) so a reload never flashes an unstyled default before the
real palette loads.

## 6. Testing

### 6.1 Headless-Chrome captures (the acceptance gate this document itself was triggered by)

`/tmp/cm-orch/webshot4.mjs` (the script that produced this document's
own evidence) is adapted into `scripts/web_capture.mjs` — zero npm
dependencies, raw Chrome DevTools Protocol over the `node:child_process`
+ WebSocket stdlib pattern already established by
`scripts/check_docs_findability.cjs`/`check_docs_voiceover.cjs` (both
dependency-free Node scripts already in this repo; Node itself is
already an optional, disclosed toolchain dependency, section 1.4). New
`make web-shots` target (naming matches `make snapshots`/
`make live-snapshots`):

- Captures at phone (390×844, dpr 3) and a desktop breakpoint (1280×800)
  over **seeded, hermetic, realistic-SCALE fixture data** (not the live
  production registry this document's evidence used — a committed e2e
  fixture shaped like it: dozens of projects, a paged queue with 50+
  runs, a populated inbox) so the capture is reproducible in CI and on
  any contributor's machine, matching the e2e harness's "hermetic by
  construction" doctrine.
- Asserts, via `performance.getEntriesByType('navigation')` /
  `PerformanceObserver` read through `Runtime.evaluate`, that first
  contentful paint of the Needs You screen is under the section 3.4
  budget — turning "first-paint budget" from a stated target into a
  measured, CI-gated number.
- Screenshots are compared against committed baselines the way
  `make live-snapshots` already documents eyeballing PNGs as the
  practice — a pixel-diff tool is **not** proposed here (another
  dependency for a check that is still best judged by a human or an
  agent looking at the PNG, per that harness's own stated doctrine).

### 6.2 e2e over real endpoints

Extends `test/e2e` (already builds the real `commandem` binary once,
already hermetic per-test HOME): new cases start `commandem web
--token-file ... --allow-dispatch` against a seeded registry in the
test's temp HOME, then drive the **real** `/api/*` surface with a plain
Go `net/http` client simulating exactly the calls the TS client makes
(status → inbox → a dispatch action → queue paging params → a chat
turn against the existing `COMMANDEM_CLAUDE_BIN` fake-claude seam
`TestWebChatLiveTurn` already established) — proving the server
contract, independent of whether the browser-side JS calls it
correctly (that's section 6.1's job).

### 6.3 Accessibility checks

Hand-rolled, in the same dependency-free style as
`check_docs_findability.cjs` rather than adding `axe-core` (a real,
well-regarded tool, but another npm dependency tree): a new
`scripts/check_web_a11y.cjs` drives the same CDP connection as
`web_capture.mjs` and asserts, over the DOM: every `<button>`/`<a>` has
an accessible name (text content or `aria-label`, never icon-only —
directly closing the "unlabeled emoji buttons" finding); landmark roles
(`main`, `nav`) are present; heading levels don't skip; focus order
through the Needs You screen's primary actions is sane (`Tab` traverses
in visual order, approvals-sheet focus traps correctly). **Alternative
considered:** `axe-core`, which covers materially more of WCAG and is
the industry-standard ruleset — recommend starting hand-rolled
(matching the project's existing Node-script pattern and keeping the
dependency count at zero) and revisiting `axe-core` specifically if the
hand-rolled checks prove to have real blind spots in practice.

```options
Hand-rolled a11y checks, matching check_docs_findability.cjs (recommended)
Add axe-core (new npm dependency, broader WCAG coverage)
```

### 6.4 Unit tests for the TypeScript layer

**Decision D7: `node:test` (Node's built-in test runner, zero
dependencies) over Vitest/Jest.** Test files are plain `.ts`,
transpiled by the same esbuild generator (a `--test-only` mode writing
to a scratch dir, never committed) before `node --test` runs them —
extending the "stdlib-first" doctrine to the JS side rather than
adopting a test-framework dependency for a layer that is, by design
(section 1.5's budget), small. Covers: the markdown-to-VNode renderer
(section 4.5, the actual security-relevant logic — this gets the
heaviest test weight), the option-chip parser (section 2.6), the Poller
guard/backoff state machine (section 3.1), and the vocab-generation
drift (section 5.1, via the Go-side `TestWebVocabInSync`, not a JS
test).

### 6.5 Drift guard

`TestWebClientDistInSync` (mirroring `TestAgentSchemaInSync` exactly):
rebuilds `web/dist` into a temp directory via the same generator and
byte-compares against the committed copy, failing the build if they
differ — the single guarantee that "the output committed" claim in
section 1.3 is a live contract, not a one-time snapshot that silently
rots. Wired into `make ci-local`; **not** into the git pre-commit hook
(it needs network on a cold module cache and is slow relative to
`gofmt`/`go vet`), matching this repo's existing "pre-commit is fast,
pre-push/CI is thorough" split.

### 6.6 CI wiring

All of the above (`web-client-build`, `web-client-verify` /
`TestWebClientDistInSync`, `web-shots`, `web-e2e`,
`web-client-typecheck`, `check_web_a11y.cjs`) fold into `make ci-local`
and server CI under the existing PR + manual-dispatch trigger posture
(CLAUDE.md: "Trigger posture: PR + manual only, NOT per-push to main").
No new trigger philosophy — the web client's checks are just more rows
in the same gate.

## 7. Phased build plan

Scope and ordering below matches the roadmap Mission note
(`m-ce3d2612`) verbatim: *"P1 shell + Needs-you inbox + approvals +
status; P2 chat read/send with streaming + queue with kill + diff; P3
roadmap, pairing, push, install."*

### P1 — Shell, Needs You, status (read-only dispatch)

**Ships:** `web/` scaffold (section 1.3), esbuild generator + drift
guard, the single disciplined poller (3.1), Needs You screen (merged
inbox + attention, 2.2/2.4) with dispatch actions **visible but
disabled** pending scoped tokens (4.3), Projects screen, CSP (4.4),
plain-language labels (5.2), `/api/themes` wiring (5.3).

**Server changes:** none required to ship (uses existing `/api/status`,
`/api/inbox`); the queue-paging and `/api/pair/devices` changes (3.3)
land in P1 too since they're small and unblock P2 immediately after.

**Deletes:** `webDashboardHTML` and its inline JS (`web_ui.go`) —
removed wholesale at P1 ship, not patched incrementally; it is a
different delivery mechanism (a Go string vs an embedded SPA), not an
evolution of the same code. `webManifestJSON`, `webServiceWorkerJS`
(push + notificationclick handlers) are **kept and reused as-is** — already
correct, already shared with the push flow, no reason to rewrite them. The
icons are no longer drawn at runtime: the Commandem robot PNGs live in
`web/icons/` and are embedded (`web_icons.go`).

**Acceptance:**
- `make web-shots` passes the section 3.4 first-paint budget over the
  seeded fixture (phone + desktop).
- `TestWebClientDistInSync`, `TestWebVocabInSync`,
  `TestGoInstallExcludesWebBuildTooling`, the bundle-budget test (1.5)
  all green.
- `make web-e2e`: status/inbox render correctly over real endpoints in
  a hermetic HOME.
- `check_web_a11y.cjs` passes on the Needs You and Projects screens.
- Manual: `go install github.com/CommandemAI/commandem/cmd/commandem@latest`
  from a clean `$GOPATH` with Node **not installed** still succeeds and
  serves the new page.

### P2 — Chat, Fleet (dispatch live), Diff

**Ships:** Chat screen with NDJSON streaming + steer + option chips
(2.5, 2.6 — new work, not just parity), Fleet screen with paged queue +
kill (2.7), Diff viewer (2.8). **Scoped pairing tokens Mission
(`m-a74357c0`) must have landed first** — this phase is where the
disabled dispatch buttons from P1 turn on, gated on `device.Scope ==
"dispatch"` (4.3).

**Acceptance:**
- `make web-shots` extended to the Chat and Fleet screens (streaming
  capture: assert the transcript updates within one NDJSON flush of a
  fake-claude turn, reusing the `COMMANDEM_CLAUDE_BIN` e2e seam).
- `make web-e2e`: a scoped read-only token gets 403 on every mutating
  route it hits (the table test the scoped-tokens Mission's own
  acceptance criterion already specifies); a scoped dispatch token
  succeeds on the same routes.
- `check_web_a11y.cjs` passes on Chat (focus management through a live
  `confirm` approval card) and Fleet (kill confirmation dialog).
- Option-chip `node:test` unit tests green (single-select and
  multi-select, including the "Use N selected" join behavior).

### P3 — Roadmap, pairing, push, install

**Ships:** Roadmap screen (2.9, largely porting the existing `rmboard`
logic), web-native pairing (`pair --web`, the `/pair` exchange route,
4.2), Web Push opt-in toggle in Settings (reusing the fully-shipped
`webpush.go` flow), and PWA install affordances (an explicit
"Install Commandem" prompt using the `beforeinstallprompt` event on
Android/desktop Chrome, and documented manual "Add to Home Screen"
instructions for iOS Safari, which doesn't support
`beforeinstallprompt`).

**Acceptance:**
- `make web-shots` covers Roadmap.
- `make web-e2e`: the `/pair` web-pairing exchange round-trips a real
  code through `POST /api/pair` and lands a usable token.
- A real Android phone installs the PWA via the browser's install
  prompt and receives a Web Push notification on an attention-enter
  event — the Android-parity claim this whole Mission exists to make,
  verified physically, matching the discipline
  `design-508-ios-pairing-deep-link` (internal, not in this repo) used for iOS's own Camera
  deep link ("phase 349 remains open until a real iPhone...").

## Open questions for the owner

```options
Needs You first, Projects/Status second (recommended — matches the roadmap Mission note)
Match iOS exactly: Status first, Review (inbox) last
```

```options
Preact + TypeScript + signals (recommended stack)
Lit (Web Components, Shadow DOM)
Svelte (smallest shipped code, second compiler dependency)
No-framework TypeScript + Web Components (zero runtime, most DIY)
```

```options
P1 ships read-only (no dispatch) until scoped pairing tokens land, per the roadmap note (recommended)
P1 ships full dispatch now via the existing all-or-nothing token, same exposure iOS already accepts today
```

```options
Keep TypeScript, type-check via Node only in CI/ci-local (recommended)
Keep TypeScript, also require tsc locally via a new pre-commit hook
Drop TypeScript, plain JS + JSDoc (tsc still needed for checking)
Drop TypeScript and type-checking entirely
```

```options
Hand-rolled allowlist markdown renderer + hand-rolled a11y checks, zero new deps (recommended)
Add DOMPurify for markdown and axe-core for a11y (two more dependencies, broader coverage)
```

```options
Confirm the bundle budget numbers in section 1.5 (60KB critical / 250KB full, recommended)
Tighten the budget further before P1 ships
Loosen the budget; it's blocking real functionality
```
