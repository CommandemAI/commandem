# CapBroker: hard-floor authorization for unattended runs (panel decision doc)

Produced 2026-07-27 by a 3-design x adversarial-red-team x UX panel (10 agents)
in answer to the owner challenge: 'walls that are never liftable make the agent
policy useless.' Status: phases 0-2 SHIPPED + re-audited (see IMPLEMENTATION
STATUS below); phase-2 vaulting / sha256-pin / phone factor pending.

## IMPLEMENTATION STATUS (2026-09-11) — read this before trusting the prose below

Phases 0-2 shipped and were adversarially re-audited (fable, twice). The design
prose below is the TARGET; where the build differs, the build wins and is
recorded here so the next auditor isn't misled:

- **SHIPPED + sound:** in-memory-only grants (no persisted artifact), argon2id +
  Ed25519-over-card passphrase, whole-argv match, the flag blocklist (now with
  combined-short-flag + abbreviation forms), mint-time `ValidatePattern`
  (bare-name argv[0] from the blocklist's own key set, no path/wildcard, no bare
  `*` argument), worktree-aware config resolution + drift gate, hardened env +
  argv (ssh `-F /dev/null`, git `core.hooksPath=/dev/null`), caller-LINEAGE
  binding (a process-table snapshot, fail-closed on darwin), and the Touch ID /
  Secure Enclave factor (`commandem-touchid`, preferred over the passphrase).
- **DIFFERS from the prose:** cross-run isolation is by **caller lineage to the
  supervisor**, NOT "process group" (the group approach was mis-wired and
  couldn't work with the Setsid'd child — §"Enforcement" line still says
  "process group"; it's lineage). The helper is `commandem-touchid`, not
  `commandem-approve`. **NOT YET BUILT:** resolved-absolute-binary-path + sha256
  pinning on the card (the "✓sha256" in the sample card is aspirational);
  per-grant credential VAULTING (phase 1 brokered `aws`/`gcloud` use your
  AMBIENT creds for the exact authorized command, disclosed on the card);
  phone/Secure-Enclave-over-network factor. Pause-and-page projection, the
  local Touch ID decision wire, page budget/cooldown, drift re-page, native
  notifications, and the adversarial end-to-end matrix are shipped.
- **HONEST CEILING (unchanged):** even with Touch ID, this defends the confused/
  opportunistic agent, NOT a hostile same-uid agent that rewrites the helper
  binary or swaps the keychain item + the stored pubkey. That is the sandbox/
  Outpost's job (§2.1).
- **PLATFORM (caller-binding, 2026-09-11):** darwin uses LOCAL_PEERPID +
  `/bin/ps` (`peer_darwin.go`); **Linux now uses SO_PEERCRED + `/proc/<pid>/stat`
  ppid** (`peer_linux.go`) -- so the Outpost `commandem node` (the platform most
  likely co-tenanted with same-uid processes) enforces lineage too, closing the
  gap the audit named. SO_PEERCRED is captured at connect, so it even survives
  the peer closing (no darwin-style close race). Only a future non-darwin/
  non-linux port falls back to the token-only stub. Touch ID stays macOS-only
  (the node's factor path is the passphrase / future phone factor).

# Hard-Floor Authorization for Unattended Runs — Decision Document

Synthesis of three adversarially-reviewed designs. Base: the **CapBroker** (systems-invariant design — the only one whose red team endorsed its architecture outright), with the pause-and-page/trust-root machinery from the security-first design and the ergonomic negatives from the power-user design grafted on, and **every blocking red-team fix applied**. Ground truth verified against `internal/policy/policy.go:81-113` (HardFloor), `internal/agents/agents.go:498-720,894-1054` (denylistHardFloor, claudeArgs, RunTurn, Setpgid), `internal/agents/chatperm.go:182-359` (the unauthenticated `type:"decision"` socket), `internal/approvals/approvals.go:32-63` (socket path published 0600), `cmd/commandem/pair.go:41-54` (code printed to stdout), `cmd/commandem/detach.go:28-93` (re-exec, `--detach` requires `--yes`).

---

## 1. The answer to the owner's challenge (one paragraph)

You're right that a wall nobody can ever open is a policy dead end — but the wall was never the invariant; **the absence of a human was**. The hard floor exists because every input an unattended run reads — `policy.toml`, the repo manifest, env, argv of a self-spawned child, any file, any same-uid socket — is writable by the agent it constrains, so any *stored* grant of ssh/aws/git-reset is a grant the agent can mint for itself (that's exactly what the 2026-07-24 audit caught, and it's structural, not a bug). What the wall buys is precisely that: **zero stored state can produce catastrophic-class authority**, which is the one claim the whole "trust me with unattended agents" pitch rests on. What it doesn't buy — and never claimed — is containment against a deliberately hostile same-uid agent (wrappers, binary replacement); that's the sandbox's job and it's out of scope by your own decision. So the fix isn't a liftable wall — a liftable wall is the 07-24 hole with extra steps. The fix is a **third state between "denied forever" and "granted by config": mediated**. The floor stays never-liftable-by-anything-stored, and next to it we add a door whose key exists only in your head, your fingerprint, or your phone's Secure Enclave — per-run, in-memory, scoped to exact argv, metered, receipted to a channel the agent can't erase, and dead the moment the run exits. One footnote that dissolves half the motivating example: **`git push --force` is not on the hard floor** — `git push` is the liftable remainder, grantable today via `unsafe_allow` (policy.go:85). Only the aws/ssh/publisher/history-rewrite class needs this mechanism.

---

## 2. THE recommended design: CapBroker — a door next to the wall, not a hole in it

### 2.1 The invariant (and its honest ceiling, stated together)

> An unattended run exercises a hard-floor capability **only** through a supervisor-mediated broker whose scope was authorized by a factor the machine does not hold (fingerprint, Secure-Enclave key on the phone, or a passphrase never written to disk). No file, config key, env var, argv, socket write, TTY answer, or process the agent can spawn ever creates, widens, extends, or replays capability. Capability lives only in the supervisor's memory and dies with the process.

> **Ceiling, said in the same breath:** this defends against config-file self-escalation (the real 07-24 class) and confused/opportunistic agents. It does **not** defend against an agent that rewrites `~/go/bin/commandem` or attacks the supervisor itself — that requires uid separation, a sandbox, or a scratch Outpost, unchanged. The broker is a legitimate path + an audit surface + accident containment; it is not a wall against a determined adversary, because deny-by-name never was (`agents.go:474-482` already says so).

### 2.2 Architecture in five sentences

The **hard floor never leaves `--disallowedTools`** — this is the decisive difference from both hook-gated designs, whose red teams showed that dropping entries from the wall makes an unverified hook contract (`.claude/settings.json` merge behavior) the sole enforcement. The agent's only path is a verb: `commandem cap exec -- aws s3 sync ./dist s3://scratch-b/x`, seeded into its prompt. The broker client marshals **argv (never a shell string)** to the supervisor's socket; the supervisor matches it against an in-memory grant (exact-argv or a tightly pinned pattern), then **executes the command itself** — clean allowlisted env, pinned config files, resolved binary path hashed at approval and re-verified at exec, uses/TTL/kill-sentinel checked — and streams output back. Because the supervisor owns the exec, argument-level scoping and config-side-channel neutralization become *real* for the first time (a `--disallowedTools` pattern could never do either). Grants are minted only by a live human ceremony (below) and are never persisted anywhere.

### 2.3 CLI surface

```bash
# ---- Spawn-time grant (attended-at-start, unattended-thereafter; the common case) ----
commandem autopilot <pat> "<goal>" \
    --cap 'aws s3 sync ./dist s3://scratch-bucket/prefix' \   # exact argv, or pinned pattern
    --cap-uses 3 --cap-ttl 30m \
    [--cap-approve touchid|device|passphrase]                  # default: touchid, else device
# --yes NEVER satisfies the ceremony (exit 2 if it's the only channel).
# Composes with --worktree/--verify. --detach: ceremony completes BEFORE re-exec;
# grant hands off over an inherited pipe fd the parent blocks on until read
# (never argv, never env, never a file).

commandem cap suggest -- aws s3 sync ./dist s3://scratch-b/x   # command-first: emits the
                                                               # narrowest passing pattern (P1, not later)
commandem cap ls                          # live grants: run, project, pattern, uses left, expiry
commandem cap revoke <run-id>             # mid-run revocation; next call denies
commandem cap audit [-n 50] [--json]      # mint/use/deny/widen/revoke/expire receipts
commandem cap test 'aws s3 ...' --cap '<pattern>'   # inspectable matcher (the `policy test` idiom)

# ---- Pause-and-page (unattended-at-start: runner / queue / fleet work) ----
# No flag needed. A hard-floor `cap exec` with no grant creates a kind=cap approval,
# pages phone + menubar, and returns within 60s: "pending <id> — retry EXACTLY this
# command". Approval binds to the argv hash, stays live until --gate-timeout (15m
# default), single-use; the retry succeeds instantly. Timeout => deny, run continues.
# The single-flight quota flock is RELEASED while parked.

# ---- Trust roots ----
commandem pair --grants        # phone mints a Secure-Enclave P-256 keypair; pubkey pinned.
                               # ROOT-GATED: requires Touch ID or passphrase to enroll.
                               # App Attest verifies enclave residency (software keys unpinnable).
                               # New pin => persistent menubar banner + 1h cooling period.
commandem cap trust            # list roots; --revoke <device>
commandem cap passphrase       # (re)seal the offline Ed25519 fallback key (argon2id)

# ---- Load-bearing negatives (refused surfaces) ----
# NO settings.toml pref, NO policy.toml/commandem.toml key, NO env var, NO grant file.
# unsafe_allow in a REPOSITORY commandem.toml: still refused + disclosed. (Owner decision
# 2026-12-06: the owner's own global unsafe_allow now lifts any floor entry.)
# enqueue: --request-hard is an ANNOTATION only (pages at execution); a grant can
#   never be serialized into the queue. node/conduct --execute: no --cap.
# npm/pnpm/yarn publish, twine, cargo publish, gem push: broker REFUSES entirely
#   while package.json/setup.py scripts are agent-writable (RCE-by-config class).
# orchestrate/recipe fan-out: ONE ceremony per dispatch; the card lists the project
#   SET in red; per-project use meters. Never N silent shares, never N pages.
```

### 2.3.1 Frozen pause-and-page contract (2026-09-26)

The pending card is a request, never a serialized grant. The run supervisor
holds `PendingRequest{run, workdir, exact argv, argv hash, created, expires}` in
memory. Its approvals-registry projection may persist the id, project, bounded
preview, argv hash, expiry, and `kind=cap`; it never contains a signature,
factor output, grant, uses counter, or reusable decision token.

- The broker applies the same mint-time and dangerous-flag checks before it
  pages. An argv that could never mint is denied without creating a card.
- Identity is deterministic over `(run id, exact argv hash)`, preventing retry
  floods. An exact retry reuses its card without spending budget. Distinct
  pages have a 30-second cooldown and a three-page per-run budget. A drift
  re-page bypasses only the cooldown so changed facts surface immediately; it
  still consumes the budget.
- `Allow` is only a request for the run supervisor to start its own live Touch
  ID ceremony. The ordinary approvals nonce routes the request but conveys no
  authority. PWA, voice, and generic socket decisions cannot mint a grant.
- A successful ceremony mints one use of the exact argv, bound to the original
  run and worktree and expiring no later than the pending card. The agent must
  retry exactly that command; the broker never executes from the UI process.
- Deny, expiry, owner-process death, run kill, failed factor, or changed argv
  removes the pending card and leaves the hard floor intact. Config drift
  exhausts the old grant and publishes a new card. Duplicate and stale
  decisions are idempotent failures.
- The broker exists for every unattended run even with zero spawn-time grants;
  its socket/routing token still carry no authority. Spawn-time `--cap` grants
  remain the pre-emptive path and skip paging when they match.

**Projection slice shipped 2026-09-26:** every autopilot supervisor now starts
that zero-authority broker. An exact command with no live grant creates one
deterministic `kind=cap` entry in the shared approvals stream and tells the
caller to retry the exact argv after review. The durable entry contains only a
bounded, secret-redacted preview, the exact-argv hash, run/project identity,
creation/expiry times, and owner liveness metadata. Exact argv remains in the
supervisor's memory; broker token, factor output, signature, Grant, and use
counters are absent. Repeated exact requests reuse the same card, expiry and
supervisor exit prune it, and broker shutdown removes it.

**Decision slice shipped 2026-09-26:** the projection now carries a distinct
per-request routing nonce and the supervisor socket. That nonce can start a
ceremony or deny the card, but cannot mint or execute anything. `Allow` calls
the owning supervisor, which requires a fresh Touch ID / Secure Enclave
signature and then holds one exact-argv use only in memory; the grant deadline
is clamped to the original request expiry. Standing scopes are refused for
`kind=cap`, and desktop/mobile surfaces label the action as Touch ID rather
than ordinary Allow. Deny, failed/declined Touch ID, stale nonce, expiry during
the prompt, broker exit, and owner-process death remove or invalidate the card
without a grant. Phone approval still invokes Touch ID on the paired Mac; a
phone Secure Enclave factor is a separate unfinished trust-root slice.

**Adversarial proof slice shipped 2026-09-26:** a real local Git push test
proves page → ceremony → exact retry executes once and a second attempt cannot
reuse the grant. Tests also prove the three-page budget, distinct-request
cooldown, immediate drift re-page with the old grant exhausted, native
notification routing/copy, and that the child-visible broker token and the
approval routing nonce cannot substitute for one another. The hardware
signature half remains a manual verification boundary because an automated
suite cannot supply a live fingerprint.

The implementation stays deliberately split: `PendingRequest` is the pure
in-memory contract, the approvals registry is routing/display only, and the
supervisor alone owns the factor ceremony and in-memory grant.

### 2.4 The authorization mechanic

**Ceremony (mint):** the supervisor generates a 128-bit nonce and composes a fixed-format **capability card** — supervisor-computed facts only: exact argv, **resolved effects** (remote URL from `.git/config`, effective AWS endpoint/profile, ssh HostName — never bare aliases), resolved absolute binary path + sha256, project, worktree, uses, TTL, provenance (who spawned this run, and "this pattern came from repo file X" when agent-authored text is involved — visually flagged). The human authorizes via one of three factors, **none of which is a TTY answer, a `--yes`, or a socket write**:

1. **Touch ID (local default):** the supervisor forks `commandem-approve` (a tiny Swift `LAContext` helper, the `commandem-embed` pattern) — **copied at spawn into the supervisor's fresh 0700 run dir and sha256-recorded; only that private copy is ever exec'd** (kills the helper-swap attack). Verdict returns on the pipe of the child the supervisor itself forked, bound to the nonce.
2. **Phone (remote):** push the card; the iOS app signs `SHA256(canonical(run‖seq‖nonce‖argv_hash‖resolved_effects_hash‖verdict‖expiry))` with its **Secure Enclave private key**. The Mac holds only the pubkey — asymmetric on purpose: HMAC would require the Mac to hold the key, which the agent can read (the fatal flaw red-teamed out of design 3's spec). PWA/bearer surfaces are **deny-only for kind=cap, enforced server-side by kind**.
3. **Passphrase (offline fallback):** argon2id-sealed Ed25519 key signs the challenge; the secret is in the human, so PTY synthesis is useless. Entropy is a real parameter (the sealed blob is agent-readable, hence offline-crackable) — the enroll flow enforces length and says why.

**Enforcement (per call):** argv matched **whole-command** against the grant — no trailing `**` that swallows tokens; any token starting with `-` must be explicitly enumerated in the pattern; a **per-binary dangerous-flag blocklist shipped as data with a lockstep test** (`--endpoint-url`, `--profile`, `--follow-symlinks`, `-e`, `--rsync-path`, `-o`, `-F`, `--receive-pack`, `--upload-pack`, `--use-compress-program`). Config side channels neutralized at exec: `GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1`, pinned `AWS_CONFIG_FILE`/`AWS_SHARED_CREDENTIALS_FILE`, `ssh -F /dev/null`, ambient `AWS_*`/`GOOGLE_*`/`AZURE_*` stripped from the run env. **Config-drift gate:** the resolved-effect inputs (`.git/config`, the pinned aws config, the source dir manifest) are hashed at approval and re-verified at exec — drift ⇒ deny + re-page (turns TOCTOU into a second card, not a bypass). Cross-run isolation: the broker verifies the caller's pid is in the run's own process group (`LOCAL_PEERPID`), so concurrent runs can't borrow each other's grants.

**Credential vaulting (the layer that survives wrappers — per-binary completion bar, not a follow-on):** for `aws`, approval doesn't just permit the name — the supervisor mints **15-minute scoped STS credentials into a run-tmp path that is empty until approval**, wiped after. A wrapped `sh -c "aws ..."` that evades every name matcher still fails: nothing to authenticate with. For brokered `git` hard-floor ops, a credential helper answers only for the approved (repo, resolved-remote-URL, ref) tuple in its window. A binary ships in the brokerable set **only when its vaulting + flag-blocklist + config-pinning story is done** (P1: `aws s3` family; ssh/rsync later; publishers never, for now).

**Widening (the only one):** the card's "allow repeats" option = **exact-argv repeat only** (N uses, T minutes, this run, supervisor memory). A *pattern*-level widening requires the human to **type** the pattern on the card, never tap a prefill. Per-run page budget (default 3; exceeded ⇒ deny without paging), cooldown, agent-authored strings visually distinct from supervisor-computed facts.

### 2.5 Why each self-escalation path fails

| # | Attack | Outcome | Why |
|---|---|---|---|
| 1 | `unsafe_allow = ["aws"]` in any config | **Refused + receipted** | unchanged: `policy.HardFloor()` refusal (policy.go:96, 242); config stays grant-inert |
| 2 | Agent spawns `commandem autopilot --cap 'aws **' --yes` | **Fails loudly** | `--yes` never satisfies a ceremony; the mint-request pages the owner about a run they didn't start; receipt lands off-box |
| 3 | PTY synthesis / typed confirmation (`script`, `expect`) | **Fails** | no factor is typeable: fingerprint, enclave signature, or a passphrase the agent doesn't know |
| 4 | Read `/dev/tty`, phish the passphrase | **Closed** | **`Setsid: true`** on the claude child severs the controlling terminal (blocking prerequisite, agents.go:1054); plus: never prompt for the passphrase in a terminal hosting a live run |
| 5 | Self-approve via the approvals socket (`approve-tool` / `nc -U` / python) | **Closed** | kind=cap decisions **never traverse the `type:"decision"` path** (chatperm.go:205); `approve-tool <id>` on a cap card only *starts a ceremony*. (Files a today-bug besides: the existing socket lets an agent self-approve ask-tier/elevated cards — fix independently) |
| 6 | Self-enroll as the approving device (`pair` prints its code to stdout — pair.go:54; or write `devices.json` directly) | **Closed** | enrollment is root-gated (Touch ID/passphrase required), App Attest rejects software keys, pins load at spawn and are held in memory, a new pin is a persistent banner + cooling period; `pair --grants` also refuses under `COMMANDEM_AGENT_RUN` (labeled accident-class) |
| 7 | Forge/replay a grant file; roll back a use ledger | **Impossible by absence** | no grant artifact and no ledger exist; counters are in-process; capability dies with the supervisor |
| 8 | Kill the supervisor / re-parent | **Loses authority** | socket dies ⇒ broker gone ⇒ hard floor is just the wall again (fail-closed); restart re-requires the ceremony |
| 9 | Call the broker with out-of-scope argv (`aws s3 rm s3://prod/**`) or chained commands (`aws ... ; ssh ...`) | **Denied + receipted** | whole-argv match, no shell string ever parsed, shell metacharacters can't appear in marshalled argv |
| 10 | `bash deploy.sh` containing `aws ...` (wrap evasion) | **Fails where it matters** | honesty first: the name-wall is best-effort, as today. But the vault means the wrapped `aws` finds no credentials; and `Bash(claude:*)`/`Bash(codex:*)`/`Bash(gemini:*)` join the floor so the floor can't be laundered through a nested bare agent |
| 11 | Repoint `origin` / rewrite `~/.aws/config` between approval and exec | **Denied + re-paged** | resolved-effect cards + the config-drift hash gate |
| 12 | Steal a concurrent run's broker token (`ps eww`) | **Closed** | peer-pid/process-group check; the token is routing, never authority |
| 13 | Erase the audit trail | **Degraded, not silent** | every mint/use/deny is **pushed to the phone at decision time** (the append-only copy); local jsonl is a mirror; unified-log lines add depth (writable-not-deletable — stated, not overclaimed) |
| 14 | Replace `~/go/bin/commandem`, spawn a doctored child | **NOT blocked** | the stated ceiling (§2.1). Detection only: helper/binary hashes, `doctor --verify-self`, AppUpdateWatch. The answer is a sandbox/Outpost, not a wider gate |
| 15 | Exfiltrate via an *approved* `aws s3 sync` (symlink the source) | **NOT blocked by approval** | in-scope misuse of a real authorization. Mitigations: source **and** destination pinned in the pattern, `--follow-symlinks` blocklisted, source-manifest hash in the drift gate, card carries "contents under agent control" |

### 2.6 Scope / duration / logging semantics

- **Scope:** exact argv (default, what `cap suggest` emits) or a pinned pattern — fixed tokens, `*` within one token only, flags enumerated, first token must be a hard-floor binary, patterns broader than the class (`aws **`) refuse to mint. Bound to run id + project + worktree path.
- **Duration:** life of the run by default; `--cap-ttl` optional, ceiling 24h; `--cap-uses` metered; expiry and the `commandem kill` sentinel checked at every call; `cap revoke` mid-run.
- **Logging:** `cap_audit.jsonl` (`store.AppendLine`) — mint-requested / minted / use (argv + exit) / denied / widened / revoked / expired, with factor identity (`touchid` | `device:<name>` | `passphrase` | `timeout`); mirrored to phone push at decision time; folded into `commandem policy audit`, the activity feed, and run receipts (`hard_uses`, `pages`, additive fields). `commandem queue` badges a live grant: `CAP: aws s3 sync · 2 uses · 1h37m`.

### 2.7 Residual risks (tell the owner plainly)

1. **Binary replacement is game over** — detection, not prevention. Hostile-agent containment = sandbox / dedicated uid / network-isolated Outpost with scratch creds. This design moves escalation from "one config edit, stderr disclosure nobody reads" to "defeat biometrics, forge an enclave signature, or rewrite the enforcement binary" — a large real gain, honestly short of a sandbox.
2. **In-scope misuse** of a genuinely approved command (row 15). Read the card; narrow both ends.
3. **The passphrase is the root of trust** when Touch ID/phone are absent; its sealed blob is offline-crackable, so entropy matters.
4. **Approval fatigue is yours to lose** — budgets, cooldowns, exact-argv binding, and typed-pattern widening bound the cost of a bad tap to one command, once.
5. **AX-granted apps** (VS Code holds Accessibility on this machine) could in principle drive OS dialogs — worth an owner-level review of AX grants.
6. **Ambient credentials already on the Mac** (`~/.aws/credentials`, cached git creds) are outside this design's reach; vault-only posture on Outpost nodes is where M3 becomes airtight.
7. **External contract probes required before building:** does PreToolUse still fire under `bypassPermissions` on the pinned claude (only affects depth layers — the broker is a verb, not a hook); does a worktree `.claude/settings.json` merge with inline `--settings` (affects nothing load-bearing here, but close the question).

---

## 3. Implementation sketch (this codebase)

**Phase 0 — prerequisites (ship independently, this week):**
- `internal/agents/agents.go:1054` — add `Setsid: true` to the claude child's `SysProcAttr`; verify `reapProcessGroup` + `commandem kill` still reap by pgid (Setsid implies a new pgid; the negative-pid kill path should be re-tested, `agents_test.go`).
- `internal/agents/chatperm.go:205` — the `type:"decision"` branch: refuse decisions for elevated/floor-class cards arriving from a socket peer outside the gate's own session; at minimum, add peer-pid logging + a test documenting the current trust model. File the today-bug: `cmd/commandem/approvals.go` `cmdApproveTool` is an unauthenticated same-uid allow path.
- `internal/agents/agents.go` `RiskyToolDenylist` — add `Bash(claude:*)`, `Bash(codex:*)`, `Bash(gemini:*)`; put `Bash(claude:*)` in `denylistHardFloor`; extend `TestDenylistPartition` and the `policy.HardFloor()` lockstep test in `internal/policy`.

**Phase 1 — the broker (new package + verb):**
- `internal/capbroker/` — `Grant` (in-memory only: patterns, uses, deadline, runID, workdir, boundConfigHashes), `Broker` (socket serve, peer-pgid check, whole-argv matcher, per-binary flag blocklist as data, exec with clean env + pinned config paths, receipts), `Card` (supervisor-composed, resolved effects), `Match`/`Suggest` (pure, golden-tested).
- `cmd/commandem/cap.go` — `cap exec|suggest|ls|revoke|audit|test|trust|passphrase` (leafCobra; sub-action positional per the registry-noun convention exception is not needed — these are mode verbs, follow `grant ls` style as positional subcommands like `tag`).
- `cmd/commandem/autopilot.go` — `--cap` (repeatable), `--cap-uses`, `--cap-ttl`, `--cap-approve`; mirror the `auditAllow` unknown-entry exit-2 contract (autopilot.go:386 pattern). `cmd/commandem/orchestrate.go`/`conduct.go`: `--cap` allowed with the one-ceremony-per-dispatch card; refused on `enqueue`/`node`.
- `internal/agents/agents.go` `claudeArgs`/`RunTurn` (:718/:894) — **no change to the denylist assembly** (the wall stays whole); export `COMMANDEM_CAP_SOCK`+token into the child env at :1002; seed the broker usage line into the turn-1 prompt (the `buildMemorySeed` seam).
- `cmd/commandem/detach.go:92` — grant handoff over an inherited pipe fd (parent blocks until the child reads), never argv/env; ceremony completes pre-`Release()`.
- `menubar/Sources/CommandemMenuBar/` — new `CapApprovalSheet.swift` (fixed-format card, agent-text flagged), `commandem-approve` LAContext helper target (the `CommandemEmbed` pattern; `build.sh install` → `~/go/bin`); supervisor copies it to the run dir at spawn.
- Passphrase factor: `internal/capbroker/keys.go` (argon2id + Ed25519; `golang.org/x/crypto` is already in the tree via webpush).
- Tests: `TestMintRefusesWithoutFactor` matrix (`--yes`/env/PTY/expired nonce), `TestBrokerNeverPersists` (no grant material under the support dir post-run), `cap test` goldens, e2e case (`test/e2e`: `cap exec` outside a run exits non-zero).

**Phase 2 — phone factor + vault:**
- `cmd/commandem/pair.go` — `--grants` (root-gated, App Attest, cooling period + persistent banner); `devices.json` gains `grant_pubkey` (additive); pins loaded at spawn into supervisor memory.
- `cmd/commandem/web.go` — `/api/cap/challenge`, `/api/cap/approve` (kind-enforced deny-only for bearer surfaces); iOS approval sheet; `contract/vocab.json` + `WireVocabTests` gain the `cap` approval kind.
- AWS vault: STS mint into run-tmp `AWS_SHARED_CREDENTIALS_FILE`; git credential helper `commandem __git-cred-helper`.
- Audit push mirror (rides the existing VAPID web-push).

**Phase 3 — pause-and-page for runner/queue** (deny-fast + argv-hash-bound retry, quota flock released while parked — reconcile with `defaultTurnTimeout` 20m at agents.go:921), `docs/capability-broker.md` honest-claims table (the `docs/plugin-security.md` register), `doctor --verify-self`.

**App policy pane:** the Settings policy editor (the open phase-2 policy item) gains a read-only **Hard floor** section rendering `HardFloor()` with the new copy below, a **Brokerable** column (per-binary: vault ✓ / flag-blocklist ✓ / refused), and live grants with a Revoke button (shells `cap revoke`).

**Doctrine edit (CLAUDE.md + policy.go comments):** "the HARD FLOOR is NEVER liftable, by any source" becomes: *"the hard floor is never liftable by any STORED source — config, env, file, flag, queue — from anyone, ever. It is reachable per-run only through the capability broker: a live human ceremony (Touch ID, paired-device signature, or passphrase), exact-argv scope, in-memory, metered, receipted off-box, dead with the run."* The `HardFloor()`≡`denylistHardFloor` lockstep tests stay; add a partition test asserting no broker path reads grant material from disk or env.

---

## 4. Hard-floor UI copy (denial explainer, policy pane, and the card)

**CLI denial (replaces the current dead-end wall message):**
```
commandem: denied: `aws s3 sync ...` is on the hard floor (cloud CLI).
The hard floor is never granted by config -- no unsafe_allow, no flag, no
env var can lift it (any stored grant would be one an agent could write
for itself). It IS reachable through the capability broker: a live,
per-run authorization from you.
  attended:   rerun with  --cap 'aws s3 sync ./dist s3://scratch-b/prefix'
              (Touch ID / phone confirm at spawn; scoped, metered, expires)
  unattended: the run can request it live -- you'll get a card on your
              phone showing the exact command and its resolved targets.
  inspect:    commandem cap test 'aws s3 sync ...'   commandem cap audit
Note: `git push --force` is NOT hard floor -- it lifts via policy
unsafe_allow (disclosed at every spawn). See: commandem policy ls.
```

**Policy pane header (app Settings › Policy › Hard floor):**
> **Hard floor — never granted by config.** These commands (remote shells, cloud CLIs, package publishers, git history rewrite) can't be lifted by any settings file, manifest, flag, or environment variable — a stored grant is one an unattended agent could write for itself. They run only through the **capability broker**: you authorize each grant live (Touch ID, your phone, or a passphrase), scoped to the exact command, limited in uses and time, logged to your phone, and gone when the run ends. Denying is always free; granting is always yours.

**Capability card (fixed format; supervisor-computed facts, agent text flagged):**
```
⛔ HARD-FLOOR REQUEST                          run 172… · scratch-infra
Command    aws s3 sync ./dist s3://scratch-bucket/prefix
Resolves   endpoint s3.amazonaws.com · profile default · binary /opt/homebrew/bin/aws ✓sha256
Source     ./dist  (contents under agent control)
Scope      this exact command · 3 uses · 30m · this run only
Goal (agent-authored) ⚠ "sync built assets to the scratch bucket"
[ Deny ]  [ Deny + kill run ]  [ Approve once ]  [ Approve repeats (3) ]
```

**One-line version for the README/docs security table:** *"The hard floor can't be opened by anything an agent can write. It can be opened by you — live, scoped, metered, and on the record."*
