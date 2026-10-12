---
status: draft
mission_id: m-b4e341f6
---

# Version-scoped external-agent declarations

## Trigger, evidence and mechanism

The owner requested more coding engines and platform portability. Mission 753
needs capability declarations before adapters can safely advertise behavior.
Inventory at accepted main `36261eb5` found `providerparity.Contract`: a fixed
four-provider, default/named-Profile catalog of shipped surface grades. It
does not carry vendor, transport, protocol, adapter or platform versions, nor
streaming/approval/steering declarations. Its `Level` vocabulary is reusable;
its closed provider identity and complete catalog are deliberately unchanged.

The new pure `internal/agentcapabilities` package describes one exact engine,
vendor version, transport, protocol version, adapter revision, Profile and
platform. It does not resolve executables, launch agents, read state, query
credentials, apply policy, or change the shipped catalog. An omitted claim,
unknown grade, unqualified evidence or mismatched scope refuses admission.
External archive viewing and exact native resume are separate capabilities.
Unknown usage has no numeric default. Private modes have independent claims:
a transport handshake cannot establish retention or Incognito/Strict support.

## Criteria written before controls

All controls use synthetic declarations and supplied data, with no vendor
process or model call. Test logs must identify the exact case and supplied
scope/evidence category, without recording message bodies or credentials.

| Criterion | Healthy treatment | Discriminating refusal/control |
| --- | --- | --- |
| C1 Exact scope | An exact synthetic scope resolves its own explicit claim | Changing any engine/version/transport/protocol/adapter/Profile/platform field refuses; a compiled scope-guard omission must fail the same assertion |
| C2 Evidence boundary | Delivered fixture evidence admits only fixture use; delivered live evidence admits live use | Documentation, missing evidence, undelivered evidence and fixture-to-live promotion refuse; a compiled evidence-guard omission must fail the same assertion |
| C3 Capability isolation | Explicit streaming support is independent of approvals, cancel, steer, histories, resume, Profiles, privacy and usage | Omitting each claim returns unknown/refusal; archive support cannot grant native resume; unknown privacy cannot admit a private mode |
| C4 Structural admission | Supported/degraded claims have bounded, valid-UTF-8 evidence; unknown/unavailable claims remain descriptive | Unknown schema/grade/capability, duplicate claims, wildcard scopes, invalid UTF-8 and invalid metadata refuse before resolution |
| C5 Determinism and ownership | Resolution returns a copy and never mutates the caller's declaration | Mutating returned metadata cannot alter future resolution; unrelated malformed claims refuse the whole declaration rather than partially enabling it |
| C6 Honest qualification | Existing support-grade strings are reused and documented interfaces remain unqualified | No production provider declaration or runtime wiring is added; no fixture result is labeled live certification |

The first control phase is held until the root assigns a serialized narrow
Go window. Execute exact compiled scope/evidence omission controls first,
restore the guards, then the complete package suite and race check. Retain
every actual negative, invalid control and restored run. No full CLI/e2e,
commit, hook or land runs until the root schedules final integration.

## API and trust boundary

`Declaration.Validate` checks the complete record; `Resolve` validates the
whole declaration and exact requested scope before returning a claim.
`Require` admits only `supported`, delivered qualification with an explicit
fixture or live requirement. Degraded behavior needs a separately reviewed
call path; it is not silently admitted here. Documentation can be retained
on unknown/unavailable claims but cannot satisfy qualification.

Evidence reference and digest are caller-supplied provenance, not an
attestation. This package does not open that reference or authenticate a
claimed run. The integration owner must independently review the supplied
evidence and exact scope before trusting a declaration. A malicious caller
can fabricate metadata; this is a deterministic contract, not an authority
broker or proof that a vendor enforces a sandbox.

## Official interface inventory, not a support matrix

Reviewed on 2026-10-11. No installed vendor version, negotiated protocol,
account, retention, cost or native session was qualified in this unit.

| Engine | Documented candidate interface | Remaining qualification |
| --- | --- | --- |
| OpenCode | [ACP docs](https://opencode.ai/docs/acp/) describe `opencode acp`, stdio JSON-RPC and editor integration; some built-in slash commands are excluded | Exact build/schema, permission and cancellation delivery, state roots, steering, native resume and private retention |
| Copilot CLI | [Official usage](https://docs.github.com/en/copilot/how-tos/copilot-cli/use-copilot-cli/overview) documents interactive approvals, stopping, resume and named configuration roots | Actual machine transport/version and Commandem-owned approval/cancel/steer integration, Profile isolation, history and privacy |
| Grok Build | [Official overview](https://docs.x.ai/build/overview) distinguishes a coding engine with TUI, headless structured output and ACP from the model API | Exact ACP launch/schema and provider policy, permission/steering delivery, native state and privacy |
| Muse Code | [Official overview](https://dev.meta.ai/docs/muse-code) documents versioned `muse serve` and `muse schema`; some features vary by build/platform | Selected schema/platform lifecycle, approval/cancel/steer mapping, state ownership and retention |
| Cursor CLI | [Official overview](https://cursor.com/docs/cli/overview) documents the separate `agent` CLI, print mode, resume and sandbox controls | Explicit demand first, then exact machine protocol/version, policy, lifecycle and state qualification |

These pages are evidence that candidate interfaces exist, not Commandem
support declarations. No universal ACP policy is extracted. Gemini's
Google-only egress, authentication, workspace sandbox and stdin workaround
remain owned by its existing adapter. Current Claude/Codex/Gemini/local
catalog and lifecycle behavior are untouched.

## Actual bounded controls and verdict

The root assigned this narrow window after the prior import-contract control
terminal. An immediate named toolchain census had no match. All four runs
used `GOMAXPROCS=2`, `nice -n 15`, `-p 2`, uncached tests and umask `022`;
raw generated logs were subsequently made `0600`. No compiler, hook or test
run was launched before that handoff.

1. **Scope omission RED:** removing only the exact-scope equality guard
   produced exit 1 and seven intended assertions, one per identity field.
   The healthy exact scope still resolved, and the log records the supplied
   synthetic engine/version/transport/protocol/adapter/Profile/platform.
2. Restore that guard byte-exact, then **evidence omission RED:** removing
   only the fixture-to-live admission guard produced exit 1 and one intended
   assertion. The real `Require` path incorrectly accepted fixture evidence
   for a live requirement. Neither run had a compile error or unexpected
   failing assertion. These are deliberate omission controls for a new
   contract, not evidence of a previously shipped adapter defect.
3. Restore both guards byte-exact, then **treatment GREEN:** the complete
   package suite returned exit 0, 128 passing test/subtest terminal nodes
   across 11 top-level methods (123 leaf cases), zero failures/skips, package
   duration 0.013 seconds.
4. **Race GREEN:** the same complete package suite returned exit 0, the same
   128 passing terminal nodes, zero failures/skips, package duration 1.020
   seconds. Those durations are Go package elapsed values, not whole-tool
   startup or a hard latency bound.

| Criterion | Verdict | Actual evidence |
| --- | --- | --- |
| C1 | PASS | Seven qualifying omission failures; restored `TestRequireExactScope` rejects every changed exact field |
| C2 | PASS | Fixture-to-live omission fails; restored evidence test and six missing/documented/undelivered/digest/reference cases refuse |
| C3 | PASS | All 16 capabilities independently test absent, unknown, unavailable and degraded refusal; archive/native-resume/privacy separation passes |
| C4 | PASS | Structural, size, duplicate, wildcard, version-placeholder, digest, control-byte and invalid-UTF-8 refusals pass |
| C5 | PASS | Returned claims/vocabulary cannot alter subsequent resolution; every invalid record refuses before prefix admission |
| C6 | PASS, bounded | Existing `providerparity.Baseline().Validate` passes; new code reuses its grades and adds no provider declaration or runtime wiring |

This measures supplied typed declarations and admission decisions only.
The package is not a JSON byte decoder: future consumers still need strict,
bounded wire parsing. Synthetic live metadata tests a category distinction,
not a real live run. There is no vendor transport fixture, authenticated
evidence reader, capability advertisement, executable discovery or privacy
policy implementation in this unit.

Exact restored/tested pins:

| File | SHA256 |
| --- | --- |
| `internal/agentcapabilities/contract.go` | `116c0812a858cc4502b5a2a9fcc813865ed63941048616deced5b3973a505b9c` |
| `internal/agentcapabilities/contract_test.go` | `9c610178861429850e19e1c1ce3baf0597e4369edca22dbe84a36f0bda3f7b4c` |

Raw evidence directory:
`/var/folders/v1/xgbblcwn3b93qpcvjvxqzxvc0000gn/T/commandem-753-contract.Rb0EIQya4q`.

| Artifact | SHA256 |
| --- | --- |
| `scope-omission-red.log` | `99747b2541ecfeab93a10d714c4e920ceacaa37be02cd2e7cc13fbd2f6218b80` |
| `evidence-omission-red.log` | `1fb35e64ea247644db308a6b029e94dae2bf95393385691b76f423399f69bde1` |
| `treatment.jsonl` | `c152723d9d7c85936a7c7707cc2aa85fea033d869510c98a7424c5f822128c7b` |
| `race.jsonl` | `e10722c4e9fb29382b6f446255ab1fa7b2530aa0b5b1ce85cb32952f5bce3bef` |

Both owned process sessions ended naturally; the bounded compiler/control
partition is CLOSED. Root integration results follow; normal commit and land
remain the shipping boundary. No provider
call, source-state read, credential lookup, native/UI action, app install or
restart occurred. Tasks `t-79422491` and `t-7575f3e8` receive this bounded
foundation, not a completed vendor matrix or runtime capability promotion.
Transport qualification and existing-provider lifecycle regression acceptance
remain separate.

## Root integration acceptance

On the same two frozen Go hashes reviewed above, complete uncached and
unfiltered `./cmd/commandem` tests passed (65.950s), followed serially by
complete uncached and unfiltered `./test/e2e` tests (125.411s). Repository-wide
`go vet -p 2 ./...` and `go build -p 2 ./...` each exited 0 with empty output.
Ordinary package summaries do not expose case or skip counts; those are not
claimed. Repository-wide `go test ./...` was not separately run.

Private root logs: `/private/tmp/commandem-753-integration.8bj705/`.

| Log | SHA-256 |
| --- | --- |
| full-cli.log | `1660ec3fa15f473c57b536bf936bcf8de90edd9062be239425ddec45f29043ab` |
| full-e2e.log | `80f78852ebf839273c023ce735718ead149ad4d8bf1d4bfac5604d7cf0a8cc63` |
| vet.log and build.log (empty) | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` |

Root commands used two Go workers, `GOMAXPROCS=2`, nice 15 and child umask 022.
Independent read-only review cleared the exact contract and tests; it did not
execute controls or authenticate vendor evidence. Only bounded task
`t-a4876a19` is eligible to close; all four original tasks remain open. No
installed agent, runtime catalog, provider policy, app, permission, quota or
remote was changed. Normal commit/land outcomes are retained on the scoped
project board after actual completion, with install explicitly DRYRUN.
