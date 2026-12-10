# Server preview on Linux: evidence, 2026-12-10

Trigger: owner decision 2026-12-10 to start the server preview Linux checks
for next week's public release. KI-026 says the server image ran once on a Mac
and never on Linux or in a cloud; KI-039 says the Linux test suite has drifted;
KI-040 says the Outpost node serves plain HTTP.

Tested commit: `7032d5dc2` (main at the time). Binaries were cross-built from
a `git archive` of that commit with `CGO_ENABLED=0`.

## Test plan and the preview-ready bar (written for this run)

Disclosure: the plan below was committed to the evidence file after the first
local runs had started, because an app relaunch interrupted the lane and the
owner's bar arrived mid-run. The criteria were not changed after seeing
results, but this is not a pre-registered run.

Two surfaces are in scope and they are different programs:

- **Team server** (`commandem-server --mode team`): an API with OIDC sign-in,
  roles, a TLS option, no web console. This is what KI-026 describes
  (`/healthz`, `/v1/me`, `/auth/login`).
- **Outpost node** (`commandem node`): the web dashboard (`web/dist`), bearer
  token or pairing, chat and approvals, plain HTTP (KI-040). It has no
  `/auth/login` and no OIDC.

Bar (owner, 2026-12-10). Preview-ready means:

- (a) builds and runs on Linux arm64 and amd64 (Docker image and binary), on
  the local Linux machine and on AWS;
- (b) sign-in, the dashboard, a streaming chat with a fake agent, the approval
  round trip and persistence across a restart all pass;
- (c) zero unauthenticated `/v1` routes, no CORS wildcard, HTTPS works and is
  the documented default (plain HTTP only over a tunnel or loopback);
- (d) Linux Go test failures are classified, none in server, auth or web code
  (macOS-only packages can stay as documented gaps);
- (e) a short install doc and a known-issues list exist.

Rules for the run: no model-provider calls (the repo's fake agents in
`test/fakeagents` stand in for `claude`), everything bound to loopback locally,
AWS limited to one instance reachable only from this Mac's address.

## Where it ran

| Host | Detail |
|---|---|
| Local Linux | OrbStack machine `server-linux`: Ubuntu 26.04.1, kernel 7.2.12-orbstack, aarch64, 15 cores, 24 GB. amd64 binaries ran on it through OrbStack's x86 emulation, not a real amd64 host. |
| AWS | One `t4g.small` (2 vCPU, 2 GB), Ubuntu 24.04.5, kernel 7.0.0-1021-aws, aarch64, us-east-1. Tags Owner=commandem-admiral, Purpose=server-preview-check. Security group allowed only this Mac's /32 on 22, 7375 and 8443. Running 13:42Z to 13:46Z. |
| Docker | OrbStack engine 29.8.2, images built for linux/arm64 and linux/amd64 (amd64 emulated). |

Binary hashes (sha256, stripped static builds):

```
2fb1f5b3d9304913cf0424090abcc5a71e3578014a0f4c2090d8c35954d28e2c  commandem-amd64
931b982aa02686c56fe9d347bc868abdb3db9a9606e7da4b721666274fec601e  commandem-arm64
6d10942e6280ef9af1775a0dc612252a771812b7ad1a5ebf0d0223c851e54f4c  commandem-server-amd64
30ed3a33e920b3882b53824fdb45d47ae2d946924251c0113d63fdc4049bf1c9  commandem-server-arm64
```

## Results by item

Raw output was kept outside the repository (`/tmp/run-local-arm64.txt`, `/tmp/run-local-amd64.txt`, `/tmp/run-aws-arm64.txt` on the Mac; the scripts are `checks.sh`, `approval.sh` and `fakeoidc` written for this run and not committed); the numbers are `PASS`/`FAIL` lines from `checks.sh` (31 checks per run).

| # | Item | Local arm64 | Local amd64 (emulated) | AWS arm64 |
|---|---|---|---|---|
| 1 | Sign-in end to end (fake OIDC, PKCE), cookie, TTL, logout | PASS | PASS | PASS |
| 2 | Dashboard served, projects listed, streaming chat with fake agent | PASS | PASS | PASS (also streamed to the Mac over the network) |
| 2b | Reconnect after a dropped stream | see finding F3 | | |
| 3 | Approval card round trip with fake agent | PASS | not run | PASS |
| 4 | Persistence across restart (team session and grant; node project) | PASS | PASS | PASS |
| 5 | Security sweep (46 team routes, 46 node routes, CORS, listing, TLS) | PASS | PASS | PASS |
| 6 | Two clients at once | PASS (2 sessions; 2 token clients) | PASS | PASS |
| 7 | Resource use | see below | | see below |
| 8 | Go suite on Linux | see section 8 | | not run on AWS |

### 1. Sign-in (team server, TLS, fake OIDC issuer on loopback)

The issuer is a 60-line stand-in (`fakeoidc`, not product code) that does
discovery, JWKS, PKCE-checked token exchange and RS256 id tokens. Observed:

- `/auth/login` answers 302 to the issuer with `code_challenge` (S256), `nonce`
  and `state`, and sets `__Host-commandem_login` (Max-Age 600, HttpOnly,
  Secure, SameSite=Lax).
- After the callback the jar holds `__Host-commandem_session` (Secure,
  HttpOnly); `/v1/me` returns email, role, `expires_at` (8 hours after sign-in,
  the documented default) and a CSRF token.
- An address outside `--allowed-email-domains` is refused at the callback (403)
  and gets no session. A person inside the domain with no grant can read
  `/v1/me` only (403 on reviews and audit).
- A grant (PUT with CSRF) is accepted; the same PUT without the CSRF header is
  403. A grant change ends the person's existing session (401); signing in
  again gives the new role. This is the revocation rule in the docs.
- `POST /auth/logout` returns 204 and the old cookie then gets 401.
- Lifetime: the 8h default is shown in `expires_at`. Expiry itself was not
  waited out (see gaps).

### 2. Dashboard and chat (node)

- `GET /` 200 `text/html; charset=utf-8` (784 B); `GET /app.js` 200
  `application/javascript; charset=utf-8` (363,759 B, 111,588 B with gzip);
  `app.css` 200 `text/css`. The index names `/app.css`, `/app.js`, the manifest
  and icons. These assets are served without a token (by design, public
  assets); `/api/*` is 401 without one.
- After `commandem add`, `/api/status` lists the project.
- `POST /api/chat` with the fake `claude` streams ndjson: `hello`, `ready`,
  `session`, `message` ("FAKE-claude reply to: ..."), `result`. Same result
  from the Mac to the AWS node over plain HTTP.
- Not done: a real browser rendering the dashboard. A headless browser is not
  installed on either Linux host; a browser check should be run from a VM
  against the node on loopback and is listed as a gap. The JS bundle was not
  executed.

### 3. Approval round trip (node, fake agent)

With a project policy rule `ask "docker push"`, a chat request carrying
`approve:true` and an `idempotency_key`, and the fake `claude` asking its
PreToolUse hook for `docker push registry.example/x:1`:

1. the stream emitted `{"event":"confirm", ... "policy_ask":true ...}` and the
   agent stopped;
2. `GET /api/approvals` listed the card (`kind":"ask"`);
3. `POST /api/chat/decision` with `decision:"allow"` returned `{"ok":true}`;
4. the stream continued: `tool_result` six seconds after the tool call, then
   the agent message and `result`; `/api/approvals` was empty afterward.

Without `approve:true` the same command was allowed with no card (the web
chat only raises cards when the client opts into the decision channel). Deny
was not exercised.

### 4. Persistence

Team: a session cookie issued before a restart was accepted after it; a grant
made before the restart still applied. Node: the registered project was still
listed after a node restart. Not tested: signed event intake replay (covered by
the Dec 4 Mac run and Go tests), backup and restore.

### 5. Security

- Team router: every pattern was enumerated from `internal/serverteam/server.go`
  (46 method/path pairs) and called without credentials. All session and device
  routes answered 401. Public by design: `GET /healthz` (200), `GET
  /auth/login` (302), `GET /auth/callback` (400 without a login in progress).
  `POST /v1/events` answered 401 (HMAC signed) and `POST /v1/enroll` 400
  (device-signed). `GET/POST /devices/confirm` 401.
- Node router: the 46 routes of `webRoutes` were called with no token: all 401
  (the pairing endpoints are intentionally open and rate-limited).
- No `Access-Control-Allow-Origin` on `/v1/me` or `/api/status` for a hostile
  Origin; an OPTIONS preflight gets 401. `/icons/` and `/data/` list nothing.
- Headers: team responses carry `cache-control: no-store`, a `default-src
  'none'` CSP, `x-frame-options: DENY`, and HSTS (max-age one year). The node
  carries a strict CSP and `x-frame-options: DENY`, no HSTS (plain HTTP).
- TLS: the team server ends TLS 1.3 itself (`--tls-cert/--tls-key`, self-signed
  here). Plain HTTP to the TLS port gets Go's 400 and no content. From the Mac
  to AWS: `https://<ip>:8443/healthz` 200, `/v1/me` 401, `/auth/login` 302,
  TLSv1.3; `http://<ip>:8443/healthz` 400. Ports not in the security group
  (80, 9443) were closed to the Mac.
- The node serves plain HTTP only. From the Mac to AWS it answered over HTTP on
  7375 and printed its warning ("listening on [::]:7375 over plain HTTP ... the
  bearer token is visible"). That is KI-040, unchanged: HTTPS is not the node's
  default today.

### 6. Two clients

Two team sessions (admin and a viewer) answered `/v1/me` together (200 200),
and two token clients on the node answered together (200 200). An earlier
attempt with eight parallel requests after a 46-route sweep returned 429 from
the node's per-address limiter, which is the intended behavior.

### 7. Resource use

| Process | Idle RSS | Notes |
|---|---|---|
| `commandem-server` (team) | 18 MB (local), 16 MB (AWS) | CPU 1 to 2 percent in the first seconds |
| `commandem node` | 50 MB (local idle), 43 MB (AWS), 37 to 43 MB across a chat turn | plus a separate `commandem runner --auto-execute` child, about 37 MB |
| Docker server image | 5.7 MB (arm64), 42 MB (amd64 emulated) | image 21.6 MB arm64, 22.9 MB amd64, user 65532, read-only root, all caps dropped |

Not measured: sustained load, a long run, many sessions.

### Docker images (server)

`docker build -f cmd/commandem-server/Dockerfile` succeeded for linux/arm64
(about 5 minutes cold) and linux/amd64 (about 3 minutes). Both containers
started and `/healthz` answered 200. `/v1/me` and `/auth/login` answered 403
because the engine's gateway address was not a trusted proxy (the documented
403-before-trust behavior; a try with a catch-all trusted network refused to
start and was not pursued). The node image (`deploy/node/Dockerfile`, which
installs the Claude Code CLI from npm) was not built in this run.

## Findings

- **F1 (node leaves a child behind).** Killing `commandem node` leaves its
  `commandem runner --auto-execute` child running (seen as stray processes
  after each run, which also broke a second run on the same ports). In the
  image `tini` forwards SIGTERM to the process group, so the container is
  probably fine; on a bare Linux host, systemd with `KillMode=control-group`
  hides it. Suggestive; not tested under tini.
- **F2 (no kernel sandbox on Linux).** Many tests fail with "no kernel sandbox
  is available on this platform; refusing to capture a run tree unconfined (set
  COMMANDEM_UNCONFINED_CAPTURE=1 ...)". On a Linux node, an agent run's worktree
  capture is therefore refused unless the owner opts out of confinement. This
  matters for the node as a product (its runs capture work through that path)
  and is a real platform gap, not a test artifact. It is not a failure of the
  server, auth or web code.
- **F3 (a dropped chat stream ends the turn).** With the fake `slow-reply`
  agent, closing the HTTP stream after 2 seconds left the transcript with the
  partial message only; the agent process was gone ten seconds later and the
  final reply never arrived. A follow-up request started a new session (with
  carried context) rather than re-attaching. Reconnect therefore means
  "send again". Proven for the node with a fake agent; whether the dashboard's
  JS re-sends automatically was not run (no browser).
- **F4 (login redirect on the node).** `/auth/login` on the node is 401, not a
  redirect. The Dec 4 verification list (`/healthz`, `/v1/me`, `/auth/login`)
  describes the team server; the node's equivalents are `/healthz` 204,
  `/api/status` 401, and pairing. The KI wording should name which program.
- **F5 (notice names a Mac path).** Chat start emits "Added directories for
  Claude: ~/Code/worktrees" on a Linux host with no such directory. Cosmetic.

## 8. Go test suite on Linux

Command, inside the Linux machine with a private HOME, COMMANDEM_HOME and
COMMANDEM_SUPPORT_DIR: `go test -count=1 -p 4 -timeout 20m` over every package
except `internal/screenshot`. Source was a `git archive` copy (no `.git`
directory), which matters for some git-based tests.

Result: **316 packages ok, 14 packages FAIL, 28 with no test files, 259
failing top-level tests.** (KI-039 says 5 packages fail and 11 lose tests; the
current number of failing packages is 14.) `internal/screenshot` was excluded
after a first run (a full run with a 25 minute limit) timed out at
`TestWatchModeChangeToOffStopsAndSilencesSpotlight` after 1500 s; it is a
macOS capture package.

Passing, relevant to the preview: `cmd/commandem-server`, `internal/serverteam`
(OIDC, sessions, roles, devices, boards), `internal/account`,
`internal/workflowingress`, `internal/proxyaddr`, `internal/contract`, `web`
(the embedded dashboard and its gates), `internal/webshot`, `internal/webverify`,
`internal/webtransport`.

| Package | Failing | Cause (first error) | Class |
|---|---|---|---|
| `cmd/commandem` | 91 | 120 sightings of "no kernel sandbox is available on this platform; refusing to capture a run tree unconfined"; 33 of "fatal: cannot change to '/Users/.../OrbStack/server-linux/tmp/...'"; op/swarm/guidance tests whose fixture `commandem init` fails | mostly platform gap (F2) and test-environment artifact; none in the web handler tests (`web_*` all pass) |
| `internal/worktree` | 15 | no kernel sandbox (14 of 15) | platform gap (F2) |
| `internal/operationintegrate` | 10 | no kernel sandbox | platform gap (F2) |
| `internal/pushexec` | 11 | `not_a_repo: cannot read the repository's remotes: ... cannot change to '/Users/.../OrbStack/...'` | environment artifact (stale PWD injected by OrbStack's shell); not retried with a clean PWD |
| `internal/collabsync` | 20 | same "cannot change to" on git fixtures | environment artifact |
| `internal/swarmmerge` | 34 | `git_observation_failed` from the branch observer | probably the same artifact (a git call fails); cause not isolated, so unclassified |
| `internal/harnesstest` | 5 | fixture `commandem init` exits 1 | probably the same artifact; unisolated |
| `internal/agents` | 1 | `TestClaudeAddDirsNeverBecomeWriteRoots`: panic, interface conversion nil to `claudeChatSandbox` | platform gap: the Linux build has no chat sandbox value; a test that assumes one |
| `internal/agentpolicy` | 1 | `TestOwnWorktreeAdminDeleteCardsOnlyInAskMode`: card raised outside Ask mode for a path under `/tmp/.../Code/worktrees/...` | unclassified: possibly a path assumption (`/tmp` temp dir treated differently on Linux); could be a real policy difference, needs a look |
| `internal/instructions` | 3 | owner-commit and untrusted-clone events not produced | possibly the no-`.git` source copy; unisolated |
| `internal/journal` | 1 | "test harness cannot write the default journal" | guard in the test environment (HOME/support layout), unisolated |
| `internal/mergedriver` | 1 | `git merge-file: Could not stat .../ours` | path/cwd artifact |
| `internal/stashguard` | 1 | hook-bypass guard refuses a fixture `git config` | Commandem's own guard reacting to the test's git config; environment-dependent |
| `test/e2e` | 65 | 113 Grok fake-peer lines ("initialize returned no result"), 44 "not found" (a tool missing on the Linux host: shell exit 127), "process inventory unavailable; cannot tell whether" (squadron/workbench take uses a macOS process listing), the nightly Swift cohort | macOS-only API (process inventory, Swift), missing host tools, one real-looking fake-peer failure family (Grok) not isolated |

Classification totals, by what the evidence supports:

- **Proven platform gap (Linux kernel sandbox missing, F2):** about 25 tests in
  `worktree`, `operationintegrate`, `cmd/commandem`, `e2e`.
- **macOS-only API:** squadron/workbench process inventory, Swift cohorts,
  screenshot capture.
- **Probable environment artifact of this run, not isolated:** the OrbStack
  stale-PWD "cannot change to" family (`pushexec`, `collabsync`, part of
  `cmd/commandem`), and the no-`.git` source copy. A rerun with a real clone and
  a clean PWD would settle it, and is the first thing to do before editing
  KI-039.
- **Possibly real, needs a look:** `agentpolicy` (card outside Ask mode),
  the Grok fake-peer family, `swarmmerge` branch observation.
- **None** of the failures are in `serverteam`, `account`, `commandem-server`,
  `workflowingress`, `web`, `webshot`, `webverify`, `webtransport` or the node's
  `web_*` handler tests in `cmd/commandem` (the failing test names in
  `cmd/commandem` matching web, auth, serve, node, pair or token were route
  authorization for operations, a worktree commit test and two runner tests, all
  sandbox- or git-dependent).

Caveat on grading: I did not open each of the 259 failures. The table is by
package from the first error lines and counts of recurring messages; per-test
verdicts need the rerun above.

## Verdict against the bar

| Bar item | Verdict | Evidence |
|---|---|---|
| (a) builds and runs on Linux arm64 and amd64, binary and Docker image, local and AWS | Partial | arm64 binary: local and AWS pass. amd64 binary: local only, emulated. Docker: server image built and started on both arches locally; node image not built; no Docker on AWS. |
| (b) sign-in, dashboard, streaming chat, approval round trip, persistence | Pass for what was driven, with one gap | All pass with fake OIDC and fake agent on both hosts. Dashboard JS was not executed in a browser. A dropped stream ends the turn (F3). |
| (c) zero unauthenticated `/v1` routes, no CORS wildcard, HTTPS works and is the documented default | Team server passes; node fails the HTTPS clause | Team: 46 of 46 refused, TLS 1.3 works, docs require TLS or a proxy. Node: plain HTTP only (KI-040). |
| (d) Linux Go failures classified, none in server, auth or web code | Partial | None in server, auth or web packages. Classification is by package; about a third of the failing tests are unisolated until a clean rerun with a real clone. |
| (e) short install doc and known-issues list | Exists | `docs/server-deploy.md`, `docs/node-deploy.md`, `docs/known-limitations.md`; KI text needs the updates proposed below. |

## Blockers, with size estimates

1. **Node HTTPS (bar c).** Either build HTTPS into `commandem node` (KI-040
   plans it; days) or make the documented default a TLS front (Caddy or
   Tailscale) and say the bare node is loopback-only (hours, docs only).
2. **Clean Linux test rerun in a real clone** with a clean PWD to isolate the
   unclassified third (bar d): about two hours, no code change.
3. **amd64 on a native host** (bar a): one `t3.small` run of the same
   `checks.sh`, about 30 minutes, cents.
4. **Browser check of the dashboard** from a VM against loopback (bar b):
   about an hour including a headless browser.
5. **Linux kernel sandbox for run capture** (F2): large (a Landlock or bwrap
   backend); if out of scope for the preview, state in the node doc that runs
   on Linux need `COMMANDEM_UNCONFINED_CAPTURE=1` or are refused.
6. **Dropped-stream behavior** (F3): decide whether a node turn should survive a
   client disconnect; small to medium, and a doc line either way.
7. Node image build and run, deny path on approvals, a real OIDC provider run:
   each about an hour.

One-line verdict: **ready with listed caveats** for the team server preview
(TLS, sign-in, roles, restart all verified on Linux arm64 locally and on AWS);
**not ready** for the node dashboard as a public preview until the HTTPS
default and the browser check are settled.

## Gaps not tested

- A real browser executing the dashboard (no headless browser installed; do it
  in a VM against loopback).
- A real identity provider; session expiry waited out; session refresh.
- Backup and restore, a long run, load beyond two clients.
- A native amd64 host: amd64 ran emulated on an arm64 host, so "amd64 on AWS"
  is not covered. A `t3.small` run is the one-hour follow-up.
- The node Docker image build and run, and the team image behind a real
  proxy with a trusted gateway address.
- Deny on an approval card; steer; chat on other agents.
- The Go suite on AWS; Windows.
- Unauthenticated-route enumeration of anything registered outside
  `server.go` and `webRoutes` (no other registration was found by grep).

## AWS cleanup (output)

```
terminate-instances  i-0c228cac77a750af5  shutting-down  (then: terminated)
delete-key-pair      commandem-svc-check-82018  Return: True
delete-security-group sg-092aa1cf0d725aacb  Return: true
describe-key-pairs / describe-security-groups  -> InvalidKeyPair.NotFound / InvalidGroup.NotFound
describe-volumes Purpose=server-preview-check -> (none)
```

Instance lifetime 13:42Z to 13:46Z (cap was two hours). Estimated spend: well
under one cent of compute plus a few MB of transfer.

## Proposed KI text (not applied; known-limitations.md is unchanged)

KI-026 symptom, append after the Dec 4 sentence: "Verified 2026-12-10 on Linux
(arm64, local Ubuntu 26.04 and an AWS t4g.small): the binary and the Docker image
(arm64, plus amd64 under emulation) start; with TLS ended by the server, a
fake OIDC issuer completed sign-in, role grants, logout and a restart with the
session and grants intact; all 46 routes refused unauthenticated calls except
the documented public ones; no CORS headers. Not verified: a real identity
provider, a native amd64 host, a proxy with a trusted gateway, backup and
restore, a long run."

KI-039 symptom: replace the counts with the counts in section 8 once the
classification is accepted, and say that most Linux failures come from the
missing Linux kernel sandbox (F2) and from tests that assume a Mac layout, not
from server, auth or web code.

KI-040: add that on 2026-12-10 the node was reached over plain HTTP from a
second machine on AWS, and that chat streaming and the dashboard bundle work
over it; HTTPS is still not the node's default.

New KI proposal: "A dropped chat stream ends the turn on the node" (F3) and
"Linux has no kernel sandbox for run capture" (F2) if the owner wants them
listed.
