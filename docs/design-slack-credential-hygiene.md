---
mission_id: m-4416d62a
---

# Slack installation credential hygiene: preregistration

## 2026-10-15 takeover and calibration correction

The preregistration below is preserved as written before execution. Its old
source premise is superseded: current main `590949fa` contains `2723448df`,
which already routes installed Slack arguments through `--webhook-file` and
stores a supplied URL in a 0600 file. No new argv-exposure fix is assumed.

The first actual-handler baseline on current main was **INVALID**, not RED:
observer controls passed, but C3 expected only two manager calls. The shared
installer deliberately unloads the legacy label before unloading/loading the
current label. Before re-execution, C1/C3 are corrected to require exactly three
owned fake-manager calls, including their exact private-HOME paths: legacy
unload, current unload, current load. The observer now counts the supplied
credential rather than a fixed canary identifier. Any different call sequence,
HTTP attempt, malformed artifact or credential-bearing diagnostic remains
calibration-invalid. A valid GREEN means the old exposure is already fixed;
it will not be presented as a new RED/GREEN implementation.

Original C4-C6 are prospective scope, not qualified acceptance or permission
to run full suites, install or land. Current coordinator rules authorize only
focused tests and normal commits in this same workbench; the coordinator
integrates ready work. No real manager, webhook or provider is invoked.

### Verification verdict

Current production code was unchanged throughout the calibrated witness:
base `590949fa`, existing security implementation `2723448df`. The original
expected exposure RED did not reproduce: the corrected witness passed. This
is verification of an existing fix, not a new product RED/GREEN result.

| Criterion | Observed result |
| --- | --- |
| C1 artifact exposure | PASS after calibration correction: independently decoded arguments exactly identify the executable, Slack watcher, `--webhook-file`, owned secret path and 7s interval; zero credential occurrences or credential arguments. |
| C2 discriminating observer | PASS: content-free reference accepted, credential-bearing control detected, malformed XML rejected. |
| C3 safety | PASS: exact three fake-manager calls under canonical private HOME; zero HTTP transport calls; no real manager delegation. The first execution was INVALID because the original two-call expectation was wrong. |
| C4 private file | Generated file is regular, inside fixture support, mode 0600, and contains the supplied credential. Broader input bounds, link/ownership admission and hostile-filesystem guarantees were not tested or implemented by this unit. |
| C5 compatibility | Focused existing Slack tests pass, including flag/environment precedence, file/preference resolution and HTTPS refusal. Watch/interval preservation is checked in the real installed artifact. |
| C6 integration | Focused checks only, per current coordinator scope. No full Go acceptance, native service execution, Linux artifact execution, installation or land claimed. |

Final focused command (isolated HOME/support, `GOMAXPROCS=2`):

```sh
nice -n 10 go test -p 2 ./cmd/commandem \
  -run '^(TestSlack|TestResolveSlackWebhookURL)' -count=1 -json -timeout 2m
```

Natural exit 0. Private JSONL and exit receipts, including the initial invalid
execution, are retained under support
`orchestration/evidence/codex-steering-slack-20261015/`. No secret or artifact
contents are committed. The old duplicate implementation task is superseded by
the shipped fix; this unit adds its independently calibrated artifact witness.

## Original preregistration (historical)

Registered before baseline test authorship or execution. Runtime is HELD.

Trigger/evidence: the current Slack handler constructs installed service arguments
with --webhook-url followed by the resolved webhook value. Existing shared service
renderers persist those arguments. This unit will establish the exact existing
artifact exposure through the unchanged real Cobra Slack handler and public
SlackInstall path before any product treatment. Source inspection alone is not
reported as compiled RED.

C1. A compiled existing-code baseline supplies one synthetic webhook credential to
Cobra's actual slack --install handler, with isolated canonical HOME/support and
PATH containing only an owned fake launchctl. The real production installer must
write exactly its own expected plist and the fake manager must record precisely
unload then load. Independently decoded ProgramArguments, watch/interval, and raw
artifact bytes establish delivered setup. Desired hygiene means the synthetic
credential occurs nowhere in the installed artifact or service arguments. The
current credential occurrence is the intended RED, not a calibration failure.

C2. The artifact observer admits a known content-free reference and detects a
known credential-bearing ProgramArguments control; malformed/missing plist data
is INVALID rather than a clean credential result. Controls use the same observer
as C1. No observer mutation or actual service launch is needed.

C3. Safety calibration must show exact private HOME/support containment, two
owned fake-manager calls, no real manager delegation, and zero HTTP transport
calls. The existing http.DefaultClient seam is replaced only within the test by
an always-refusing counting RoundTripper; no provider URL is contacted, even if
handler ordering regresses. CLI output diagnostics expose only fixed categories,
counts, modes, and booleans, never webhook values or raw artifacts.

C4. AFTER an actual compiled C1 RED, treatment must retain only an explicitly owned
mode-0600 bounded private credential file and pass only its reference into the
installed service arguments. Public plist/unit files may remain non-secret. No
secret preference key or shared launchd/runtime change is authorized. Reject
missing/empty/oversized/nonregular/symlink/unsafe-owned-state input without echo
or service mutation. Exact refusal criteria and supported source precedence will
be pinned before treatment execution. This is presently PENDING, not a baseline
assertion against nonexistent future helpers.

C5. Preserve supported direct flag/environment behavior and watch/interval
semantics. Replace the unsupported prefs-help claim with actual supported inputs.
Secure file input avoids requiring a raw secret in the invocation; direct raw
flag compatibility is not a claim that the invoking user's argv has no secret.
The credential hygiene claim concerns installed service arguments/artifacts.

C6. Full local source/CLI acceptance, appropriate race, vet/build, mandatory normal
hooks, root-owned task completion and immediate DRYRUN land are required before
completion. No real settings, owner HOME, launchctl/systemctl, service, webhook,
network, installation, restart, provider, publication or push is allowed here.

Calibration INVALID: compile failure, missing/invalid artifact, missing/extra
manager calls, unsafe path escape, any attempted HTTP transport, malformed
observer control or timeout. Stop on invalid design; do not infer product RED or
retry automatically. Both intentional C1 RED and C2 differing outcomes must be
real compiled evidence before treatment. Baseline uses the actual Cobra handler,
not compiled main startup or a live Slack API; Linux unit exposure remains source
inspection until a separately authorized isolated platform witness.

Current state: criteria SOURCE ONLY; baseline/control tests NOTRUN; treatment
NOTSTARTED. Mission/task IDs are assigned canonically in a private planning
registry, then only that new block is carried into the durable workbench.

## Source preparation ledger

The durable workbench is based on accepted `5247ff61`. Source inspection confirms
that `cmdSlack` passes the resolved URL in `--webhook-url` arguments to the public
`launchd.SlackInstall`; no Slack-specific credential store exists. Baseline source
will use the existing Cobra handler, private-HOME/fake-launchctl PATH seam and
HTTP-client injection. It does not require any new production seam. This covers
the real handler/installer and artifact generation, not separate compiled main
startup, native service execution, or the Slack API.

Canonical new Mission `m-4416d62a` and pending task `t-113a4dff`
were generated through an isolated private registry and planning copy using
`commandem roadmap`, with autosync disabled and DRYRUN. Only that exact new block
was copied into this workbench; existing records and bytes were preserved.
Display order is provisional and may change at final whole-main integration.
The first task-ID migration refused the private project alias; the private
registry name was corrected to the exact manifest name before the successful
canonical migration. Neither attempt touched the owner registry or workbench
foreign records.

Criteria and baseline source: SOURCE ONLY. Baseline C1 RED, C2 observer controls,
C3 safety calibration, all compilation/execution, product treatment, full gates,
commit and land: NOTRUN or NOTSTARTED. The coordinator owns runtime release and
final ordinal/trailer. Corrected Mission 610 acceptance remains a separate unit.
