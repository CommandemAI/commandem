# Server preview on Linux: clean test rerun and native Intel run, 2026-12-10 (b)

Follows `docs/evidence/server-linux-2026-12-10.md` (the first Linux check).
Owner approved both parts on 2026-12-10: (1) a clean Go test rerun on Linux
from a real clone, (2) one native amd64 run on AWS, limited to one t3.small,
this Mac's /32, 2 hours, then full cleanup.

Tested commit: `a1a3380cc` (main at the start of the run, cloned through a
local bare clone, nothing pushed anywhere).

## Part 1: clean Go test rerun on Linux

### What ran

- Host: OrbStack machine `server-linux` (Ubuntu 26.04.1, aarch64, Go 1.27.4).
- Source: `git clone` of a local bare clone of main into `/tmp/lxc/src` on the
  machine's own filesystem (a real `.git`, clean status), run from a clean
  working directory (`cd /` before launching, `PWD` inside the package dir).
- Private `HOME`, `COMMANDEM_HOME`, `COMMANDEM_SUPPORT_DIR`;
  `go test -json -count=1 -p 4 -timeout 20m` over every package except
  `internal/screenshot`.

Three runs, because the first clean run did not settle the environment
question and the second introduced its own artifact:

| Run | Setup | ok | FAIL | Failing top-level tests |
|---|---|---|---|---|
| A | real clone, clean PWD, machine as is | 316 | 14 | 257 |
| B | A plus the Mac's `git` masked (below), but the shell's umask was 0002 | 319 | 11 | 198 |
| C | A plus the Mac's `git` masked, umask 0022 (the Mac's value) | 323 | 7 | 165 |

28 packages have no test files in every run. Run C is the result of record.

### Finding G1 (proven): the "cannot change to" family was a host `git`, not the PWD

The first evidence file guessed a stale PWD from OrbStack's shell. Run A
refuted that: with a real clone and a clean PWD the same 14 packages failed with
the same messages (257 against 259 tests). The mechanism is different.

- `internal/gitbin` tries a fixed candidate list first, and
  `/Library/Developer/CommandLineTools/usr/bin/git` exists inside the OrbStack
  machine. It is the Mac's own binary (Mach-O, first bytes `cf fa ed fe`; the
  machine's `/usr/bin/git` starts `7f 45 4c 46`), shared through OrbStack.
  `gitbin.Path()` picks it before `/usr/bin/git`.
- The Mac `git` rewrites the working directory into the Mac's view of the
  machine's disk, so `git -C /tmp/X` fails with `fatal: cannot change to
  '/Users/.../OrbStack/server-linux/tmp/X'`. A debug run of `internal/pushexec`
  showed the exact string.
- Test: bind-mount `/usr/bin/git` over that path in a private mount namespace
  (`sudo unshare -m`, nothing changed on disk) and rerun. `pushexec`,
  `collabsync`, `swarmmerge`, `harnesstest`, `instructions`, `mergedriver` and
  `stashguard` then all pass (Run B and C). That discriminates: the same
  tests failed before and pass after, on the same clone.
- Class: **environment artifact of OrbStack** (not a product bug, not a Linux
  gap). A plain Linux host (and the AWS host) has none of those candidate
  paths. One product note: the candidate list is macOS-oriented; on a real
  Linux box it falls through to `/usr/bin/git` as intended.

### Finding G2 (proven): umask 0002 breaks the owner-only directory checks

Run B added five failures that were not in Run A: `agentattribution` (13),
`missionevidence` (5), `reviewreceipt` (4), `stafflaunch` (5). They report
"unsafe Mission evidence directory ... writable only by its owner" and
"staff launch intent parent is unsafe". Cause: the `su` session used for the
mask had umask 0002 (the plain shell has 0022). A one-package A/B (same
packages, umask 0022 plain: ok; umask 0002 masked: FAIL) showed it. Run C
(umask 0022) passes them. Class: **harness artifact of this run**; the
product check is correct.

### Run C: per package, test by test where asked

| Package | Failing | Evidence | Class |
|---|---|---|---|
| `internal/worktree` | 15 (all) | "no kernel sandbox is available on this platform; refusing to capture a run tree unconfined" | **platform gap** (F2 of the first file: no Linux kernel sandbox backend) |
| `internal/operationintegrate` | 10 | same sandbox refusal at `integrate_test.go:78,114,152,181,212` and the rest | **platform gap** |
| `internal/agents` | 1: `TestClaudeAddDirsNeverBecomeWriteRoots` | panic, `interface {} is nil, not agents.claudeChatSandbox` at `claude_chat_sandbox_probe_test.go:146`; no sandbox value exists on Linux | **platform gap** (test assumes a Mac sandbox) |
| `internal/agentpolicy` | 1: `TestOwnWorktreeAdminDeleteCardsOnlyInAskMode`, subtest `exact_captured_command` only | The protected-paths floor raises a card (`Entry:protected-paths ... Why:writes .git/worktrees`, target `.../.git/worktrees/commandem-claude-9/CHERRY_PICK_HEAD`) for a command the test says must not card outside Ask mode. The other five subtests pass. Not a temp-dir assumption (same failure with `TMPDIR` outside `/tmp`). The same test passes on the Mac (`ok internal/agentpolicy 0.038s`, run in a private HOME) | **unclassified: Linux-only behavior difference, cause not isolated.** It is in the policy code, so treat as possibly real until someone reads `ownWorktreeAdminChild` (`internal/agentpolicy/floorclasses.go:1296`) on Linux. Not in server, auth or web code |
| `internal/journal` | 1: `TestHarnessEnvRefusedOnDefaultDir` | Subtests pass; the final step (`COMMANDEM_SNAPSHOT=1` then Append) is refused with `harness_origin`, the test says "test harness cannot write the default journal". Reproduced alone with `TMPDIR` moved, so it is not a leftover from the suite | **unclassified: Linux-only, cause not isolated.** A Mac comparison run was not completed (the Mac `go test` queued behind other lanes' build slots and was cancelled) |
| `cmd/commandem` | 80 | 43 sandbox refusal; 4 "process inventory unavailable" (macOS process listing); 33 not matched by those strings, which include 2 "persistent terminal holders require macOS screen" and the rest (about 31) are op/swarm/runner/workbench tests whose first output line is empty or an op "INSTRUMENT_INVALID" and sit on the same sandbox refusal or macOS inventory path; not read one by one | **platform gap** and **macOS-only API**; the 31 are graded probable, not proven |
| `test/e2e` | 57 | 18 "process inventory unavailable"; 3 sandbox refusal; 3 tool "not found" (exit 127 on the Linux host); 1 Swift cohort (`TestNightlyRunsSwiftCohort...`); 30 not matched by those strings, among them the Grok fake-peer family below, terminal-holder tests ("require macOS screen"), 4 attach-transport `INFRASTRUCTURE ... never reached ready`; workbench lease tests; doctor-live tests; 1 `TestOrgIgnoresATestCAInTheEnvironment` | mostly **macOS-only API** and **platform gap** |
| `test/e2e` Grok fake peer (`TestGrokG0FakePeer` goodtrue/goodfalse, `G1G2`, `G3`, `G4G5`, `G6`, `G7ProductPath`, `GrokProviderErrorStopsTheRun`) | 8 | "G0: initialize returned no result" for every scenario, so the controls that expect FAIL pass by accident. The fake peer itself works: run by hand it answers `initialize` with a correct result (Python 3.14.4). The harness does not receive it | **unclassified: harness-to-fake-peer path on Linux, cause not isolated.** Not a Grok product failure (the fake answers); possibly a macOS-only launch wrapper in the canary. It cannot be called a real bug without reading `grok_live_test.go` |

The first file's "unclassified" set, final answer:

| Package | Run A | Run C | Verdict |
|---|---|---|---|
| `swarmmerge` (34) | fail | pass | G1, host `git` |
| `harnesstest` (5) | fail | pass | G1 |
| `instructions` (3) | fail | pass | G1 (it was the no-`.git` copy theory in the first file; refuted, the clone was already real) |
| `journal` (1) | fail | fail | unclassified, see above |
| Grok fake-peer e2e | fail | fail | unclassified, see above |
| `pushexec`, `collabsync`, `mergedriver`, `stashguard` | fail | pass | G1 |

Bar item (d), restated: no failing package is `serverteam`, `account`,
`commandem-server`, `workflowingress`, `web`, `webshot`, `webverify` or
`webtransport`, and the node's `web_*` handler tests in `cmd/commandem` did not
fail. Two Linux-only unknowns remain (`agentpolicy`, `journal`) plus the Grok
fake-peer family; none is in server, auth or web code, but `agentpolicy` is in
the safety policy, so it should be read before the release.

The KI-039 counts should become: 7 failing packages, 165 failing top-level
tests on Linux with the OrbStack host-`git` artifact removed (14 and 259
before). On a normal Linux host (no OrbStack) those artifact failures would
not appear.

Limits: Run C was a single run; flakiness was not measured. Failure causes for
the 31 unread `cmd/commandem` tests are by grouping, not by reading each.

## Part 2: native Intel run on AWS

### What ran

- Instance: one `t3.small` (x86_64, 2 vCPU, 1.9 GB), Ubuntu 24.04.5 LTS,
  kernel 7.0.0-1021-aws, `us-east-1c`, tags `Purpose=server-preview-check`,
  `Owner=commandem-admiral`. User data scheduled `shutdown -h +105` with
  shutdown-behavior terminate as a backstop for the 2-hour cap.
- Network: a new security group allowing TCP 22, 7375 and 8443 only from this
  Mac's /32. Credentials were never printed; the key pair's private half was
  written to a 0600 file under `/tmp` and deleted at the end.
- Lifetime: created 14:43Z, terminated 14:48Z (cap was 2 hours).
- Binaries: `CGO_ENABLED=0` cross-builds of `a1a3380cc` (sha256, stripped):

```
2f2f58ed07ea8badffaaf136ee585423a07e9a9c4d2048beb3c1e053804dcd3b  commandem-amd64
59927edb66b19e18fb6903419b0d3c0dea5eb6c064314fe9531802781da715d2  commandem-server-amd64
0b5c495a13ab51f8b3fd6f2aab77455bbc9898d18f490b7a95f5491ae375e3bf  commandem-arm64
bfc2091d8d4004b6dea98986bad8f7eea6d4f3b40086a37aabbf18d47045e82e  commandem-server-arm64
```

### The checks were rebuilt, and the count is not 31

The `/tmp/checks.sh` and `/tmp/approval.sh` of the first run were gone. I
rebuilt the checks from the first file's descriptions (the stand-in OIDC
issuer source and its binaries were still present). The rebuilt script is
`checks.sh` with 42 named PASS/FAIL checks; the first run reported 31. They
cover the same items (sign-in and PKCE, outside-domain refusal, no-grant
user, CSRF, grant revokes session, logout, restart persistence, route sweeps,
CORS, headers, TLS, dashboard, streaming chat with the fake `claude`, approval
round trip, node restart persistence, two clients) at finer grain, so the
numbers do not compare one to one. Differences from the original: the team
route sweep found 18 `handle(` registrations in `server.go` (the first run
said 46 method/path pairs, counting differently; I did not reconcile this);
the node sweep covered 45 routes of `webRoutes` (first run: 46). The script
was written to fail: its first drafts produced 33 FAIL on the Linux machine
(missing source key, short token, project not initialized, fake-agent prompt
prefixed with carried context), fixed one by one until 42 of 42 passed, and
the final script ran with the same result on both hosts. The scripts live in
the run directory on the Mac (`/tmp/lx-run`), not in the repository.

### Results

| Host | Checks | Result |
|---|---|---|
| Local `server-linux` (aarch64, reference for the rebuilt script) | 42 | 42 PASS |
| AWS t3.small x86_64 (native Intel) | 42 | **42 PASS, 0 FAIL** |

Resource use on AWS: team server idle RSS 17.3 MB; node 47.8 MB (local arm64:
17.5 and 47.1 MB). Network probes from this Mac to the instance:

```
GET  https://<ip>:8443/healthz        200
GET  https://<ip>:8443/v1/me          401
GET  https://<ip>:8443/auth/login     302
GET  http://<ip>:8443/healthz         400   (plain HTTP to the TLS port)
GET  http://<ip>:7375/api/status      401   (no token)
GET  http://<ip>:7375/api/status      200   (token)
GET  http://<ip>:7375/                200   (dashboard)
POST http://<ip>:7375/api/chat        streamed FAKE-claude "message" and "result" to the Mac
GET  :80 and :9443                    no connection (not in the security group)
```

The node printed its plain-HTTP warning on start ("listening on [::]:7375
over plain HTTP ... anyone who can reach this address can see the bearer
token"), as KI-040 says. The TLS 1.3 check ran on the instance over loopback
(`--tlsv1.3 --tls-max 1.3`); the Mac-side probe did not record the TLS
version (curl on the Mac rejected the `ssl_version` format variable).

Not covered, same as before: a real browser, a real identity provider, a
long run, the Go suite on AWS (the Linux Go result above is arm64 only; the
amd64 binary ran the product checks, not the unit suite), Docker on AWS.
Bar item (a) is now met for the team server and node binaries on native
amd64 and arm64; Docker images were not rebuilt in this run.

### Cleanup outputs

```
terminate-instances       i-02b2ec513156c1125  shutting-down  (then: terminated)
delete-key-pair           commandem-svc-check-83327  Return: True
delete-security-group     sg-04d65c8d54d05656b  (deleted)
describe-instances Purpose=server-preview-check -> i-02b2ec513156c1125 terminated
describe-key-pairs        -> InvalidKeyPair.NotFound
describe-security-groups  -> InvalidGroup.NotFound
describe-volumes Purpose=server-preview-check    -> (none)
describe-key-pairs / describe-security-groups by tag -> (none)
```

The terminated instance still appears in `describe-instances` for about an
hour; it is in state `terminated` and holds nothing. Estimated spend: well
under one cent of compute plus a few MB of transfer.

## Proposed changes (not applied)

- KI-039: replace with the Run C counts and name the two causes (no Linux
  kernel sandbox; tests that assume macOS APIs), and note that OrbStack runs
  need the Mac `git` masked. Do not claim `agentpolicy` and `journal` are
  harmless until read.
- A test-harness note: Linux runs need umask 0022.
- Consider whether `internal/gitbin` should skip candidates on a host whose
  OS is not the one the binary targets (only the OrbStack case hit this).
