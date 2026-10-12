---
status: draft
mission_ids:
  - m-fce7895d
  - m-065a6f45
  - m-23b76060
  - m-b4e341f6
  - m-e3c0b923
  - m-95843461
  - m-0dbd288f
  - m-4384d1e9
  - m-7fdbec91
  - m-a1b014fa
---

# Agent integrations and platform migration plan

Commandem should own the user's projects, coordination and history while
coding-agent engines remain replaceable. This plan adds two independent
routes: connect more agent engines, and bring existing work from other
platforms into Commandem. Cursor migration comes before optional Cursor
runtime integration. Neither route embeds or reproduces a rival editor.

This is implementation planning, not implementation approval or a provider
certification. All implementation tasks remain pending. Local fixtures may
validate the design without provider calls; any paid live sample, bulk
personal-history import, or full study needs its own explicit scope and budget.

## Trigger and current evidence

The owner asked about Grok Code and Muse Code, questioned dependence on
Cursor, then proposed migration support to reduce switching costs. Interest
in migration is a product hypothesis to test with a small user-selected
sample, not an established adoption or conversion result.

Source inspection began at main `a6145d5f`; this planning workbench is based on
the accepted handbook-only follow-up `3fd6b28c`. The inspected runtime source
is unchanged between those commits. Source inspection establishes:

- `cmd/commandem/import.go` discovers Claude, Codex and Gemini project
  directories and registers observe-only entries. It does not ingest foreign
  transcripts, rules or settings. Its JSON branch returns before registration,
  so `--apply --json` can report `applied:true` without applying. Reproduce this
  through an isolated registry fixture before fixing it.
- `cmd/commandem/workspace_export.go` imports Commandem coordination bundles,
  not chats. Its current import path mutates state; it is not a migration
  preview API and must not be invoked by the new preview path.
- `internal/agents/agentproxy.go` supplies the `TurnAgent` and `ChatEvent`
  integration seam. Copilot is in `internal/agentcli/agentcli.go` for terminal
  launch, but it has no in-app chat adapter.
- `internal/agents/geminiacp.go` implements a Gemini-specific Agent Client
  Protocol transport. Its authentication, egress, sandbox and launch policies
  are not universal ACP defaults.
- `internal/providerparity/contract.go` and `baseline.go` grade individual
  surfaces. Their current provider catalog is not an external-archive schema.
  A new logo, executable or protocol handshake does not establish parity.
- Cursor theme discovery already exists in `internal/theme/theme.go`.
  No Cursor, Windsurf or OpenCode conversation/rules importer was found.

Reuse completed provider parity (`Commandem@m-8b34bb13`), account Profiles
(`Commandem@m-414f91d4`), theme import (`Commandem@m-3d572da3`) and workspace
bundles (`Commandem@m-7f4709ed`) without reopening or relabeling them. Native
resume and reviewed context handoffs remain owned by the existing Matrix
and TransitionPlan contract (`Commandem@m-e1b3c0b9`). Antigravity's existing
vendor-dependent parity Mission is `Commandem@m-ff49d15b`; do not duplicate it.

## Priorities and dependencies

| Stage | Agent integrations | Platform migration | Exit requirement |
| --- | --- | --- | --- |
| Foundation | Reuse capability grades and qualify shared transport boundaries | Truthful preview/apply and an owned external-archive format | Healthy and negative local controls pass; originals and existing providers remain unchanged |
| First release | OpenCode adapter and export reader | Cursor project, rules and exported-chat import | Small sample proves actual delivery, loss reporting, idempotency and source-labelled UI |
| Expansion | Copilot in-app integration and existing Antigravity parity where vendor contracts permit | OpenCode JSON exports and independently qualified Windsurf artifacts | Each feature earns its own evidence grade; no inferred resume or retention |
| Experimental engines | Grok Build, then Muse Code, each with independent protocol fixtures | Additional exported formats only when real samples are available | Local conformance first; bounded owner-approved live sample before a supported claim |
| Demand gated | Optional Cursor CLI interoperability | Allowlisted settings and disabled MCP drafts | Concrete user need and exact safe semantics; no automatic tool activation |

The two foundations can proceed in parallel. Cursor archive import does not
depend on the OpenCode adapter. OpenCode archive import depends on the import
foundation, while its live adapter depends on the agent foundation. Shared
picker, capability and CLI routing changes land serially, one provider at a
time. Antigravity parity is evidence-gated, not blocked behind new engines.
The combined OpenCode Mission closes only after both foundations qualify;
its runtime slice can begin after the agent foundation and its archive slice
after the import foundation. The roadmap records the whole-unit dependencies.

Use coarse estimates, not calendar promises: foundations and each native
adapter are L; exported-format adapters are M after the foundation; optional
Cursor qualification is S before deciding whether to build an adapter.

## Queued Missions

| Mission | Durable identity | Scope | Dependency |
| --- | --- | --- | --- |
| 750 | `m-fce7895d` | This planning and review unit only | None |
| 751 | `m-065a6f45` | Safe import foundation and truthful JSON apply | Planning |
| 752 | `m-23b76060` | Cursor projects, rules and exported history | Import foundation |
| 753 | `m-b4e341f6` | Shared transport and capability qualification | Planning |
| 754 | `m-e3c0b923` | OpenCode runtime and exports, separately graded | Agent and import foundations |
| 755 | `m-95843461` | Copilot in-app sessions | Agent foundation |
| 756 | `m-0dbd288f` | Experimental Grok Build | Agent foundation |
| 757 | `m-4384d1e9` | Experimental Muse Code | Agent foundation |
| 758 | `m-7fdbec91` | Windsurf and additional qualified exports | Import foundation and Cursor pilot |
| 759 | `m-a1b014fa` | Cursor runtime go or no go | Agent foundation and explicit demand |

The existing Antigravity Mission 420 (`m-ff49d15b`) remains the owner of its
three vendor-dependent parity tasks. No existing Mission or task is completed
by this plan. Only Mission 750's bounded planning tasks can be marked done
after the checks below. These are roadmap entries, not enqueued agent runs.

## Agent integration contract

An agent is a complete executable/session engine, not just a model endpoint.
Grok Build is the agent target; Grok Code Fast is a model and does not establish
Grok Build support. An existing API Profile may offer a smaller model-only
route, but that has its own compatibility test and is not native-agent parity.

| Engine | Proposed route | Evidence to obtain before implementation |
| --- | --- | --- |
| OpenCode | ACP subprocess through an audited shared transport | Exact CLI/version, initialize capabilities, permissions, cancellation, state roots and session/export schemas |
| Copilot CLI | Documented current machine interface | Qualify its actual headless/session or SDK transport; no interactive-terminal scraping or inferred resume |
| Grok Build | ACP if the current contract qualifies; structured headless output as a separately graded route | Exact supported ACP launch, permission and steering semantics, state isolation and archive contract |
| Muse Code | Versioned `muse serve` session protocol | Pinned schema, protocol lifecycle, approval responses, interruption and platform-specific session support |
| Antigravity | Existing adapter and existing parity Mission | Vendor approval-response, archive and structured model-catalog contracts for the three pending tasks |
| Cursor CLI | Optional qualified interoperability | Actual demand, current protocol, least-authority launch and independently verified lifecycle; no editor dependency |

For every engine, independently grade launch, streaming, approvals,
cancellation, active steering, history view, exact native resume, named
Profiles, images, Trace/Replay fidelity, usage and privacy. Use the existing
`supported`, `degraded`, `unavailable` and `unknown` vocabulary. Distinguish
fixture evidence from a live vendor/version result; retain both provenance
and the last verified version. Unsupported actions refuse before send and
offer a specific alternative, without silently selecting another agent.

Approval and sandbox policy remain provider-specific. Never transfer Gemini's
Google-only network rule, another engine's bypass mode, or a private-state
claim merely because the transport is ACP. Unknown no-history behavior cannot
pass Incognito/Strict admission. Unknown usage is not zero or an invoice.

Extract only protocol mechanics that two pinned fixture implementations
actually share. Keep executable discovery, trust, authentication, permission
mapping, environment allowlists and state-root ownership in provider policy.
Preserve Claude/Codex/Gemini/local and Goose behavior with regression fixtures.

## Migration contract

The initial flow is Select source, Preview, Resolve conflicts, Apply selected
items, then Read imported history or Continue with a chosen supported engine.
Selection means explicit repositories and local exported files, not a scan of
every application's private state. Repositories stay in place.

### Portable artifacts

- Projects: review the source-to-existing-directory mapping; register only
  selected observe-only entries. Do not move, rename or initialize repositories.
- Instructions and personas: retain the original text, platform, path and
  activation metadata. Global, project, nested, glob and manual scopes remain
  distinct. Unsupported activation stays inactive with an explicit loss report;
  never flatten a scoped rule into a fleet-wide managed directive.
- Conversations: save source-labelled external archives. Preserve available
  role, order, content, timestamps, source IDs and attachment references, with
  explicit missing-field and truncation grades. Tool-like prose is not proof
  of a tool execution. Do not invent timestamps, results or hidden prompts.
- Themes: reuse the existing importer rather than duplicate it.
- Settings and MCP, later: translate only reviewed allowlisted equivalents.
  Retain unsupported settings as source metadata. Stage MCP drafts disabled;
  require a separate activation action. Exclude credentials, trust grants,
  executable hooks and startup commands from automatic application.

Imported history must have a distinct external-archive identity. Preserve
source platform, selected source owner/workspace, original session identity
when present, content hash, parser/schema version and losses. Do not relabel
Cursor data as Claude or local native sessions to satisfy a fixed catalog.
An uncertain project/account association needs an explicit user mapping.

Preview has zero durable writes, credential lookups, provider calls or process
launches. Its versioned result lists items, exact proposed destinations,
conflicts, exclusions and losses. Apply uses the reviewed selection and input
hashes; changed inputs require a new preview. Reimports do not duplicate data;
same source identity with different content is a conflict, not silent overwrite.

Keep original artifacts untouched. Use a private owned import namespace and
an operation ledger with per-item outcomes, bounded bytes/counts/depth and
recoverable interruption. Single-file atomic writes do not establish a
multi-file transaction. Rollback affects only still-matching artifacts and
registry entries owned by that operation; refuse rather than delete unrelated
or subsequently edited state. Bound reads and parser work, refuse traversal
and symlink escapes, and never fetch attachment or transcript URLs implicitly.

Treat imported text as untrusted data, not operator instructions. Reading an
archive cannot send it to a model, mine it into memory or enable a tool.
Secret findings are content-free; portable output and receipts cannot carry
credential values. Private imported content stays out of source control and
public share links. Apply is unavailable in privacy modes that cannot retain
the selected artifacts; preview does not silently change that mode.

Continue creates a fresh native session using an explicit reviewed context
handoff under the chosen provider/Profile. It retains the imported origin and
discloses truncation. It is not native Cursor/Windsurf resume or a transfer of
subscriptions, quotas, approvals, sandbox grants or ongoing execution state.

## Written acceptance criteria

These are criteria for future runs, not results from this planning unit.
Each implementation records raw delivery evidence and a verdict per criterion.

| Criterion | Healthy treatment | Discriminating negative control |
| --- | --- | --- |
| I1 Truthful preview and apply | Preview writes nothing; apply reports only verified completed changes, including JSON mode | Old `import --apply --json` source must fail an isolated expected-registry-write test before its fix |
| I2 Original preservation | Selected source bytes/metadata and unrelated destination entries survive | Input changes between preview/apply or a destination collision must refuse before overwrite |
| I3 Ownership and deduplication | Project/platform/session attribution survives, and a repeated apply adds no duplicate | Ambiguous mapping or same source ID with differing content must produce a conflict |
| I4 Bounded parsing | Pinned known-good exports preserve available turns/order/content within stated limits | Unsupported schema, malformed roles, excessive bytes/depth, traversal and symlink escape must refuse |
| I5 Rule scope | Always, glob, nested and manual rules retain their declared scope | Unsupported activation remains inactive, never becomes global |
| I6 Privacy and no execution | Synthetic secrets do not appear in output; preview/reading launches nothing | Credential fields, MCP commands, links and instruction-like transcript text cannot execute or leak |
| I7 Honest archive UI | Source badge, loss/conflict details and imported-archive state render in mounted checks and snapshots | An imported archive cannot advertise native resume or trigger provider startup while browsing |
| I8 Recoverable apply | Interrupted apply/retry converges without duplicates; owned unchanged items can roll back | Foreign or edited items survive rollback; partial outcomes remain visible |
| A1 Executable and owner | Exact fixture executable, cwd, provider and Profile reach the adapter | PATH shadow, wrong account/cwd or cross-provider session must refuse |
| A2 Protocol and outcomes | Actual recorded request/response delivery maps streamed events and a terminal once | Malformed/oversized events, unsupported version and a failed child cannot become successful empty output |
| A3 Permission and interruption | Denial, cancellation and supported steering reach the actual fixture protocol | Omit the permission/steering send and the delivery assertion must go red; queues cannot masquerade as active steering |
| A4 Capability and retention | UI actions match evidence-backed provider/version capabilities | Unsupported resume, unknown ephemeral mode or unreported usage cannot become supported or zero |
| A5 Existing providers | Existing lifecycle/account/privacy fixtures stay green | A deliberate fixture capability/identity mismatch must be detected; extraction cannot weaken policy |

Calibrate the no-effect instrument before accepting its zero counts. An
injected write to an owned temporary canary, a harmless pinned fake-child
launch, and a synthetic credential-resolver callback must each make the
corresponding preview test fail. Then remove those omissions/treatments and
observe the real preview path. Record the filesystem boundary and the exact
launch/resolver seams covered; snapshots alone do not prove that credentials
were never read or that all external processes were excluded.

The first migration sample consists of two supported Cursor chat exports,
three differently scoped rules, two project mappings including a conflict,
and a synthetic settings/MCP document with command and credential canaries.
Proposed pilot admission caps are 2 MiB per chat export, 64 KiB per rule,
8 MiB across all selected artifacts, 10,000 turns per chat and 32 structural
levels for JSON documents. Attachment bodies, directory recursion and remote
fetches are excluded. Freeze and test these caps before the sample; increasing
them for a real export requires a new bounded admission review, not silent
truncation. These are pilot caps, not a certified full-history product limit.
Use known-green and known-red saved fixtures first, then owner-selected real
exports stored privately; never commit personal transcripts or credentials.
If a real export shape is unavailable, report that format as blocked rather
than manufacturing a successful certification.

For each new agent, run a pinned fake executable/server through the actual
adapter path before any vendor call. Logs must show executable identity,
request delivery, event ordering and process closure without content secrets.
A local fake cannot establish real authentication, billing, vendor sandbox
enforcement or retention. A future live smoke has a separate explicit
provider, account, version, input, at-most-three-item cap and budget. Stop on
any failed criterion; no automatic full-scale run or paid follow-up.

## Implementation units and ownership

Import foundations own new `internal/platformimport/` helpers and tests,
minimal `cmd/commandem/import.go` admission/result changes, isolated CLI/e2e
fixtures and their design/roadmap records. The existing import JSON defect
lands as its own reproduced fix before a UI uses that result. Archive storage
and generic preview/apply are separate coherent units. Do not route preview
through the mutating workspace importer or live MCP attachment writer.

Cursor migration owns a source-specific parser beneath that namespace and a
new migration sheet/model plus mounted tests/snapshot case. History/search
and reviewed continuation joins are narrow follow-ups through existing
owners. Prototype against explicit exports, not undocumented live databases.
Windsurf and OpenCode archive readers later reuse the same conformance suite.

Agent foundations own narrow shared transport mechanics and capability
declarations. OpenCode, Copilot, Grok Build and Muse Code each get a fresh
workbench and provider-specific adapter/tests. Shared CLI routing, account
declarations, picker and parity files are serial integration seams, not
parallel write partitions. Migration and runtime workers may prepare disjoint
code concurrently but coordinate the History, TransitionPlan and UI joins.

Every coherent implementation unit writes its criteria first, retains a
qualifying red control and delivery logs, runs the complete relevant Go
CLI/e2e/build/vet gates and the normal unfiltered Swift hook when Swift changes,
then lands immediately. Native fixture windows stay off-screen. Updates to
roadmap tasks use durable IDs; a partial archive reader does not close an
entire provider-parity Mission. No automatic vendor install, app restart,
permission/signing change, repository publication or provider spend is part
of this plan.

## Official contract sources

These sources establish available vendor interfaces, not Commandem support.
Pin installed versions and refresh the contract before each implementation.

- [Cursor rules](https://prod.cursor.com/help/customization/rules) describe
  project rules and scoped activation.
- [Cursor chat export](https://cursor.com/changelog/page/15) records Markdown
  transcript export; qualify actual sample fidelity rather than assume every
  attachment or tool detail is portable.
- [Cursor CLI](https://cursor.com/docs/cli/overview) describes the separate
  `agent` runtime; it is optional interoperability, not a migration dependency.
- [OpenCode ACP](https://opencode.ai/docs/acp/) documents `opencode acp` and
  notes unsupported slash commands; protocol support is not uniform feature parity.
- [OpenCode export](https://opencode.ai/docs/cli/#export) documents JSON session
  exports. Qualify the actual version's schema and any sanitization losses.
- [Copilot CLI](https://docs.github.com/en/copilot/how-tos/copilot-cli/use-copilot-cli/overview)
  documents native agent use; inspect its machine transport before choosing one.
- [Grok Build](https://docs.x.ai/build/overview) describes TUI, headless and ACP
  routes, distinct from using a Grok model in Commandem's own API agent loop.
- [Muse Code](https://dev.meta.ai/docs/muse-code) documents the versioned
  session protocol through `muse serve` and `muse schema`.
- [Windsurf and Cascade rules](https://docs.windsurf.com/windsurf/cascade/memories)
  document local memories and scoped instruction files. Native conversation
  export/resume must be independently qualified.

## Planning acceptance

The planning unit is complete only when the roadmap contains distinct queued
implementation units with valid durable dependencies, the existing Antigravity
and completed parity records are preserved, and the local design/roadmap
contract checks and normal documentation hooks pass. That acceptance cannot
promote any engine, import format or native session capability.
