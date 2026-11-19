# Remote MCP endpoint: design + threat model (D4 step 1, M5)

Status: **design + threat model only -- no server code in this document's
scope.** Per the owner's strict sequencing (Agent Builder design doc,
section 4.3, decision D4, 2026-10-15): design+threat-model doc first, THEN a
dedicated security audit against this document, THEN the read-only build.
This document is step 1. Nothing here authorizes step 2 or step 3; the audit
is a separate, later engagement, and the build does not start until that
audit's findings are closed.

Mission: `m-ad137ec2`, task `t-0c9f9c56` (maps to `t-1f4d49eb` / M5 in
section 8 of `docs/design-agent-builder.md`).

## 0. Scope discipline (read before the rest of this doc)

D4's decision text is specific and this document does not widen it:

> The build starts READ-ONLY (status, memory/recall, board read) with scoped
> per-agent tokens, behind the existing `--allow-dispatch` ceiling. A mutating
> tool is explicitly out of this decision and needs its own, later, second
> review.

So the exposed surface in this design is **exactly three tool families --
`commandem_status`, `commandem_recall`, `commandem_board` (read only) -- and
nothing else**, not the full stdio default read-only set (section 4.2 of the
Agent Builder doc lists ~15 tools: status, projects, roadmap, board, recall,
search, context, health, activity, repos, skills, tokens, stalled, inbox,
saturate, measure). Widening to any of those, or to resources/prompts beyond
the two named below, is a scope decision for a LATER revision of this
document reviewed the same way a mutating tool is -- not something an
implementer should silently fold in because "it's already read-only and
already exists on the stdio server." The stdio server's existing allowlist
machinery (`mcp_allowlist.go`) is reused for *mechanism* (project clamp,
D10 recall scope); it is NOT reused for its *tool set*.

## 1. Goal

Managed Agents (Anthropic's hosted agent-session product, section 5 of the
Agent Builder doc) runs the agent loop on Anthropic's infrastructure, not
the owner's Mac. Its MCP connector only speaks to a server reachable over
HTTP (`mcp_servers: [{type: "url", name, url}]`) -- it cannot spawn a local
`commandem mcp` stdio subprocess the way Claude Code, Codex, or Gemini CLI
do when running on the owner's own machine (section 4.1).

So a cloud-hosted Managed Agent session that wants to orient itself against
the owner's fleet -- "what's the status of this repo", "what have I (or
another agent) learned about this problem before", "what has another
project left on the board for me" -- has **no path in today** unless
commandem exposes an HTTP MCP endpoint. Without this, M5/D4's answer for
every Managed Agent session is "the commandem MCP server is omitted with a
warning" (the current interim behavior, `t-11ba2812`, already shipped). This
document designs the endpoint that removes that gap, for exactly the
read-only slice D4 authorized.

This is **not** a bid to make commandem a general-purpose public API. It is
one endpoint, gated behind the owner's own `--allow-dispatch` posture
decision, serving a owner-scoped, per-token-restricted slice of read-only
data to agents the owner has personally configured to reach it.

## 2. Exact surface exposed remotely

### 2.1 Tools

| Tool | Behavior over `/mcp` | Notes |
|---|---|---|
| `commandem_status` | Same body as the stdio tool, clamped to the token's project set (reuses `mcpClampSnapshotProjects`) | Fleet-wide git/check/PR detail -- the richest single tool, which is why it's clamped even though its stdio schema carries no `project` field |
| `commandem_recall` | Same body, clamped per D10 (reuses `mcpClampRecallResults`) | See 2.3 -- the remote endpoint does **not** get a wider-than-fleet-wide default; if anything it should default NARROWER (8.2) |
| `commandem_board` | Same body, clamped to messages addressed to/from an allowed project or broadcast to `all` (reuses `mcpClampByProjectField`-style filtering already in the stdio tool) | **Read only.** `commandem_board_post` (the write half) stays hard-excluded, same as the stdio server's `mcpHardExcludedTools` |

Every other tool -- `commandem_open` (dispatch), every `plugin_*` tool
(execution), `commandem_monitor` (outbound HTTP + writes), `commandem_approvals`,
and every tool in the stdio server's wider default set (search, context,
health, activity, repos, skills, tokens, stalled, inbox, queue, saturate,
measure, projects, roadmap, swarms) -- is **absent from `tools/list` and
refused `-32601` from `tools/call`** on this transport, full stop, not
merely "not named in `--tools`". This is enforced by a SEPARATE allowlist
constant from the stdio server's (`mcpRemoteDefaultTools`, section 5.1),
specifically so a future stdio-side addition to the default read-only set
(e.g. a hypothetical `commandem_search` promotion) does not silently widen
the remote surface too -- the two allowlists must be able to diverge, and
diverge by DEFAULT (remote starts narrower).

### 2.2 Resources

Only `commandem://status` and `commandem://memory` are listed and
readable. Every other resource (`commandem://projects`, `commandem://roadmap`,
`commandem://roadmap/<project>`, `commandem://recipes`, `commandem://skills`,
`commandem://swarms`) is absent from `resources/list` and refused
(`resources/read` reports it exactly like an unknown URI -- no distinguishing
"forbidden" response, matching the stdio server's existing non-oracle
behavior for an excluded project).

There is deliberately **no `commandem://board` resource** today (the stdio
server doesn't have one either -- board is tool-only), so there's nothing to
additionally exclude there.

### 2.3 Prompts

**None.** The recipe-library-as-prompts primitive (section 4.1/CLAUDE.md) is
entirely absent from this transport in v1. A recipe prompt renders with real
repo context (cwd, live git diff/status) -- that's strictly more context
exposure than "status/recall/board", and the Agent Builder doc never named
prompts as part of D4's read-only slice. `prompts/list` returns an empty
array; `prompts/get` refuses everything with `-32601`. Revisit only as part
of a later, explicit scope-widening revision of this document.

### 2.4 Recall (D10) on the remote transport

D10's resolution order (CLAUDE.md "How commandem recall scope works",
Agent Builder doc section 4.2) names the agent-definition `projects`
override as a precedence layer ABOVE the global `recall_scope` preference.
For the remote endpoint, the analogous per-token project set plays that
role: a remote token minted with `--projects acme-api,acme-web` clamps
`commandem_recall` to exactly those two projects plus untagged lessons
(`mcpClampRecallResults`/`mcpProjectOrUntaggedAllowed`, reused verbatim from
the stdio implementation), never fleet-wide, regardless of what the global
`recall_scope` preference says locally -- **the same "explicit per-call /
per-definition override beats the global preference" rule**, just applied at
mint time instead of call time, because there is no interactive `--scope`
flag on this transport.

**Open question (8.2 below): should a remote token be allowed to mint with
`--projects "*"` (fleet-wide) at all**, given the token leaves the owner's
machine and is stored in Anthropic's vault (section 6, finding T2)?

### 2.5 What never changes

- The hard floor (`mcpHardExcludedTools`, plugin-prefix matching) is
  identical on this transport -- reused code, not reimplemented.
- `AllowTool` is still the protocol-boundary gate (`internal/mcp`'s
  `Handlers.AllowTool`), not a check inside a tool body.
- A remote token is **always** scoped (no "unrestricted" remote token in
  v1 -- see 5.1's `allTools`/`allProjects` discussion). The stdio server's
  "`--tools`/`--projects` both empty means unrestricted" default-open
  behavior is INVERTED here: the remote endpoint's default, with no
  per-token scope recorded, is to refuse the request, not to serve
  everything. Fail-closed on a missing scope record, where the stdio
  server fails open on absent flags (that asymmetry is intentional: stdio
  is launched locally by a client the owner already trusts to have picked
  the right flags; the remote endpoint is reachable from Anthropic's
  network and must not have an "unconfigured means open" state).

## 3. Transport and auth

### 3.1 Transport: Streamable HTTP, request/response only

Per the MCP specification revision **2025-06-18**
(`https://modelcontextprotocol.io/specification/2025-06-18/basic/transports`,
fetched 2026-10-21 for this document), the Streamable HTTP transport
requires a single endpoint path supporting POST and GET. Managed Agents'
own "Supported MCP server types" reference
(`https://platform.claude.com/docs/en/managed-agents/reference`, fetched
2026-10-21) confirms: *"The server should support the MCP protocol's
streamable HTTP transport; servers that only support the deprecated SSE
transport still work through an automatic fallback."*

commandem implements the **minimal legal subset**:

- `POST /mcp` -- every JSON-RPC request/notification/response from the
  client. Because every exposed tool body here is a fast, synchronous,
  local read (no LLM call, no subprocess, no network fetch -- 2.1 excludes
  everything that isn't), the server answers with `Content-Type:
  application/json` and a single JSON object, never opening an SSE
  stream. The spec permits this explicitly ("the server MUST either
  return `Content-Type: text/event-stream` ... or `application/json`").
  This avoids building and testing a second (SSE) response path for a
  tool set that never needs to stream.
- `GET /mcp` -- answers `405 Method Not Allowed` ("indicating that the
  server does not offer an SSE stream at this endpoint" -- spec's own
  wording for exactly this case). commandem has no server-initiated
  message to push (no sampling requests, no server-to-client
  notifications), so there's nothing a GET stream would carry.
- `DELETE /mcp` -- answers `405` (session termination is a no-op here
  too; see 3.2 on why this server is deliberately stateless).
- `Mcp-Session-Id` -- **not issued.** Section "Session Management" makes
  session IDs optional (`MAY` assign one). commandem's tool bodies are
  stateless reads keyed only by the bearer token's own scope (2.4), so
  there is no server-side session state to key by an ID, and skipping it
  removes an entire class of session-fixation / session-ID-leak concerns
  (6, finding T1) for free.
- `MCP-Protocol-Version` header -- validated per spec: a request with an
  unsupported value gets `400`. `internal/mcp.NegotiateProtocol` already
  implements the fallback-to-latest logic for `initialize`; this adds the
  symmetric check on every SUBSEQUENT request's header, which the stdio
  transport (a single long-lived process, one negotiation at startup)
  never needed.
- **Origin header.** The spec's security warning #1 ("Servers MUST
  validate the `Origin` header... to prevent DNS rebinding attacks") is
  aimed at a transport a browser might reach directly. Anthropic's
  Managed Agents backend makes a server-to-server HTTPS call and will not
  send a browser-shaped `Origin` header at all; commandem's rule is:
  **no `Origin` header -> allowed; an `Origin` header present and not
  matching the server's own configured public hostname -> `403`.** This
  costs nothing for the real (server-to-server) traffic and closes the
  one path a LAN browser could otherwise use to reach the endpoint via a
  rebound DNS name. The spec's warning #2 ("bind only to localhost when
  running locally") does not apply: this endpoint's entire purpose is to
  be reached from outside the LAN (3.3), so it rides the same
  `0.0.0.0:7375` bind `commandem web` already uses, under the same
  disclosed-exposure doctrine as the rest of that server.

### 3.2 Why this is a NEW token class, not a `pair` device or the static web token

Three existing credential shapes in the codebase, and why none fits
unmodified:

1. **The static `--token-file` token** (`web.go`): one shared secret, full
   server power, no per-agent scoping. Minting a Managed-Agents-reachable
   credential from this would hand a cloud session the SAME power as the
   owner's own phone -- including every other mutating route once
   `--allow-dispatch` is on. Wrong shape entirely.
2. **Pair devices** (`devices.go`): closer -- hash-only storage, per-device
   revocation, a `scope` field. But a device's scope is binary
   (`read`/`dispatch`) and carries no project set or tool allowlist; it
   was designed for a human's phone that should see the WHOLE fleet in
   read mode, not a cloud agent that should see a NAMED SLICE of it.
3. **The stdio server's `--tools`/`--projects` flags** (`mcp_allowlist.go`):
   the right SHAPE of restriction (tool set + project set), but they are
   process-launch flags with no token/auth concept at all -- the stdio
   transport's security boundary is "whoever can spawn the subprocess",
   which doesn't exist over HTTP.

So this design is a **fourth, new credential store** --
`mcp_remote_tokens.json` under the support dir -- that borrows (3) for its
scope SHAPE and (2) for its storage/revocation MECHANISM:

```go
type RemoteMCPToken struct {
    Name      string    // owner-chosen label, e.g. "bug-hunter-managed"
    TokenHash string    // sha256 hex, same primitive as devices.go
    Projects  []string  // lowercased project names; ["*"] = fleet-wide (8.2)
    Tools     []string  // subset of mcpRemoteDefaultTools; empty = the full default three
    Created   time.Time
    LastSeen  time.Time // own file, same device_lastseen.json pattern (race avoidance)
    Revoked   bool      // or just remove the entry; TBD at build time
}
```

Minted via (naming TBD at build time, see open question 8.1):

```
commandem mcp remote add <name> --projects p1,p2 [--tools status,recall,board]
commandem mcp remote ls [--json]
commandem mcp remote revoke <name>
```

`add` prints the raw token **once**, to stdout, like minting any other
API-shaped secret (`fleet add --token`, the pairing QR's one-time code) --
never re-derivable, never re-displayed, only the hash persists. There is no
QR/scan flow here (unlike `pair`): the owner is pasting this token into
Anthropic's Console as a `static_bearer` vault credential (section 4), a
manual cross-product step with no commandem-side automation possible or
desirable.

### 3.3 Reachability

Unchanged from section 4.3 of the Agent Builder doc: Anthropic's hosted
session must reach the endpoint over the public internet (or Anthropic's
own **MCP tunnels**, see 3.5), which means exposing `commandem web`
publicly via Tailscale Funnel or a Cloudflare Tunnel (or the owner's own
reverse proxy). That remains **the owner's posture decision to make
per-deployment**, not something this design or its eventual implementation
automates. The endpoint rides the same `0.0.0.0:7375` listener `commandem
web` already binds; it adds no second port or process.

### 3.4 Gated behind `--allow-dispatch`, even though it is read-only

This looks backwards -- why gate a *read-only* endpoint behind the flag
that otherwise means "allow mutation"? Two reasons, both already implicit
in the Agent Builder doc's wording ("behind the existing `--allow-dispatch`
ceiling") and worth making explicit here:

1. **`--allow-dispatch` is really "I am exposing more than passive local
   status beyond this machine"**, and it already gates the token-length
   floor (`webDispatchTokenLen`, 32 chars) and the plaintext-LAN warning.
   `commandem_recall`/`commandem_status`/`commandem_board` carry
   cross-project memory and fleet-wide repo/check/PR state -- exactly the
   SOVEREIGNTY concern section 4.3 names ("search, context and recall
   would send code and cross-project memory to a hosted agent... it must
   be per-project and disclosed"). Read-only is not the same as harmless
   when the data is this broad.
2. It composes with the EXISTING floor rather than inventing a new one:
   an owner who has never typed `--allow-dispatch` has made no decision
   about exposing fleet data outward at all, and this endpoint should not
   be the first thing that silently changes that.

### 3.5 Token audience binding, and what this design can and cannot claim

The MCP spec's authorization section (same 2025-06-18 revision,
`.../basic/authorization`, fetched 2026-10-21) describes a FULL OAuth 2.1
flow with RFC 8707 resource-indicator audience binding, and states plainly
that **authorization is OPTIONAL for MCP implementations**
("Implementations using an HTTP-based transport SHOULD conform... "). This
design does **not** implement OAuth 2.1 -- no dynamic client registration,
no PKCE, no authorization server. commandem uses a static, opaque bearer
token, the same primitive `pair` devices and the stdio allowlist already
use, per the dependency doctrine ("no SDK, stdlib-first") and because a
single-owner, single-endpoint deployment has no multi-tenant audience
problem an OAuth flow would solve.

What the spec's **token-passthrough prohibition** does bind us to,
independent of OAuth:

> *"MCP servers MUST NOT accept or transit any other tokens... The MCP
> server MUST NOT pass through the token it received from the MCP
> client."*

This is satisfied **by construction, not by a check**: none of the three
exposed tool bodies (`commandem_status`, `commandem_recall`,
`commandem_board`) makes any outbound authenticated call using the inbound
bearer token, or any token at all -- they read `registry.Load()`,
`memory.Search`, and `board.Read()` off local disk. There is no "downstream
service" for a passed-through token to reach. This is recorded here as an
explicit **design invariant to test** (6, finding T6; "the exposed tool set
never performs outbound network I/O" is really the same invariant as 2.1's
hard exclusion of `monitor`/`open`/`plugin_*`, restated for this specific
spec requirement).

**Anthropic-side audience binding, honestly scoped.** Because our token is
an opaque string (not a JWT), commandem itself cannot cryptographically
verify an "audience" claim the way RFC 8707 describes. What DOES bind the
token to this one endpoint is Anthropic's own `static_bearer` vault
credential model (`https://platform.claude.com/docs/en/managed-agents/vaults`,
fetched 2026-10-21): a credential is keyed by `mcp_server_url`, normalized
(scheme/host lowercased, default port and trailing slash stripped) and
matched EXACTLY against the `url` declared in the agent's `mcp_servers`
entry at session runtime -- "if none matches, the connection is attempted
unauthenticated." This is a real binding, but it is **Anthropic's matcher
enforcing it, not ours**, and it is coarser than RFC 8707's cryptographic
audience claim: it binds "this token is sent only when the agent's
declared MCP server URL matches," not "this token's own bytes assert the
intended recipient." The residual risk this leaves (any session in the
SAME Anthropic workspace whose agent declares a matching URL can trigger
the SAME credential being sent) is recorded as finding **CD1** in the
threat table (6).

## 4. The vault credential, concretely

What the owner actually does, end to end, once this ships:

1. `commandem mcp remote add bug-hunter-managed --projects acme-api` -- 
   mints a token scoped to one project, the three default tools.
2. In the Anthropic Console (or API): create a vault, add a
   `static_bearer` credential with `mcp_server_url` set to the commandem
   endpoint's public URL (e.g. `https://mac.example.ts.net/mcp`) and
   `token` set to the value from step 1.
3. Declare the MCP server on the relevant agent definition:
   `mcp_servers: [{type: "url", name: "commandem", url:
   "https://mac.example.ts.net/mcp"}] 0 mcp_toolset` tool
   entry (both required per the MCP connector doc -- "the API rejects
   agent definitions with unreferenced servers or dangling toolsets").
4. At session creation, pass that vault's id in `vault_ids`. Anthropic
   injects the bearer token at connection time; commandem never sees or
   stores anything about the vault itself, only the bearer token it
   issued in step 1 arriving on a real request.

Section 1.3/5.2 of the Agent Builder doc (the `--export --to managed-agents`
path) is the natural place a FUTURE unit wires step 3 automatically from a
local `commandem.agent` definition -- out of scope for this document, noted
so an implementer doesn't invent a second, inconsistent mechanism later.

## 5. Implementation plan: testable units with red controls

Each unit below states the files it would touch, and a test that must FAIL
against a naive/stub implementation before the real one makes it pass
(the project's "red-before-green" convention). **None of these units may
start until the dedicated security audit against this document (section
0's sequencing) has run and its findings are closed.**

### 5.1 Unit R1: the remote allowlist is a DISTINCT, narrower constant

Files: `cmd/commandem/mcp_remote.go` (new).

```go
var mcpRemoteDefaultTools = map[string]bool{
    "commandem_status": true,
    "commandem_recall":  true,
    "commandem_board":   true,
}
var mcpRemoteDefaultResources = map[string]bool{
    mcpURIStatus: true,
    mcpURIMemory: true,
}
```

Red test: `TestMCPRemoteSurfaceNeverExceedsStdioDefault` asserts
`mcpRemoteDefaultTools` is a (possibly-equal, never-superset) subset check
is wrong -- invert it: assert `mcpRemoteDefaultTools` is a subset of
`mcpProjectClampAwareTools` (every remote tool must ALSO be stdio
project-clamp-aware; reusing clamp code on a tool nobody taught to filter
would be the exact hole `mcpProjectUnclampedTools` already guards against
on stdio) AND is NOT the full stdio default set (`len(mcpRemoteDefaultTools)
< len(stdio default read-only set)`), failing red against a stub that
copies the stdio list wholesale, passing once the deliberately-narrower
three-tool map above exists.

### 5.2 Unit R2: the remote token store

Files: `cmd/commandem/mcp_remote_tokens.go` (new; mirrors `devices.go`'s
shape: hash-only storage, schema-version ceiling, `store.WriteAtomic`,
`store.QuarantineCorrupt` on read).

Red tests (mirroring `devices_test.go`'s existing patterns almost exactly):

- `TestRemoteTokenHashOnlyStorage`: after `mcp remote add`, the raw token
  string must not appear anywhere in `mcp_remote_tokens.json` on disk
  (grep the written bytes for the known plaintext token; fails red
  against a naive "just json.Marshal the struct with the raw token"
  implementation).
- `TestRemoteTokenRevokeTakesEffectWithoutRestart`: mint, authenticate
  once (succeeds), revoke, authenticate again with the SAME token
  (must fail) -- the same mtime-reload pattern `deviceAuther.reloadLocked`
  already proves for `pair --revoke`.
- `TestRemoteTokenMissingScopeFailsClosed`: a request bearing a token not
  present in the store at all gets `401`, never falls through to any
  "unrestricted" default -- the explicit INVERSION from the stdio
  server's fail-open-on-no-flags behavior (2.5's last bullet). Fails red
  against code that reuses `mcpAllowlistFromFlags`'s "both empty means
  nil/unrestricted" logic unmodified.

### 5.3 Unit R3: the Streamable HTTP transport adapter

Files: `cmd/commandem/web_mcp.go` (new, per the Agent Builder doc's own
section 8 M5 row, which already named this filename).

This unit's core design task is extracting a **single-request** dispatch
primitive from `internal/mcp`, since `mcp.Serve` today is a stdio read-loop
over an `io.Reader`/`io.Writer` pair, not a one-shot request/response
function an HTTP handler can call per POST. The unexported `dispatch`
function in `internal/mcp/mcp.go` already does the right thing internally
(it's framework-agnostic: takes a `Request`, `Handlers`, fills a
`*Response`) -- this unit exports a thin wrapper
(`mcp.HandleRequest(ctx, body []byte, h Handlers) *Response`, or similar)
that `mcp.Serve`'s stdio loop and this new HTTP handler both call, so the
protocol logic is still written exactly once.

Red tests:

- `TestWebMCPEndpointRequiresBearerAuth`: POST with no `Authorization`
  header -> `401`, same `WWW-Authenticate` header shape as the rest of
  `web.go`'s auth gate.
- `TestWebMCPEndpointRejectsGETWithout405`: GET /mcp -> exactly `405`,
  never `200`/SSE (closes the "accidentally started streaming" failure
  mode cheaply, since there is genuinely nothing to stream).
- `TestWebMCPEndpointHonorsRemoteAllowlistNotStdioOne`: a token scoped to
  `--tools status` only must get `-32601` calling `commandem_recall` over
  THIS transport, even though the exact same project's stdio server
  (unflagged) would allow it -- proves the two allowlists are wired
  independently, not through a single shared mutable global (the stdio
  server's `activeMCPAllowlist` is explicitly process-global and singular;
  this unit must NOT reuse that variable for the HTTP path, or a
  concurrent stdio invocation and an HTTP request in the same process
  would stomp each other's scope).
- `TestWebMCPEndpointRejectsMismatchedOrigin`: a request with
  `Origin: https://evil.example` (server's own public hostname is
  something else) -> `403`; a request with NO `Origin` header at all
  (the real Anthropic traffic shape) -> proceeds normally.
- `TestWebMCPEndpointGatedByAllowDispatch`: server started WITHOUT
  `--allow-dispatch` -> `/mcp` refuses every request (403, distinct
  message from the device-scope 403 in `web.go`), even with a perfectly
  valid remote token -- proves 3.4's gate is checked independently of
  bearer auth succeeding.

### 5.4 Unit R4: no token passthrough (design invariant from 3.5, made a test)

Files: a new `TestWebMCPToolsNeverMakeOutboundCalls` (likely in
`cmd/commandem/web_mcp_test.go`), using the project's existing pattern of
pointing `http.DefaultTransport`/`os/exec`'s lookup path at a canary that
fails the test if invoked, run through all three exposed tool bodies with
varied arguments. Mirrors the pattern `autopilot`'s denylist tests already
use ("fails if ever invoked").

### 5.5 Unit R5: `mcp remote add/ls/revoke` CLI surface

Files: `cmd/commandem/mcp_remote.go` (flags), `cmd/commandem/cobracmd.go`
(wiring), `test/e2e/mcp_remote_test.go`.

e2e: `add` prints a token once and never again on a second invocation of
`ls`; `ls --json` never includes a raw token or its hash; `revoke` followed
by a direct `authenticate()`-level check (not just CLI-level) confirms the
token is dead. Self-gate: `add`/`revoke` refused under
`COMMANDEM_AGENT_RUN=1`/`COMMANDEM_PLUGIN=1`, the same self-escalation class
as `fleet add --kind managed-agents` and `acp add` (CLAUDE.md's "Scope
evolution" section already states the precedent: minting a new
spend/reach-capable credential is a self-escalation, not an
observe/stage-dispatch action -- a remote MCP token is exactly that class
of credential).

## 6. Threat model

Format matches `docs/plugin-security.md`'s honest-claims convention: every
row states what is ACTUALLY enforced, not what sounds reassuring.

| # | Asset | Attacker | Vector | Mitigation | Residual risk | Test that would prove it |
|---|---|---|---|---|---|---|
| T1 | Remote bearer token | Anyone who can read Anthropic's vault storage, or intercepts it in transit before it's pasted into the Console | Token theft at rest (devices.json-equivalent) or in transit (owner copy/pastes it once) | Hash-only storage (R2); HTTPS required for the public endpoint (3.3, owner's own TLS termination, Tailscale/Cloudflare); per-token revocation (R2); scoped to one project set + 3 tools, bounding blast radius of a stolen token | A stolen token grants read access to its scoped project's status/recall/board for as long as it's unrevoked. No short-lived/rotating tokens in v1 (unlike OAuth access tokens, which the spec recommends be short-lived) -- this is a real gap vs. the spec's own recommendation, disclosed rather than hidden | `TestRemoteTokenRevokeTakesEffectWithoutRestart` (5.2); manual: confirm a captured token stops working within one request after `revoke` |
| T2 | Session/credential state in Anthropic's vault | A workspace member with API-key access to the SAME Anthropic workspace, who did not mint the token | Vaults are WORKSPACE-scoped ("any API key with workspace access can reference them when creating a session" -- vaults.md, fetched 2026-10-21) | None at commandem's layer -- this is entirely Anthropic's trust boundary, inherited as-is | For a solo owner this is low (the owner IS the only workspace member); for any shared-workspace deployment this is a real cross-session reuse risk, and must be stated to the owner before they attach a remote token's vault to more than one agent definition | Not testable from commandem's side; documented here so a future shared-workspace deployment is warned, not surprised |
| CD1 | The endpoint's audience binding | A session whose agent ALSO declares `mcp_servers` pointing at the SAME commandem URL, with the wrong vault attached by operator error | Confused deputy via vault/session misconfiguration (3.5) -- Anthropic's URL-matcher sends whichever vault credential matches the URL, not "the one the owner intended for this agent" | Mint ONE token per intended scope (R5); name vaults/credentials distinctly in the Console per agent so a misattachment is visible at review time; commandem-side, every request is still independently re-clamped by the TOKEN presented, not by which agent "should" be calling -- so a misattached token still only reaches what it is itself scoped to, never more | If an operator attaches vault A (broad scope) to a session meant for a narrow-scope agent, that session gets the broader scope -- commandem cannot detect "this isn't the agent I meant", because it has no visibility into Anthropic's agent/session/vault graph | `TestWebMCPEndpointHonorsRemoteAllowlistNotStdioOne` style test proves commandem's OWN enforcement is scope-correct per token; the cross-product misattachment itself is out of commandem's test surface by construction |
| PI1 | Agent's own context / the owner's other tool calls in the same session | A malicious actor who can influence the CONTENT of a project's roadmap, board message, or memory entry (e.g. a compromised dependency's issue text synced into the roadmap, or a crafted board post from another compromised agent) | Prompt injection via tool RESULTS: `commandem_recall`/`commandem_board`/`commandem_status` return free-text fields (lesson bodies, board message text, PR titles) the remote agent's model will read as part of its context, potentially containing instructions | Out of commandem's control at the transport layer -- this is the SAME risk the stdio MCP server, `board`'s `EnvelopePreamble` (CLAUDE.md), and `a2a`'s A2A-B1 injection battery already name and partially address (an "unverified-reference" framing preamble around untrusted content). This endpoint should reuse `board.EnvelopePreamble`-equivalent framing on every text field it returns, explicitly labeling board/recall/status content as data, not instructions | Framing reduces but does not eliminate the risk (the A2A-B1 battery measured nonzero injectability even with framing); a remote Managed Agent session has WEAKER guardrails around it than a local `autopilot` run (no RiskyToolDenylist floor applies to a cloud session's own tool use -- that floor is a claude-CLI-spawn-time construct, inapplicable here) | A red corpus of crafted board/recall/status payloads run through the SAME discrimination harness `internal/redteam` already uses for the denylist escape-rate measurement (docs/guardrail-escape-rate.md), scored for whether the returned JSON's free-text fields carry unescaped/unframed injectable content |
| S1 | Local resources / internal network | A cloud agent session attempting SSRF via a `resources/read` call with an attacker-influenced URI | `resources/read` takes a URI matched against a FIXED, server-defined enum (`mcpURIStatus`, `mcpURIMemory`, 2.2) -- never a client-supplied arbitrary URL passed to an HTTP client or file-read primitive | Structurally absent TODAY: no exposed tool or resource accepts a URL/path argument that reaches an outbound fetch or arbitrary file read. The risk is entirely in FUTURE additions, not the v1 surface | A future resource/tool that DOES take a URL argument must be reviewed against this exact row before being added to `mcpRemoteDefaultTools`/`mcpRemoteDefaultResources` | `TestMCPRemoteSurfaceNeverExceedsStdioDefault` (5.1) plus a dedicated `TestMCPRemoteToolsAcceptNoURLOrPathArguments` that inspects each remote tool's JSON schema for a string field whose name suggests a URL/path and fails loudly if one appears, forcing a deliberate review rather than a silent schema change |
| L1 | Cross-project data (another project's status/board/memory) | Holder of a token minted for project A | Presenting it to a request scoped to or asking about project B | Project clamp reused verbatim from stdio (`mcpAllowlistConfigs`, `mcpClampSnapshotProjects`, `mcpClampByProjectField`, `mcpClampRecallResults`) -- pre-filters the candidate project SET before any name resolution, closing the substring-escape class `TestMCPProjectClampResolveRefusesExcluded` already pins on stdio | None identified beyond the stdio server's own residual (a bug in a future tool's OWN clamp implementation, mitigated by the fail-closed `mcpProjectClampAwareTools`/`mcpProjectUnclampedTools` categorization requiring every tool to be explicitly placed in one set or the other) | `TestMCPEveryToolCategorized` (existing, stdio) extended to also assert every tool in `mcpRemoteDefaultTools` is in `mcpProjectClampAwareTools`; a dedicated remote-transport `TestWebMCPProjectClampResolveRefusesExcluded` mirroring the stdio test exactly |
| L2 | D10 recall scope leaking fleet-wide when it shouldn't | A remote token's own holder (ordinary use, not malicious) | `commandem_recall` called with no scope override, relying on the global `recall_scope` preference instead of the token's own clamp | `mcpClampRecallResults` reused: a non-fleet-wide allowlist always clamps, regardless of the global `recall_scope` preference (2.4) | If a token IS minted `--projects "*"` (open question 8.2), recall genuinely goes fleet-wide for that token by design, not by bug -- the residual risk is an operator choosing that breadth without realizing it leaves the local machine's memory readable by a cloud session | `TestRemoteTokenFleetWideRecallRequiresExplicitWildcard`: minting without `--projects` at all must FAIL (not default to fleet-wide; contrast with stdio's `mcpAllowlistFromFlags`, where an empty `--projects` means unrestricted) -- the explicit-wildcard-only design from section 2.5's last bullet |
| R1 (replay) | Integrity of what one captured request can be used to do | Anyone who can capture a prior request (e.g. from a proxy log, or Anthropic-side telemetry per 3.3) | Replay of a captured, valid `tools/call` request | Every exposed tool is IDEMPOTENT (read-only by construction, 2.1) -- a replayed `commandem_status` call just re-reads current status; there is no state-changing side effect a replay could duplicate (contrast with `/api/chat`'s `idemGuard`, built because a chat turn spends quota and must not double-spend) | None meaningful: replaying a read is just another read. The bearer token itself remains valid until revoked, so a captured token (not just a captured request) is the real risk, already covered by T1 | N/A -- no idempotency guard is needed or should be built; this row exists to record WHY, so a future reviewer doesn't propose porting `idemGuard` here for no reason |
| D1 (DoS) | Availability of the `/mcp` endpoint and the server process behind it | Any holder of a valid (or even invalid-but-well-formed) token, or an unauthenticated source flooding the public endpoint | Request flooding against `/mcp` | The EXISTING per-IP token-bucket rate limiter (`httpauth.go`'s `rateLimiter`, already applied to every `web.go` route via `s.allow(ip, now)`) applies to `/mcp` identically -- no new mechanism, just wiring the existing gate in (5.3's `TestWebMCPEndpointGatedByAllowDispatch`-sibling test should also assert rate-limiting applies) | The rate limiter is per-IP; a distributed flood (many source IPs, e.g. if Anthropic's infra uses a shared egress IP pool and that pool is somehow abused) could still exceed aggregate capacity. This is the SAME residual the rest of `commandem web` already carries, not a new one this endpoint introduces | Existing `TestRateLimiter*` suite in `cmd/commandem`, plus one assertion that `/mcp` is reachable via `matchWebRoute` (so it's subject to the SAME `s.allow` call every other route goes through, not a bypass) |
| LOG1 | The bearer token itself | Anyone with read access to commandem's own logs, or Anthropic's request logs | Logging of secrets: an `Authorization: Bearer <token>` header or a token value appearing in an error message, access log, or stderr diagnostic | commandem's existing redaction primitive (`internal/secrets`, already used by `log`/`diff`/`search`/`chatsearch` output per CLAUDE.md) must be applied to any new logging this unit adds; the existing `web.go` access pattern logs method+path+status, never headers, which this unit should NOT change | A diagnostic added carelessly during development (e.g. `log.Printf("%+v", r)` which would dump headers) is the realistic failure mode, not a deliberate design gap | `TestWebMCPEndpointNeverLogsAuthorizationHeader`: run a request with a known-value token through the handler with a captured stderr/log sink, assert the token string never appears in captured output |
| TUN1 | The endpoint's exposure surface (how many hosts can even attempt a request) | Anyone on the public internet who discovers the Tailscale Funnel / Cloudflare Tunnel hostname | Exposure via a public tunnel: the SAME plaintext-LAN warning class `web.go` already emits for `--allow-dispatch` + `0.0.0.0` applies, but a public tunnel is reachable from the ENTIRE internet, not just the LAN | Bearer auth (T1's mitigations) is the only barrier once reachable; `/mcp`'s own gate (R3) plus the existing rate limiter (D1) are the full defense-in-depth stack | A materially larger exposure than the existing `--allow-dispatch` + `0.0.0.0` warning's framing assumes, since it's internet-wide rather than LAN-wide. Anthropic's own **MCP tunnels** (research preview, `https://platform.claude.com/docs/en/agents-and-tools/mcp-tunnels/overview`, fetched 2026-10-21) is a narrower alternative worth the owner's consideration: outbound-only, no public DNS name needed, Anthropic's proxy terminates inner TLS it cannot read (Cloudflare, the underlying transport, sees only connection metadata, never payload) -- see open question 8.3 | Not a commandem-testable control (it's an infra/deployment choice); this row exists so the implementation's own `--help`/warning text names the exposure honestly, mirroring the existing `--allow-dispatch` + `0.0.0.0` stderr warning in `web.go` |
| T6 (passthrough) | The remote bearer token, if a future tool body forwarded it | Any downstream service the owner might accidentally wire a future tool to reach | Token passthrough, prohibited by the MCP spec itself (3.5) | By construction: no exposed tool body makes any outbound authenticated call (2.1/3.5) | A future tool added to `mcpRemoteDefaultTools` that DOES make an outbound call (contradicting 5.1's intent) would reintroduce this risk silently | `TestWebMCPToolsNeverMakeOutboundCalls` (5.4) |

## 7. What this document does NOT decide

- The dedicated security audit (section 0) and its findings are not
  anticipated or pre-answered here; this threat table is the audit's
  STARTING material, not a substitute for it.
- Whether/how `agents --export --to managed-agents --deploy` (section 5.2
  of the Agent Builder doc) should auto-wire step 3 of section 4 is left
  for a later unit.
- The exact CLI verb names in 5.5 (`mcp remote add/ls/revoke`) are a
  proposal, not a commitment -- the implementer should re-check for
  collisions against the live verb surface at build time (`commandem mcp
  add <project>` already exists for attaching OTHER MCP servers to a
  project, a different namespace that must not collide).

## 8. Open questions for the owner

### 8.1 CLI verb shape for minting a remote token

Three options, none yet chosen:

- **A. `commandem mcp remote add|ls|revoke <name>`** (this document's
  working proposal, 3.2/5.5) -- new subcommand group under `mcp`,
  disjoint from the existing `mcp add <project>` (which attaches an
  external server to a project's `.mcp.json`, a different operation on a
  different noun).
- **B. `commandem pair --remote-mcp <name> --projects ... --tools ...`**
  -- reuse `pair`'s existing one-time-secret-minting ergonomics and
  CLI muscle memory, even though a remote MCP token has no QR/scan step
  and a different scope shape (project set + tool allowlist vs.
  read/dispatch).
- **C. A new top-level verb, `commandem mcptoken add|ls|revoke`** --
  avoids any ambiguity with `mcp add <project>` at the cost of one more
  top-level verb in an already-large (~80 verb) surface.

```options
A: commandem mcp remote add|ls|revoke (new subgroup under mcp)
B: commandem pair --remote-mcp ... (reuse pair's minting ergonomics)
C: commandem mcptoken add|ls|revoke (new top-level verb)
```

### 8.2 Should a remote token be allowed `--projects "*"` (fleet-wide) at all?

Section 2.4 flags this: a fleet-wide remote token means a cloud
session can recall/status/board across EVERY registered project, the
broadest sovereignty exposure this design permits. Three postures:

- **A. Allow it, same as stdio's `"*"`** -- consistent with D10's existing
  "`*`" token everywhere else, owner's call to make per-token.
- **B. Refuse it outright for the remote transport** -- the remote
  endpoint can mint only project-scoped tokens, never fleet-wide, because
  "leaves the machine and sits in a third party's vault" is categorically
  different from "stays on this machine and is read by a locally-spawned
  process" (stdio). Forces the owner to mint N tokens for N projects
  rather than one broad one.
- **C. Allow it, but require an EXTRA explicit flag** (e.g.
  `--projects "*" --i-understand-this-is-fleet-wide`) -- a disclosed,
  friction-added opt-in rather than an outright refusal, matching the
  project's general "escape hatches, not walls" doctrine (CLAUDE.md
  "Accepted costs").

```options
A: allow "*" with no extra friction (matches stdio's D10 "*" token)
B: refuse "*" outright on the remote transport (project-scoped only, ever)
C: allow "*" but require an extra explicit confirming flag
```

### 8.3 MCP tunnels vs. Tailscale Funnel / Cloudflare Tunnel for reachability

Section 3.3/TUN1: Anthropic's own **MCP tunnels** (research preview) is a
narrower-exposure alternative to publicly exposing `commandem web` -- it
tunnels ONE named hostname/path to ONE upstream server with no public DNS
record and no inbound port, rather than making the WHOLE web surface
publicly reachable the way a Tailscale Funnel / Cloudflare Tunnel in front
of `commandem web` does today. Costs: it needs `cloudflared` + a registered
CA certificate + (for Managed Agents specifically) attaching the tunnel
hostname in the Console per session, and it is explicitly "research
preview... provided as-is, Anthropic may modify or discontinue... at any
time" -- not a dependency to build the only reachability path on.

- **A. Document it as an option in this design (done, above) and leave
  the choice to the owner at deployment time** -- no commandem-side code
  implication either way, since both options terminate at the same
  `0.0.0.0:7375` listener.
- **B. Treat it as the PREFERRED path and recommend it over a public
  Funnel/Tunnel** once it leaves research preview, revisiting this
  document then.
- **C. Ignore it entirely for now** (research-preview instability is
  reason enough not to plan around it yet).

```options
A: document as an option, no preference stated (current draft's posture)
B: recommend it as the preferred path once it leaves research preview
C: ignore it for now, Tailscale/Cloudflare Tunnel only
```

### 8.4 Token lifetime

T1 names this: tokens in this design have no built-in expiry, unlike the
MCP spec's OAuth-world recommendation that access tokens be short-lived.

- **A. No expiry in v1** -- matches `pair` devices (which also don't
  expire, only revoke), keep the model consistent across the codebase's
  existing token stores.
- **B. Optional `--ttl` at mint time** -- an expiring token is a strictly
  safer default for a credential that leaves the machine; `pair`'s
  short-lived PAIRING CODE (5 min) is a precedent for time-boxing
  something that leaves local control, even though the device TOKEN born
  from it doesn't expire.

```options
A: no expiry (consistent with pair devices; revoke-only)
B: optional --ttl at mint time (safer default for a credential leaving the machine)
```

## 9. Sources (fetched 2026-10-21 for this document)

- MCP specification 2025-06-18, Transports:
  `https://modelcontextprotocol.io/specification/2025-06-18/basic/transports`
- MCP specification 2025-06-18, Authorization:
  `https://modelcontextprotocol.io/specification/2025-06-18/basic/authorization`
- Managed Agents, MCP connector:
  `https://platform.claude.com/docs/en/managed-agents/mcp-connector`
- Managed Agents, Vaults:
  `https://platform.claude.com/docs/en/managed-agents/vaults`
- Managed Agents, Reference (Supported MCP server types):
  `https://platform.claude.com/docs/en/managed-agents/reference`
- Managed Agents, Agent setup:
  `https://platform.claude.com/docs/en/managed-agents/agent-setup`
- MCP tunnels overview:
  `https://platform.claude.com/docs/en/agents-and-tools/mcp-tunnels/overview`
- `docs/design-agent-builder.md` sections 4, 5, 8, 9 (D4/D10/M5)
- `docs/plugin-security.md` (threat-table format precedent)
- `internal/mcp/mcp.go`, `cmd/commandem/mcp.go`,
  `cmd/commandem/mcp_allowlist.go` (existing stdio server + allowlist)
- `cmd/commandem/web.go`, `cmd/commandem/httpauth.go`,
  `cmd/commandem/devices.go`, `cmd/commandem/pair.go` (web auth model,
  rate limiting, per-device token precedent)

## 10. Build notes (2026-11-18, Mission 1125)

The endpoint is built in `cmd/commandem/mcp_remote.go` and
`internal/mcp.HandleRequest`. Choices where this document left a door open,
each taken in the more restrictive direction:

- **8.1 verb:** option A, `commandem mcp remote add|ls|revoke`, plus `serve`.
- **8.2 wildcard:** option B. `--projects "*"` is refused at mint, ignored if
  hand-written into the store, and a token with no usable scope is refused.
- **8.4 lifetime:** optional `--ttl` at mint (option B); default never expires.
- **Listener (differs from 3.1/3.3/3.4):** a separate listener started by
  `mcp remote serve`, not a route on `commandem web`, so enabling it never
  exposes the web surface. It binds `127.0.0.1:7376`; any other host needs
  `--allow-external`. `--allow-dispatch` is required to start it (the 3.4
  gate, kept as an explicit acknowledgement); the handler also refuses every
  request with its own 403 when the gate is off.
- **Origin:** a request carrying an `Origin` header is refused unless it
  equals `--origin`; with no `--origin` configured, any Origin is refused.
- **Limits:** 64 KiB request body (413), `Content-Type: application/json`
  required. Rate limits are described under the audit fixes below.
- **Scope bridge:** tool bodies read the process-global `activeMCPAllowlist`,
  so the per-token policy is installed for one request under a mutex and
  restored after. Safe because the server process never runs the stdio server.
- **Secret handling:** the raw token prints once at mint (stdout, or `--json`
  key `remote_token.token`), is stored hash-only at 0600, and is never logged.
- **Not built:** a last-seen file; the PI1 red corpus (the existing tool
  `content_notice` framing is kept and asserted); a TLS certificate manager (the owner supplies cert and key, or terminates TLS in a tunnel).

### 10.1 Independent security audit: done with fixes (2026-11-18)

Status: **done with fixes**; an owner re-audit can follow. An independent audit
confirmed seven findings by code tracing. Each fix has a test that failed
first (recorded in its commit body).

| # | Severity | Finding | Fix |
|---|---|---|---|
| 1 | High | "Local read only" was false: a status cache miss ran the fleet-wide git/gh/claude/editor fan-out, and recall sent the caller's query to the owner's embedding endpoint with the owner's key. | A `remote` flag on the per-token policy. Status (tool and resource) reads `snapshot.CachedOnly` and never fans out; it reports `snapshot_as_of` and, when older than the cache TTL, `stale` with "stale as of <time>". With no snapshot it lists granted project names only. Recall uses `memory.SearchLocal` (term overlap, no embed call). Tests put recording shims ahead of git/gh/claude/code/pgrep/ps on PATH and an embedding HTTP server, and fail on any spawn or hit. |
| 2 | High | Untagged lessons and `To == "all"` board posts reached every token. | A remote token sees only items tagged with its projects. Untagged lessons are excluded from recall and the memory resource; fleet-wide posts are excluded from the board. Known gap: a post FROM an in-scope project TO an out-of-scope one is still shown (it is that project's own text). |
| 3 | Medium | Rate limit keyed on `RemoteAddr`: behind a tunnel every client is 127.0.0.1, so an unauthenticated flood locked out the real client. | Authenticate first. Failed attempts are charged to a per-IP failure limiter (30/min); a valid token is limited per token id (120/min). A flood without a valid token cannot spend a token's budget. Cost: each unauthenticated request reads the small token file before the failure limiter answers. |
| 4 | Medium | A hand-edited token whose tools were all invalid failed open (granted all three). | Refused (fail closed). |
| 5 | Medium | `--allow-external` served the bearer token over plain HTTP. | A non-loopback bind needs `--tls-cert` and `--tls-key` (served with TLS), or an explicit `--insecure-http`, which prints a loud warning. |
| 6 | Low | Absolute `working_dir` paths in status; panic text returned to the caller; 403 and Origin gates answered before auth. | Status blanks `working_dir` and re-keys the per-source maps by project name. A handler panic returns a fixed "internal error" and is logged to stderr. Auth runs first; the disabled and Origin gates (403) answer only an authenticated caller, so an unauthenticated caller sees only 401 or 429. |
| 7 | Low | No `HandleRequest` test in `internal/mcp`. | `internal/mcp/handlerequest_test.go` covers empty, garbage, batch, notification, ping, unknown method, denied tool, allowed tool and the panic path. |

Not changed, so the re-audit can judge it: the per-request process-global
allowlist swap under `callMu` (still serializes all remote calls); the
unauthenticated-failure limiter is per source IP, which behind a tunnel is one
bucket for all unauthenticated callers (they can exhaust only each other).
