---
mission_id: m-29151c24
---
# Bounded free GitHub status foundation

Task `t-78bcab86` is one internal-only slice of G9 (`t-86f08e16`). The
parent remains open. These criteria precede tests and implementation. There
is currently no forge item in the setup inventory; its omitted-kinds field
honestly names `forge`. This unit will not change that output.

## Trigger and source

The approved accounts-wizard design names a free `gh auth status --json hosts`
probe. Current `internal/setupstate` implements only agent probes; the doctor
and clis GitHub branches separately run the legacy human command. Neither
branch changes here. The missing internal feature is not an observed false
status, and an absent symbol's compile error is not semantic RED evidence.

Installed `gh --version` and help-only inspection identified 2.85.0. No real
authentication command ran. The upstream tagged implementation was read on
2026-10-18:
<https://raw.githubusercontent.com/cli/cli/v2.85.0/pkg/cmd/auth/status/status.go>.
Its typed JSON has `hosts`, keyed by host, containing account entries with
`state`, `active`, and `host`; the states are `success`, `error`, and `timeout`.
The `--active` flag selects the active entry per host. JSON output exits zero
even for authentication problems and for no configured hosts. Without
`--show-token`, its exporter removes `token`. Fixtures below are synthetic
instances of that tagged shape, not captured owner-account output. The
published entry also has identity, token-source, scopes, and optional error
text; none will be projected or interpreted as status by this feature.

## Frozen internal contract and policy

New files only: `internal/setupstate/probes_infra.go`, its sibling test, and
this document. Proposed Go API: an in-memory `GHStatusEvidence` with authored
`State` and `Reason` strings, a pure parser, and a `GHProbeRunner` whose binary,
environment and bounded timeout are explicit inputs. A missing/non-absolute binary or nil
environment refuses without launch; an explicitly empty environment is allowed. This is not a persisted
schema, cache, CLI response, permissions producer, or account registry.

1. A nonempty object of hosts with exactly one active, matching-host entry per
   host, all `state: "success"`, yields `ok` / `gh_active_status_success`.
   A successful active entry is never outweighed by an inactive account.
2. The tagged no-host representation `{"hosts":{}}` yields `needs_setup` /
   `gh_no_configured_hosts`. It reports configuration absence, not token
   revocation or the effectiveness of any sign-in remedy.
3. A known active `error` yields `unknown` / `gh_active_status_error`: upstream
   can put connectivity and authentication failures in that same state, so
   this unit cannot call it signed out. Active `timeout` yields `unknown` /
   `gh_active_status_timeout`. Across hosts, error precedes timeout; neither
   permits overall `ok`. This is deliberately not per-host readiness.
4. Missing/null/wrong-type root or hosts; an empty host key or host entry list;
   missing/nonboolean active; no active or multiple active entries; mismatched
   host; missing, wrong-type, or unknown active state; invalid UTF-8, oversized
   output, trailing JSON, and duplicated core fields yield `unknown` /
   `gh_status_invalid`. Literal, escaped and case-alias duplicates of known
   core fields are ambiguous. Unknown future fields, including repeated
   unknown fields, are ignored. A single recognized-field case alias is accepted
   consistently with Go JSON field matching; a second case-folded occurrence
   is refused. Host-map keys use exact decoded spelling: duplicate decoded
   keys are refused, while differently cased host keys remain distinct and
   each entry must match its own exact key. No hostname canonicalization is
   inferred. Inactive entries require a valid boolean
   `active` marker but do not furnish success or failure evidence.
5. The runner's only argv is `auth status --json hosts --active`; never
   `--show-token`, `--jq`, login, refresh or any action. An explicit binary
   is used by tests; there is no collector or CLI callsite. The default timeout
   and upper bound are the existing three seconds; stdout is bounded at the
   existing 32 KiB limit and stderr is discarded. Nonzero exit or launch error
   yields `unknown` / `gh_probe_failed`; unavailable binary yields
   `gh_probe_unavailable`; parent cancellation yields `gh_probe_cancelled`;
   own deadline yields `gh_probe_timeout`. An unsuccessful process can never
   become healthy through parseable partial output.
6. Every started direct child is waited before return. Tests prove only the
   exact owned fake child, not containment of arbitrary descendant processes.
   Existing 100 ms pipe-drain WaitDelay is retained. No global or real-OS
   lifetime guarantee is inferred.

## Criteria and discrimination before treatment

The new parser/runner has no executable implementation on current main.
Initial source authoring must be graded as new feature work. A deliberately
unsound exit-zero/always-success variant will be saved privately and run
through the same tests before the correct implementation. It must fail known
active-error, timeout, empty, malformed, ambiguous-core and mixed-host
negatives while a genuinely successful fixture remains healthy. This proves
the instrument distinguishes outcomes; it does not convict a shipped parser.

The matching suite will exercise all policy rows above, including exact case
and escaped duplicate-core spellings, inactive error beside active success,
all-success hosts, mixed failure hosts, unknown-field compatibility, invalid
shapes, size boundaries, and UTF-8. Output will contain only the two authored
fields even when input includes synthetic login/email/token/error canaries.

The real process instrument will use an owned fake executable in a private
HOME/support/TMP, log its exact received argv, and emit each tagged fixture.
It must prove healthy and exit-zero-error distinctions; nonzero plus healthy
JSON stays unknown; oversized output refuses; parent cancellation and a
short injected deadline join that exact process. A receipt must show that
the fake actually started before any cancellation/deadline verdict. The
private tree is compared before/after, excluding only explicit instrument
receipts; product stdout/state never contains a path or synthetic secret.
No production notification, owner registry, real gh account or provider is
read or written.

Focused normal/race setupstate tests, affected vet/build, source pins and
normal commit hooks are required before READY. The root owns roadmap updates
and integration. No full repository gate, native build, network provider,
login, spend, install, push or restart belongs to this unit. Readiness of
GitHub on the owner's machine remains unobserved.

## Measured result and limits

On 2026-10-18, the intentionally unsound private overlay produced 45 failing
nodes and 12 healthy passing nodes. Its failures include active error despite
exit zero and healthy JSON despite exit nonzero. Those are semantic controls
for this **new feature**, not evidence of a shipped defect. The matching 57-node
suite passed normally and under the race detector. The complete affected
`internal/setupstate` package passed 171 nodes normally and 171 under the race
detector, with no failures or skips; affected vet and build passed too.

The process tests delivered the exact five status arguments, observed a direct
child start before cancellation/deadline, checked its PID absent after return,
and preserved the private home tree. These receipts do not prove arbitrary
descendant containment. Before final qualification, source review tightened
absolute-binary admission so a caller cannot accidentally trigger implicit PATH
lookup. Earlier passing receipts are retained separately; no real gh was run.

No collector calls this runner yet. Forge inventory, per-host account routing,
real CLI/API compatibility beyond the tagged source contract, account usability,
network reachability, sign-in remedies, and native application behavior remain
unqualified. G9 remains open.
