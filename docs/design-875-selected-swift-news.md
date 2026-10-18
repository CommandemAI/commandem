---
mission_id: m-5289c6cc
---

# Selected generated Swift news models

Mission `m-5289c6cc` (project homepage), prerequisite to native UI task
`t-b2f8ea24`. Source/focused acceptance ready; integration remains separate.

## Trigger and evidence

The versioned project-news API and its TS/Kotlin/C# outputs shipped without a
Swift emitter. A native news view would otherwise add another handwritten wire
mirror. The unchanged real generator explicitly refused `-lang swift`, while
schema and C# controls succeeded. That is a semantic unsupported-target RED;
no nonexistent symbol or unknown new flag was used to manufacture failure.
The old generator created an empty output directory before that refusal; this
side effect remains recorded in the baseline.

## Mechanism and bounded change

`GenerateSwiftFiles` reflects the same registered Go payloads, but accepts only
explicit `project_news` / `project_news_unavailable` selections. It validates
the entire selected graph before returning any output. The CLI validates before
mkdir/write. Empty, duplicate, unknown, registered-but-unsupported selections,
unsupported shapes/tags/custom marshalers, embeddings, recursion and name
collisions refuse. This is a selected slice, not a generic Swift migration.
Filesystem write failures can still leave earlier successfully written files;
preflight does not promise transactional filesystem writes.

Run `make generate-contract-swift-news` explicitly. It produces two committed
files under `contract/gen/swift/`; the target is separate from Go installation,
existing `go:generate`, `generate-clients`, and app builds. Existing schemas,
TS/Kotlin/C# outputs and payload vocabulary stay unchanged. Other generation
targets without the new selector preserve their behavior. A selector passed
to another target is an error rather than an ignored request.

The public Foundation `Decodable, Equatable` structs use exact CodingKeys:

- Required primitives decode without zero/default fallback.
- Required `events` permits present `null` per the canonical schema; absence
  refuses. The actual successful server emits an array, including `[]`.
- Optional `ok`/`url` can be absent; explicit null refuses because their schema
  does not allow null. False remains false.
- Times remain raw strings, preserving precision. Integers use Int64, with
  normal decoder range refusal. Ordered duplicate event IDs remain separate;
  there is no `Identifiable` identity assumption.
- Unknown additive fields are tolerated. No date lexical validation,
  cross-field count policy, sorting, business defaults or UI behavior is added.

## Qualification and claim limits

The finite Go sample passed 39 named checks: graph and selector refusals,
private-output preservation, legacy healthy targets and exact-set drift. A
private mutated generated field and extra file both failed the same byte/set
comparison; exact restoration passed. A standalone generated module and
importing decoder harness compiled with warnings-as-errors and empty stderr.
All 43 real decoder assertions passed, including missing required values,
present-null optional refusals, ordered duplicates, raw timestamp precision,
Int64 extrema and out-of-range/fraction refusal. Those compiler/decoder phases
closed naturally with absent process groups and exact source pins. No app or
provider was involved.

The complete affected contract and generator tests passed 144 named checks
normally and the same identities under the race detector. Affected vet/build
passed, the explicit Make target reproduced the selected files, all 87 old
tracked generated artifacts stayed exact, and private legacy outputs matched
26 schema and 27 C# files byte for byte. The first documentation gate failed
because this new document lacked YAML Mission frontmatter; that failed run is
retained and the required header is the matching repair. No full
repository test or app UI claim follows from this generator. In particular,
the Roadmap leaf, actual native transport/lifetime management, older history,
CommandemKit and other native clients remain separate work.

Durable local receipts: orchestration evidence `codex-project-feed-20261018`,
`swift-current-source-baseline`, `swift-finite-go-sample`,
`swift-native-decode-sample` and `SWIFT_NATIVE_SOURCE_FREEZE.json`.
