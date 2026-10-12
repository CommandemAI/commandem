---
status: draft
mission_id: m-23b76060
---

# Cursor source qualification without activation

## Trigger, evidence and mechanism

The owner requested migration from Cursor and other coding platforms. This
bounded unit prepares Mission 752's schema qualification, not an import UI or
native Cursor integration. The workbench starts from accepted `36261eb5`.

On 2026-10-12 the [official rules reference](https://prod.cursor.com/docs/rules)
describes MDC project rules, three metadata fields (`description`, `globs`,
`alwaysApply`), comma-separated glob patterns and always, file-matched,
relevance-selected and manual activation. The [rules help](https://prod.cursor.com/help/customization/rules)
distinguishes project files from account/team rules and says account/team rules
are absent from profile exports. These are source declarations, not equivalent
Commandem activation contracts.

The [0.50 changelog](https://cursor.com/changelog/page/15) announces Markdown
chat export including text and code. It does not publish a conversation
envelope grammar, role delimiters, stable IDs, timestamps or complete tool and
attachment fidelity. No owner-selected real export was supplied to this unit.
Guessing roles from Markdown headings would turn ordinary message text into
invented conversation metadata. Structured chat qualification is therefore
BLOCKED. Bounded opaque Markdown can be inspected and preserved without that
claim. No local Cursor database or personal-history search is authorized.

## Exact scope

New pure helpers/tests beneath `internal/platformimport/cursor/` and this
ledger only. Inputs are explicitly selected bytes and project-relative labels;
the helpers perform no filesystem reads, writes, discovery, process launch,
credential resolution, HTTP fetch or tool execution. There is no CLI, storage,
Swift, native session, shared provider or roadmap mutation in this partition.

The source-specific representation is not a second portable interchange
format. A later adapter may map it to Mission 751's accepted portable contract.
Raw MDC/frontmatter/body and Markdown remain private in-memory content. Errors
and categorical losses never contain input text or supplied path values.
Project-rule locality and activation are separate: subfolders *inside*
`.cursor/rules` do not become narrower project roots. A `.cursor/rules`
directory beneath an explicitly selected project-relative prefix retains that
prefix as source location, without certifying current Cursor nested semantics.
All rules remain inactive, including always-applied source rules.
Every healthy rule therefore retains `activation/unsupported` as an *import
activation* limit. It does not mean its recognized MDC declaration failed to
parse. Only unsupported metadata also adds `metadata/unsupported` and changes
the declared activation to unknown.

## Criteria written before code or controls

| Criterion | Healthy input | Required discrimination |
| --- | --- | --- |
| C1 Preservation | Valid UTF-8 MDC raw/frontmatter/body and CRLF remain exact; selected relative path and SHA-256 identify the source | Invalid UTF-8/NUL, empty data or over 64 KiB refuses with zero result and content-free code |
| C2 Declared metadata | Simple documented scalar fields distinguish always/glob/relevance/manual source activation and preserve original globs | Duplicate keys, malformed/missing frontmatter or invalid boolean refuses; unsupported syntax/fields keeps raw but activation unknown/inactive |
| C3 Location and inactivity | Root/subfolder paths retain exact project-relative location; every result is inactive | Absolute, traversal, backslash, control and repeated rules-root paths refuse; unknown activation cannot become global or active |
| C4 Opaque chat | UTF-8 Markdown text/code/headings preserve exact document under 2 MiB | No heading, tool-like prose, link or timestamp becomes a turn, execution, fetch, native resume or known metadata; oversized/binary input refuses |
| C5 Honest qualification | Source format and parser version identify this documented-subset inspection | Structured/native export admission remains blocked until an owner-selected real export and its exact version/shape qualify |
| C6 Instrument sensitivity | Named tests exercise the actual helpers with deterministic synthetic text | A temporary byte-bound omission must cause the oversized admission assertions to FAIL, then exact restored source must PASS |

Pilot maxima are inclusive: 64 KiB per MDC rule and 2 MiB per Markdown chat.
Metadata is limited to 128 lines and comma-separated glob lists to 64 patterns.
General YAML, multiline/flow scalars, glob matching, secret scanning, account
rule extraction, attachments and remote references are deliberately not
implemented. Unsupported syntax is retained as source text with categorical
loss and unknown activation, not interpreted. The safe-relative-path check is
lexical admission only, not descriptor/symlink safety; future selected-file I/O
belongs to the portable import owner.

## Actual controls and bounded verdicts

Root serialized this narrow pure-Go phase after the Mission 753 controls closed.
The immediate exact-name compiler/native census was empty. Commands used
`GOMAXPROCS=2`, `-p 2`, `nice -n 15` and umask `022`; logs were precreated
privately by `mktemp` (0600). No production parser exists at the starting base;
C6 is an omission control on this new helper, not a historical Cursor bug.

| Criterion | Verdict | Actual evidence |
| --- | --- | --- |
| C1 | PASS, synthetic fixtures | Rule/chat exact-byte limits pass; one byte over refuses, invalid UTF-8/NUL/empty input refuses; source buffers remain unchanged |
| C2 | PASS, documented subset only | Six named metadata fixtures preserve declarations; seven unsupported forms retain raw text and unknown inactive activation; duplicates/bool/metadata/glob bounds refuse |
| C3 | PASS, lexical/source declarations only | Exact root/subfolder/prefixed locations and CRLF preserved; absolute/traversal/control/repeated-root labels refuse; activation remains false |
| C4 | PASS, opaque document only | Heading/code/link/timestamp-like text survives byte-exact with six unverified metadata losses; no turns are produced |
| C5 | PASS, honest qualification limit | Opaque inspection reports `blocked_unqualified_schema`; actual native export compatibility remains BLOCKED, not certified |
| C6 | PASS | Actual missing-byte-guard run exits 1 with both intended oversized admission errors, then the exact restored guard/package/race pass |

The omission changed only `len(data) > maxBytes` to
`false && len(data) > maxBytes`. Tool receipt `121322` is actual external exit 1,
package 0.068s, one named method with two intended failures and no other errors.
The original test's final log misleadingly described expected refusals even
when assertions failed. That log is preserved; before treatment its wording
alone was corrected to describe delivered inputs and defer outcome to the
assertions. No assertion or fixture changed. The restored helper's SHA-256 is
byte-exact to its pre-control source.

Complete narrow package treatment (`12cb30`) exits 0, package 0.009s, seven
top-level methods and 25 named subtests PASS, zero FAIL/SKIP. Additional loop
fixtures execute within their passing methods. Race (`e00b2c`) exits 0, package
1.038s. These are Go-reported package durations, not isolated wall-clock
benchmarks. No exec session remains; the phase's final exact-name census is
empty. That closes this owned phase, not a whole-machine quiet certificate.

Private raw logs are under the `commandem-752-cursor-control.90U1zlSCFv`
temporary evidence directory:

| Artifact | SHA-256 |
| --- | --- |
| `bounds-red.oNIlal` | `d846401055b306c3126227ce51ce515d89469e6f0edfb3ea71d22e93ec1160ee` |
| `treatment.EdqIYV` | `c9d9adee433a951077c0a4b029fc9c6146c6f5772014f2450ff09625e37c7ad3` |
| `race.cnqKKc` | `c3202e1ded67fc2936802bf8768a049da2bab4036969877dc9721b3b9252d7f3` |

First-control source SHA-256 (before the C7 review correction below):

- `qualification.go`: `fb01344426ecb0b77fff855a8c14a0a4b841faa77680abec853fe4b59f11b75f`
- `mdc.go`: `8bde13b321b1e5517eb2c0b11a8b0f612140006a40033ec58ce22b4e7cf8bf97`
- `qualification_test.go`: `c173db3269ac170475623ec8d1881f5b8ba24fd05124286583b5ab0c611ca007`

The red test source was `1fc2468a6712ec2a0cdd37160605edea9e5bd596d02d22a4ba2d13307ce1d5ca`;
only the trailing descriptive log differs from treatment. Synthetic fixtures
use original neutral content, not personal transcripts or copied vendor message
bodies. Pure package inputs prove deterministic result discrimination, not
filesystem descriptor safety, real selected-file compatibility, a universal
no-side-effect instrument or public-output secret scanning. No filesystem,
process, resolver or HTTP callbacks exist in these helpers. Green fixtures
cannot certify real Cursor exports, authentication, retention, native resume
or activation parity. Root full CLI/e2e/vet/build/hooks/commit/land remain NOT RUN
in this child partition; there were no vendor, app, permission or install actions.

Only this bounded preparatory slice may close after qualification and full
root acceptance. Original Task `t-8d94bf47` and Mission 752 remain open for
actual selected exported-chat/schema evidence and the other migration tasks.

## Independent review correction: ambiguous leading asterisk

After the first controls, an independent source reader identified a mismatch:
`globs: *alias` bypassed the alias refusal when parsed as a glob scalar and
became `on_match` without a metadata loss. Although the rule remained inactive,
the declaration was more confident than the documented unsupported-alias
contract. The reader supplied this concrete input; it is not a real vendor
export or a general YAML interpreter result. The prior package and root
CLI/e2e runs are retained as pre-correction evidence, not final acceptance.

**C7, written before the new control:** unquoted leading `*` is ambiguous
alias/glob syntax and must preserve raw text while reporting unknown inactive
activation with `metadata/unsupported`. Quoted `'*alias'`, quoted `"**/*.go"`
and plain prefixed `src/**/*.go` are unambiguous literal glob declarations in
this narrow subset and must remain `on_match`, inactive, with exact original
scalar text. No general YAML expansion or current Cursor native compatibility
is claimed. Run the new five-case targeted test against unchanged source first;
both ambiguous cases must actually fail. Only then remove the field-specific
alias exception and run the complete package and race.

**Actual C7 verdict: PASS, conservative subset only.** Root's old-source full
CLI/e2e phase ended before this control slot (57.442s/90.739s, exit 0). No
production edit or compile overlapped that frozen phase. An immediate named
toolchain census was empty. The new five-case control ran against unchanged
`mdc.go` with actual exit 1 (`fcab0e`, package 0.006s): the unquoted alias and
leading wildcard each failed the intended unknown/loss assertion, while three
unambiguous quoted/prefixed fixtures passed. There was no compile error or
unexpected failure. Logs show actual parsed activation and metadata-loss values.

The minimal correction removes the scalar's glob-specific argument and always
refuses interpretation of an unquoted leading asterisk. It changes three source
lines, retains unsupported raw bytes, and leaves all rules inactive. The same
new test assertions/inputs were unchanged between before and treatment. Complete
package treatment (`b5bbd9`) exits 0, package 0.011s: eight top-level methods and
30 named subtests PASS, zero FAIL/SKIP. Complete package race (`3dd4e6`) exits 0,
package 1.030s. All commands retain jobs 2, GOMAXPROCS 2, nice 15 and child umask
022; private logs were precreated 0600. All sessions ended naturally and the
final exact-name compiler census is empty. The owned short phase is CLOSED.

Final corrected/tested source pins:

- `mdc.go`: `07fcd91936b649ecdbd97526b875f7ff0dd341e3091caacc5b23a091f66103e5`
- `qualification.go`: unchanged `fb01344426ecb0b77fff855a8c14a0a4b841faa77680abec853fe4b59f11b75f`
- `qualification_test.go`: `b310ec0d454735702ae425d3fd9ed96999c98c19c98be83cee6f309e46f3d012`

Private raw logs under `commandem-752-cursor-alias.rdGLiikitD`:

| Artifact | SHA-256 |
| --- | --- |
| `alias-before.pK9bBV` | `ee8da3a536563d82216eb5fcfcce40e715a140731419d1486d903ea12df4613e` |
| `alias-treatment.kcoDzF` | `a58e9118ae840368b230f22d93a9f8bd54b30fed9092530600f7686fcdd02fed` |
| `alias-race.YitD8R` | `8152a540294267dd13501a5985ccb5b36ce0654dbfa0488b0f30b56a0fb9a117` |

Prior logs/pins are retained as pre-correction results, not retroactively
renamed final acceptance. Root full-wide acceptance is required for these new
source pins before commit/land. This correction does not establish current
Cursor native grammar, actual export compatibility or rule execution semantics.

## Root corrected-source integration acceptance

On whole accepted parent `d39f3f5f` and the three exact final pins above,
complete uncached, unfiltered CLI tests passed (58.001s), then complete
uncached, unfiltered e2e tests passed (90.676s). Repository
`go vet -p 2 ./...` and `go build -p 2 ./...` exited 0 with empty output.
Two workers, `GOMAXPROCS=2`, nice 15 and child umask 022 were retained.
Full package summaries do not expose case/skip counts. Repository-wide
`go test ./...` was not separately run.

Private integration logs: `/private/tmp/commandem-752-integration.r9X6Yr/`.

| Log | SHA-256 |
| --- | --- |
| full-cli.log (pre-alias) | `1e962bd766e9b675ae2abb9f27417f4785345f66e3adaa264cf5ad418e767750` |
| full-e2e.log (pre-alias) | `e5503bdb69cf3e1514109424f60b73e1f472185cc9eec717a49610d92e2df0ca` |
| full-cli-2.log (final) | `084db76ff95d1d30352d90cd5877f3ceb2c52b76ad7f6a3ac0a9f4caf02fe935` |
| full-e2e-2.log (final) | `385f972ea70c341b39803a5a41351626704634c9a65a27ce8759ac5dc9b91e76` |
| vet.log and build.log (empty) | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` |

Independent read-only corrected-source review is CLEAR. Only bounded task
`t-623dd5df` closes; all four original tasks and real exported-chat
qualification remain open. The exact owned roadmap delta was retained as
stash `9b009d834fbf931c45d793e574d514fc7f20828b`, then applied to the whole
accepted parent without importing foreign changes. Normal commit/land with
install DRYRUN remain the shipping boundary, with actual results posted to
the scoped project board after completion. No native/vendor invocation,
personal file scan, archive write, source activation, app install or restart
is part of this preparatory unit.
