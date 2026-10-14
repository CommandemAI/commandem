---
status: implementing
mission_id: m-7aaf3a41
task_id: t-e07d9c28
---

# Coherent Mission 772 template audit unit

## Trigger, evidence, mechanism and scope

The interim handoff queues the complete A5 candidate
`be31fd10c2520dd92b446254de36cfd819dd517a` for coherent Mission 772
integration. Source review against accepted main
`a07171a3fbaf8714ec9e430c48300ca38388b780` found no upstream change in
`internal/swarmtemplate` since the candidate's whole `4ba5b478` parent.
The candidate changes five files together: store/history/list behavior,
rendered custom parameters, and the corresponding existing/new tests.
`Store.History` changes from two returns to three, so its caller migrations
must travel with the production files. Current main and the queued S11
web/MCP/queue candidate contain no template CLI or `History` consumer.

The exact source mismatch is in the candidate's new recipe custom-parameter
path. Template parameter/placeholder matchers admit hyphens. `renderTask`
accepts a declared `review-team` token but delegates to `recipe.Render`,
whose matcher excludes hyphens. A recipe containing `{{review-team}}`
therefore reaches a successful return with the token still present. The
existing `audience` test does not exercise this accepted parameter shape.
At source review this was a reconstructable static finding; the later
qualifying compiled RED is recorded below.

The fresh durable workbench is `codex-772-template-audit`. It will preserve
the original candidate branch and apply its complete five-file committed
delta without committing. Its additional scope is one new delivery test
file, this causal design and one selected bounded pending Mission 772 task.
The existing shared recipe renderer, CLI dispatch, S11, accounts, providers,
Swift, owner settings and other workbenches are outside scope. No treatment
may precede the new control's actual qualifying compiled RED.

## Criteria written before new controls or execution

| ID | Required observation and discriminating control |
| --- | --- |
| C1 | A declared hyphenated parameter must reach the actual `TaskFor` recipe getter once and produce the exact resolved task in the requested destination context. The candidate's expected negative is a successful return containing the original hyphen token; Parse/Render/getter/destination setup failures are INVALID. |
| C2 | The same declared parameter must work through an explicit roster and the actual `WorkerTask` path. A shared-recipe underscore parameter is a second known-working control. These must pass while C1 fails, so a broken general pipeline cannot masquerade as the hyphen defect. |
| C3 | A recipe parameter containing quotes, newlines, TOML-looking worker tables, nonidentifier literal braces and a literal `{{project}}` remains one opaque supplied value. The recipe's own destination `{{project}}` resolves separately. No recursive interpretation, new roster, target mutation or second parsing pass is introduced. This follows the current recipe engine's single replacement pass. |
| C4 | The complete five candidate file pins remain exact during baseline preparation; the new controls use current candidate APIs. The shared renderer is unchanged. Only the delivered wrong task string qualifies the new RED; compilation, source mismatch, unsupported schema, getter non-delivery or failed positive controls is INVALID. |
| C5 | Retain natural terminal, private logs and actual per-criterion verdicts. No Go, provider, native, baseline, treatment, hooks, commit or land is authorized by this source-only packet. Future compiled RED, treatment, restored affected/full gates and serial landing need explicit root coordination. |

## Candidate mechanisms and limits retained

The candidate stages exact 0600 bytes, syncs/closes them, and uses exclusive
hard-link publication before syncing directories. It also preserves named
unsupported versions, quarantines empty legacy versions, and exposes per-version
problems while retaining usable history/list entries. These are candidate
source mechanisms, not new runtime or crash-durability acceptance claims.

`TestTemplateSaveIsAtomic` manually writes a hidden staging filename which the
old filename scanner also ignored. It does not interrupt `Save` or establish
a discriminating negative for the changed publication order. Preserve that
test and its narrower staging/history/permissions evidence; do not report
its name as a measured crash-durability result. Future template CLI work must
handle the third `History` result and `Summary.Problems`/zero usable version
explicitly. The current queued S11 candidate adds no such caller.

## Actual status

The criteria were written first. The exact whole five-file candidate was
adopted without a commit and its original branch is preserved. The selected
pending task is `t-e07d9c28`; canonical isolated roadmap edits preserve every
other task, comment and Mission field. P1 account draft/private accepted RED
and the archive-search work remain frozen.

### Actual baseline: qualifying compiled RED

The root-released short baseline compiled only the two new registered methods
using the absolute cached Go 1.27.2 toolchain, jobs 2, nice 15, offline module
resolution, a curated credential-free environment and short physical private
native HOME/TMPDIR. It ended naturally at 2026-10-13T17:59:34.981999Z with
exit 1 after 2.126 seconds. The sole leaf failure was the shared recipe hyphen
case: `For {{review-team}} in alpha at /fixture/alpha` was returned instead of
`For reviewers in alpha at /fixture/alpha`.

C1 passed its setup and delivery guards: the declared plan value was present,
the actual recipe getter ran once, no error was returned, and exact destination
context reached the text before the wrong-task assertion. C2's worker-hyphen
and shared-recipe underscore controls both passed. C3's actual recipe getter
ran once and the exact opaque payload, unchanged roster/target and separate
destination substitution passed. C4 had no compile, Parse/Render, getter,
context or other INVALID failure, with all twelve scoped/protected pins and
the empty index unchanged. C5 retained natural terminal, private raw JSON,
empty stderr, waited/reaped direct child, empty group and no observed matching
owned start identities. Process observation is partial, not proof of every
OS process's absence. There were three healthy test nodes and zero skips.

Root read the actual receipt, raw wrong-text assertion and opposite PASS
witnesses and accepted this as the qualifying compiled RED before treatment.
The raw stdout SHA-256 is
`9c53de6caa154755d9bfe888b5ab0565228736eb5a70ad099d5788d7ce0ccae4`.
Exact pre-fix whole-candidate source, controls and private negative receipts
remain preserved. No timing comparison, global machine quietness, store crash
durability, future CLI acceptance or full Mission completion is inferred.

### Narrow treatment source, not yet executed

The local `renderTask` bridge now maps each declared hyphen key to an unused
identifier understood by the unchanged recipe matcher. It copies the custom
map only when a bridge is required, avoids collisions with declared keys and
other temporary identifiers, and rewrites only original placeholder tokens.
Parameter values enter only the recipe engine's single replacement pass, so
their braces cannot be interpreted recursively. The original plan/parameter
map is unchanged; reserved variables still use the recipe engine's cached
context, unknown keys retain refusal, and task bounds/roster semantics remain.

The shared recipe renderer and all test sources remain unchanged. Treatment
GREEN, affected/full normal gates, hooks, commit and serial landing are NOT RUN
and HELD until fresh root coordination. No baseline replay, provider/native
call, owner settings scan or source-origin push has occurred.
