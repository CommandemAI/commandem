---
mission_id: m-29151c24
---
# Bounded explicit GitHub setup inventory

Frozen criteria approved before source authoring. Source inspected: setup.go, setup_projection.go, inventory.go, existing setup
CLI/E2E tests, Cobra's setup registration, design-accounts-wizard section4.2,
and the approved internal GH foundation0057. At this criteria freeze, no collector source or tests have
been authored. The foundation has no callers. Existing explicit `--only gh`
refusal is a scoped missing feature, not an authentication/readiness defect.

Bounded task `t-2cd98d39`; parent G9 stays open.

## Explicit selector and compatibility

Only exact `--only gh` opts in. No flags, positional args, and no read flag still
refuse before collection. `--only gh,agents`, `forge`, `infra`, `GH`, empty comma
arms and broad aliases remain refused; mixed scopes are deferred. Empty/default,
agent(s), vendor and exact agent.vendor.profile paths use the unchanged
collectSetupAgentInventory and its original report. AgentSelector, doctor,
clis, account, native spawn and receipt collection remain untouched. Legacy
doctor/clis already invoke human-form gh auth status; no global zero-gh claim
is made. Their exact source/argv remain historical behavior, while this unit
adds only the bounded exact JSON argv under explicit --only gh.

## Approved additive JSON contract

Reuse schema_version1 and the existing report/item shapes, with no new fields:

    {"schema_version":1,"inventory_scope":"forge.github",
     "omitted_kinds":["agent","api","local","infra","device","permission"],
     "items":[{"id":"forge.github","kind":"forge","vendor":"github",
       "profile":"","state":"ok","reason":"gh_active_status_success",
       "billing_kind":"unknown","posture":"unknown",
       "evidence":{"probe":"gh auth status --json hosts --active","free":true,
         "checked_at":"<UTC>","last_real_use_state":"unknown"}}]}

The ID forge.github is an aggregate scope label, NOT an account/profile name.
`profile` stays explicitly empty because no registry profile is observed. No
host, login, token, token-source, organization, scopes, raw error, path, PID or
version is projected. Configured, fix and last_real_use_ok_at remain absent.
Free means this status probe spends no model credits, never a billing plan.
`forge.github` scope certifies neither other forges nor whole-system readiness.

Only paired, authored foundation State/Reason values are admitted; a fabricated
unknown pair or mismatched ok/reason is unknown/gh_status_invalid. Empty hosts
is needs_setup/gh_no_configured_hosts. Error/timeout/malformed/process failures
remain unknown. `--check` follows the existing NeedsAttention policy: only ok
(and the untouched generic not_used policy) returns0; unknown/needs_setup1.
No mode rewrites any setup cache or account state.

The Text header explicitly says GitHub setup inventory, active known-host
entries, and other forges/setup kinds not checked. Existing agent Text stays
byte-for-byte unchanged. It never labels the aggregate as a named account.

## Approved file partition

New cmd/commandem/setup_gh.go: a pure report projector and bounded collector;
strict authored-pair validation; explicit native env; fake-testable boundary.
New cmd/commandem/setup_gh_test.go: pure shape/opposites + real fake command.
New test/e2e/setup_gh_inventory_test.go: private compiled CLI fixture.
New docs/design-777-gh-setup-inventory.md: causal frozen criteria and limits.
Narrow cmd/commandem/setup.go: exact selector dispatch and scoped Text formatter.
Narrow cmd/commandem/cobracmd.go: setup Short + three flag descriptions only.
Root owns documented generated golden/reference/CLAUDE updates if usage changes.
No internal inventory.go/AgentSelector/probe/foundation changes are needed.

## Native environment and process boundary

Resolve gh through exec.LookPath only after exact selector/read-mode admission;
refuse a missing/non-absolute result into authored probe_unavailable. Pass an
explicit copy of os.Environ to the approved runner: this is the user's selected
native gh configuration/environment, NOT a Commandem named registry profile.
Do not invent a COMMANDEM_GH_BIN switch; fakes are selected by private PATH.
No product environment mutation. No support/registry/receipt read is needed.
The foundation enforces exact five argv,3s/32KiB,discardedstderr and joinedchild.
No actual gh/account/provider command belongs to qualification.

## Criteria before implementation

1. Current-source real fake CLI `--json --only gh` refuses2 without fake launch;
   record this as missing opt-in feature, not semantic auth RED. After wiring,
   the SAME compiled-CLI assertions receive one exact auth/status/--json/hosts/
   --active call and the scoped schema above. Deliberately malformed selectors
   and read modes still never launch anything.
2. Semantic discrimination uses the SAME fake fixture matrix against both the
   real foundation and a separately saved deliberately unsound always-ok
   projector: zero-exit active error, empty hosts, timeout and malformed JSON
   must not become healthy. Nonzero plus healthy JSON remains unknown.
   The unsound variant is an instrument control, not a shipped collector bug.
3. Valid success --check0; empty --check1; active-error/timeout/invalid/missing
   executable/canceled/failed process --check1. JSON-only read remains0 for a
   well-formed report even when its item is unknown. Native errors/canaries
   never enter either output stream. Text has the honest GitHub-only header.
4. Default setup, --only agents and each existing agent selector do not run the
   fake gh even when it is on PATH. Explicit gh does not read poisoned agent
   registries/receipts or run fake Claude/Codex/Gemini. Legacy doctor/clis source
   stays byte-identical; relevant existing focused tests remain green.
5. Private HOME/support/GH_CONFIG_DIR tree bytes,paths,modes stay identical,
   excluding only exact instrument argv/start/PID receipts outside that tree.
   Public account/profile and token/email/host/error canaries absent. The fixture
   verifies the explicit selected native HOME/GH_CONFIG_DIR environment reaches
   the child; identity is not inferred from it or emitted.
6. Parent cancel/deadline controls must witness the exact child started first,
   then observe it absent after return. Reuse internal foundation lifetime tests
   plus one public dispatch cancellation control; no arbitrary descendants or
   real gh read-only guarantee inferred.
7. Focused cmd/E2E setup filters, complete affected setupstate, race, vet/build,
   docs/CLI-reference equality and normal hooks before READY. No full repo,
   native/VM/provider/notifier/login/spend/install/push/restart.

## Open / honest limits

The existing Go type is named AgentItem but its wire fields already have kind
and vendor; using it for forge is a deliberate additive semantic extension, not
an implicit rename. Root approved this shape before source authoring. Upstream gh
may refresh its own files during a real status query; only synthetic-tree
no-write is qualified here. No host-specific/account-specific readiness, fix,
last-use attribution, credential validation or wizard completion is claimed.
The full G9 infrastructure/device task stays open.

## Author qualification (2026-10-18)

The original explicit selector refusal was recorded as feature absence: one
cmd test and six compiled-CLI nodes failed with exit2. A further private
original-dispatch overlay explicitly checked that refusal left its fake launch
receipt absent, then recorded the expected missing-feature failure. These are
not authentication regressions. The first baseline tests stopped at refusal;
they did not yet reach their later delivery assertions.

A separate intentionally unsound projector produced 17 semantic failing nodes
and four healthy passing nodes. The matching new cmd suite passed21 normally
and21 under race. Selected setup and legacy Codex/OpenAI health compatibility
controls passed57 normally and57 under race. Complete affected setupstate
passed171 normally and171 under race. The real compiled CLI's new GH matrix
passed6 nodes; the combined setup/doctor E2E filter passed8. All had zero skips,
no outer timeout, stable owned source pins and natural controller closure.
Affected vet and build passed. No real gh or provider was called.

Private fixtures observed exact argv and native HOME/GH_CONFIG_DIR delivery,
kept poisoned agent registries unread, preserved trees, and withheld host,
login, token, raw errors and configuration paths from report/Text output.
Default/agent selectors admitted no new GH runner. One real dispatch used a
named-pipe start witness before cancellation and checked the owned direct child
PID absent after return. OS signals, arbitrary descendants, native credential
store effects and real gh read-only behavior remain unqualified.

The unchanged shared collector, item model/Text, agent registry, foundation,
doctor and clis source bytes are conserved. Removing only the inserted dispatch
and four help-string replacements restores the original two files byte-exact.
A first private reversal audit omitted one inserted newline and failed; fixing
that private reader established the reversal without changing product source.

Author SOURCE READY does not mean integration-ready: root must regenerate the
canonical CLI/golden outputs, reconcile the two setup handbook summary copies,
prove their equality and run the normal commit/integration gates. Those paths
are outside this six-path author partition. G9 and the interactive wizard,
other forge/infrastructure/device probes, cache and real-account certification
remain open.
