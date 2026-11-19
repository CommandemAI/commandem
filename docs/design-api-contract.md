# API contract: schema, generation, and conformance

Status: PROPOSED. Deliverable 1 of the API-contract unit (roadmap Mission
`m-c221ae73`, "All surfaces: Versioned API contract with generated clients
and a conformance suite"). Deliverable 2 (a first Go-only slice covering
`/api/status` and `/api/inbox`) ships alongside this doc; see "Deliverable
2: the first slice" below for what landed and what is still a plan.

## Causal chain

- **Trigger.** `design-client-architecture` (internal, not in this repo) (owner-decided
  2026-10-14): every platform gets a native UI, held together by "one
  versioned contract that every client is generated from and tested
  against." That doc names the contract as the thing to build FIRST,
  because it is what makes five UIs maintainable by one person.
- **Evidence.** Today every client hand-writes its own decode of the same
  JSON: `ios/Sources/Models.swift`'s `Project`/`StatusResponse` mirror
  `cmd/commandem/web.go`'s `webProjectJSON`/`webStatusResponse` field for
  field, by hand, with a comment saying so (`"These mirror webProjectJSON
  / webStatusResponse exactly"`). `ios/Sources/ChatModels.swift`'s
  `InboxResponse`/`RemoteInboxItem` mirror `cmd/commandem/inbox.go`'s
  `inboxItem` the same way, and `handleInbox` (`cmd/commandem/web_inbox.go`)
  builds its response as an anonymous `map[string]any{"items":...,
  "total":..., "by_kind":...}` with no Go type backing the shape at all --
  so there was not even a single canonical Go type to generate FROM for
  that payload before this unit. `internal/agentdef/schema.go` +
  `internal/agentdef/gen/main.go` already proved the shape of the answer
  for one artifact type (the agent-definition JSON Schema, reflected off
  `agentdef.Definition`, checked in, drift-tested by
  `TestAgentSchemaInSync`) -- see "Precedent: the agentdef schema
  generator" below.
- **Mechanism.** A hand-copied type drifts the moment one side changes and
  the other does not. The web dashboard (the plain-JS page in
  `web_ui.go`) already fell the furthest behind, exactly the pattern
  `design-client-architecture` (internal, not in this repo) names as the failure this contract
  exists to close.
- **Decision.** Generate every client's wire types from the Go types that
  already define the payload, via a checked-in, versioned JSON Schema
  file per payload, with a drift test. Build the schema generator first
  (it already has a working precedent), prove it end to end on the two
  highest-leverage payloads, then layer per-language codegen and the
  conformance suite on top.

## 1. Schema format: JSON Schema 2020-12

**Recommendation: JSON Schema, draft 2020-12.** Three options were
weighed:

| Option | Verdict | Why |
|---|---|---|
| **JSON Schema 2020-12** | **Chosen** | Already the project's format: `internal/agentdef/schema.go` generates it, `schema/commandem.agent.v1.json` ships it, and both Taplo (TOML) and the Red Hat YAML extension consume it for editor completion. Reusing it means ONE schema dialect in the whole repo, not two. It describes payload SHAPE only (no routes/methods), which matches what this unit actually needs: the clients read JSON bodies and NDJSON events, not a REST API browser. |
| **OpenAPI 3.1** | Rejected as the PRIMARY format, noted as a possible later wrapper | OpenAPI 3.1 adopted JSON Schema 2020-12 verbatim for its `schema` objects, so choosing JSON Schema now does not foreclose OpenAPI later -- an OpenAPI document can `$ref` the exact same schema files this unit generates. But hand- or tool-maintaining a full OpenAPI document (paths, operations, security schemes) for every `/api/*` route is a second artifact to keep in sync with Go, and most of what OpenAPI adds over bare JSON Schema (route/method grouping, request-vs-response pairing) has little value here: Commandem's routes are a flat, small, slow-growing set (`cmd/commandem/web.go`'s `switch` is the whole list), and the NDJSON stream/chat payloads it also needs to cover (section 3) are not HTTP request/response pairs OpenAPI models well at all. Revisit if/when an external tool consumer (e.g. a generic REST client, or `openapi-generator` specifically) needs the route-level document; the payload schemas underneath do not change either way. |
| **TypeSpec-style custom source** | Rejected | TypeSpec (or a hand-rolled IDL) would need its own Node-based compiler in the generation path and become a SECOND description of each payload shape (TypeSpec source + the Go struct), reintroducing exactly the two-sources-of-truth drift this unit exists to kill. The Go types are already the real source of truth (they are what the handler actually serializes); reflecting a schema off them, like `agentdef` already does, keeps there being exactly one. |

**Source of truth is the Go types, not the schema file.** The schema is
GENERATED and checked in; a human never hand-edits
`contract/schema/*.json`. A field added to (or removed from, or retyped
in) a covered Go struct without regenerating fails a drift test, exactly
`TestAgentSchemaInSync`'s contract. Deliverable 2 proves this (see
below): adding a field to `contract.StatusProject` without running the
generator was observed to fail `TestContractSchemasInSync` red, then
pass green once regenerated.

### Precedent: the agentdef schema generator

`internal/agentdef/schema.go`'s `GenerateSchema` walks the
`agentdef.Definition` type graph via `reflect` and emits `type` /
`properties` / `required` / `items` / `enum` / `maxLength`. It is
intentionally NOT a full JSON Schema implementation -- no `$ref`,
`oneOf`, `anyOf`, or `additionalProperties` -- because `Definition` has
no recursive fields and the project's own "unknown TOML/JSON keys
survive" philosophy means `additionalProperties` is deliberately left
unset (absent = allowed) everywhere. `internal/agentdef/schema_test.go`
pairs it with a from-scratch MINIMAL validator (`validateJSONSchema`,
the same restricted subset) rather than a third-party validation
library, per that unit's own acceptance bar ("a minimal stdlib validator
for the subset of JSON Schema you emit is fine -- do not add a dep").

This unit's generator (`internal/contract`, Deliverable 2) follows the
same shape, generalized to arbitrary payload types rather than one fixed
`Definition` graph, and adds one case `agentdef` never needed:
`time.Time` leaves, emitted as `{"type":"string","format":"date-time"}`
rather than recursed into as a struct (its own fields are unexported
wall/ext/loc internals and would be nonsense in a wire schema).

**Honest duplication, named rather than hidden.** The minimal validator
is currently written TWICE -- once in `internal/agentdef`, once in
`internal/contract` -- rather than extracted into a shared
`internal/jsonschema` used by both. CLAUDE.md's own migration-trigger
doctrine ("extract when a second consumer appears") technically fired
the moment this second copy existed. It is deferred on purpose: at the
time of this unit, `internal/agentdef` is being actively edited by
other parallel units building the Agent Builder (see the preamble this
unit was dispatched under), and a cross-cutting refactor of its test
file is exactly the kind of edit that collides with concurrent work in
a shared package. Extract the shared validator into `internal/jsonschema`
once the Agent Builder units land and a third schema consumer (the
stream protocol or chat events, section 3) needs it -- tracked as a
named follow-up, not silently skipped.

## 2. Generation pipeline

```
Go struct (internal/contract, or wherever a payload's type lives)
          |
   internal/contract.GenerateSchema (reflect)
          |
   contract/schema/<payload>.v1.json   (checked in; byte-diff drift test)
          |
   per-language code generator (section 4, invoked by `make generate-clients`)
          |
   CommandemKit (Swift) / web/src (TS) / android (Kotlin) / windows (C#)
```

- **One schema file per payload**, not one giant document. Payloads
  evolve independently (a chat-event field changing has nothing to do
  with the status payload), and a per-file diff in review is legible --
  a giant combined document's diff is not. File naming:
  `contract/schema/<payload-name>.v1.json` (the `v1` is the payload's
  OWN version number, not a single global one -- see section 3's
  versioning rule; this mirrors `schema/commandem.agent.v1.json`'s own
  `v1` suffix).
- **A payload registry** (`internal/contract.Payloads()` in the
  Deliverable-2 slice) is the list the generator walks to decide what to
  emit. Adding a new covered payload is: define (or locate) its Go type,
  add one entry to the registry, run the generator, commit the new
  schema file plus its drift test coverage. No hand-written schema is
  ever added outside this path.
- **The generator is a separate `go run` tool**
  (`internal/contract/gen/main.go`, mirroring
  `internal/agentdef/gen/main.go`), invoked via a `//go:generate`
  directive and `go generate ./internal/contract/...`. `cmd/commandem`
  does NOT import the generator -- only the payload types package
  (`internal/contract`), which `cmd/commandem` already needs to import
  to USE the types it serializes. This keeps the generator itself
  (and anything it might someday need, e.g. a templating helper) out of
  the `go install` dependency graph, the same way `agentdef/gen` is
  already kept out of it.
- **The drift test** (`TestContractSchemasInSync`, Deliverable 2) calls
  the same `GenerateSchema` the tool calls and byte-compares it against
  the checked-in file. It is deliberately a byte comparison, not a
  semantic diff -- any drift (including whitespace, which
  `json.MarshalIndent` makes deterministic) fails loudly rather than
  passing on an accidentally-compatible near-match.

## 3. Surfaces covered, and priority

The design doc's brief asks these be prioritized "by how many clients
read each." Counting both TODAY's real consumers and the planned ones
from `design-client-architecture` (internal, not in this repo):

| Surface | Today's consumers | Planned consumers | Priority |
|---|---|---|---|
| `GET /api/status` (`webStatusResponse`) | iOS app (`Models.swift`), the existing plain-JS web dashboard (`web_ui.go`) | React web client, Android, Windows | **1** -- every network client reads it; it is the core attention view every surface opens to |
| `GET /api/inbox` (anonymous map today; `contract.InboxResponse` after this unit) | iOS app (`ChatModels.swift`'s `InboxResponse`/`RemoteInboxItem`) | React web client, Android, Windows; also the MCP `commandem_inbox` tool and `commandem inbox --json`, both already Go-native and covered for free once the Go TYPE is canonical | **2** -- it is the literal "needs-you" surface Mission `m-2427e81f` ("One canonical needs-you count") depends on being identical across clients, and it was the one payload with NO backing Go type at all before this unit |
| Stream protocol (`internal/stream`: `hello` / `snapshot` / `attention_enter` / `attention_leave` / `approvals` / `error`) | macOS menubar (the ONLY consumer -- it reads `commandem stream`'s NDJSON over a subprocess pipe, never HTTP) | None currently planned to add a second stream consumer (iOS/web/Android/Windows all read `/api/*` HTTP instead, per `design-client-architecture` (internal, not in this repo)'s surface table) | **3** -- one real consumer today, but the biggest client (macOS, the flagship) and the schema-ceiling doctrine already governs its evolution (section on versioning) |
| `agents.ChatEvent` (NDJSON, served by `POST /api/chat` and the native claude proxy) | macOS (native proxy), iOS (`CommandemAPI+Chat.swift` over `/api/chat`) | React web client, Android, Windows (chat is a planned surface on every client) | **3** -- tied with the stream protocol; highest growth surface (every future client needs it), deferred behind status/inbox only because it is the most structurally complex payload (streaming NDJSON, a dozen-plus optional fields, confirm/tool round-trips) and should follow the pattern once proven, not pioneer it |
| Other `/api/*` routes (`/api/project`, `/api/queue`, `/api/roadmap`, `/api/sessions`, `/api/session`, `/api/groups`, `/api/themes`, `/api/health`, ...) | iOS (partial), the plain-JS dashboard (partial) | React web, Android, Windows (eventually all) | **4, long tail** -- migrate opportunistically as each client needs the route, same registry-entry mechanism, no new process |
| `commandem <verb> --json` outputs the Mac app shells (`status --json`, `queue --json`, `roadmap --json`, ...) | macOS menubar only (subprocess, not HTTP) | None planned -- iOS/web/Android/Windows all go over HTTP, never subprocess | **5, Mac-only** -- in scope per the brief ("the `--json` verb outputs the Mac app reads") but lowest urgency: single consumer, and several of these shapes already partially overlap the HTTP payloads above (e.g. `status --json`'s per-project fields vs `webProjectJSON`) and would benefit from CONVERGING onto the same `internal/contract` types rather than getting a parallel schema -- a design question for whichever unit covers this tier, not resolved here |

Deliverable 2 covers priority 1 and 2 (`/api/status`, `/api/inbox`) --
the two payloads every current and every planned network client reads,
and the one (`/api/inbox`) that had no canonical Go type at all.

## 4. Versioning and additive evolution

Aligned with CLAUDE.md's "Contract resilience" section (state-file
evolution is additive-only, schema-version ceilings on write-back) and
`internal/stream.SchemaVersion`'s bump rule, adapted for a GENERATED,
per-payload schema rather than one hand-maintained constant:

- **Additive is free, breaking bumps the payload's version.** Adding an
  optional (`omitempty` or pointer) field, or a wholly new payload, is
  additive: no version bump, because every generated client decoder
  ignores unknown keys by construction (Swift `Decodable` does this by
  default; TypeScript/Kotlin/C# generators are chosen in section 5 partly
  ON this property). Renaming or removing a field, changing a field's
  JSON type, or making a previously-optional field required is BREAKING
  and bumps that payload's own version suffix (`status.v1.json` ->
  `status.v2.json`), mirroring how `schema/commandem.agent.v1.json`
  would become a `v2` file rather than being edited in place.
- **Per-payload, not global.** `internal/stream.SchemaVersion` is a
  single number because the stream is one wire protocol with one
  `hello` envelope to carry it. The HTTP payload set has no single
  envelope, so each payload's schema versions independently -- exactly
  like `/api/*` routes already evolve independently today (adding a
  field to `webProjectJSON` has never needed to bump anything about
  `/api/queue`). A payload's CURRENT version is simply "the highest `vN`
  file present in `contract/schema/`" plus the active one being served;
  the server has no reason to keep serving a stale `v1` once `v2` ships,
  since (per CLAUDE.md's "Promptless destructive verbs" framing of
  irreversibility) an HTTP response is not a persisted file an old
  binary could still read back -- unlike `state.json`'s schema ceiling,
  there is no write-back hazard here, only a decode hazard, and decode
  hazards are what additive-only + "ignore unknown keys" already solve.
- **No schema-version ceiling needed on the HTTP/stream side.** The
  ceiling doctrine in CLAUDE.md exists because a PERSISTED file
  (`state.json`, `agents.json`, ...) can be read-modify-written by an
  OLDER binary after a NEWER one wrote it, silently stripping fields the
  older binary doesn't know about. An `/api/status` response is never
  written back by the client -- it is read-only data flowing one
  direction, every request. The hazard the ceiling defends against does
  not exist here. (It DOES exist for anything a client ever caches to
  disk and round-trips, e.g. a future offline-cache on iOS/Android/Web;
  if one of those ships, it inherits the ceiling doctrine the same way
  `state.json` does, and that is this doc's explicit flag for whoever
  builds it.)
- **A breaking change is recognized structurally, not by convention
  alone.** The generator distinguishes "required" (no `omitempty`, not a
  pointer) from "optional" the same way `agentdef`'s does; a future
  CI-level schema-diff check (comparing a payload's old and new
  `required` sets and field types) is the natural next guardrail but is
  NOT built in this unit -- noted as a deferred, stdlib-feasible
  follow-up (a small Go program diffing two JSON Schema files needs no
  new dependency) rather than invented speculatively here.

## 5. Code generation per language

**Common rule for all four: generation is a DEV-TIME step, never a
`go install` dependency.** `go install
github.com/CommandemAI/commandem/cmd/commandem@latest` must keep working
with zero external toolchain, exactly as CLAUDE.md's Install section
promises. Every generator below runs via a `make generate-*` target (or
the relevant client's own build script) against the CHECKED-IN schema
files, never against a live server, and never as part of building the
Go binary itself.

| Language | Client | Recommendation | Input | Why | `go install` impact |
|---|---|---|---|---|---|
| **Swift** | CommandemKit (macOS + iOS, Mission `m-1b3a96f7` "Shared Swift package") | A second, small Go emitter (`internal/contract/gen`, a Swift backend alongside the JSON Schema one) that reflects the SAME `internal/contract` Go types directly into idiomatic Swift `Codable` structs with explicit `CodingKeys`, `Identifiable`/`Hashable` where the existing hand-written types already have them | The Go type graph directly (not the JSON Schema text) | `ios/Sources/Models.swift` and `ChatModels.swift` already hand-write EXACTLY this shape (`struct Project: Codable, Identifiable, Hashable` with a `CodingKeys` enum mapping `snake_case` wire names). A generic JSON-Schema-to-Swift tool (quicktype's Swift backend) does not reliably reproduce that idiom (no `Identifiable`, verbose optional handling) and migrating `ios/` would mean rewriting call sites around whatever shape the tool prefers. Reusing the reflection walker this unit ALREADY wrote for JSON Schema to emit Swift text instead costs little (same type graph, a second small emitter) and produces output that is a near-mechanical diff against what `ios/` already hand-maintains -- the key property for the "migrate without breaking TestFlight" goal (section 7) | None -- a second `go run ./internal/contract/gen -lang swift` invocation, never imported by `cmd/commandem` |
| **TypeScript** | React web client (Mission 805) | `json-schema-to-typescript` (npm), run from `web/`'s own `package.json` (`npm run generate`), fed the checked-in JSON Schema files | `contract/schema/*.json` | The web client ALREADY needs a Node/npm toolchain (it is a React+TS app); this adds a devDependency to `web/package.json`, not to the Go module. TypeScript interfaces are JSON Schema's most direct, lowest-loss target (no Optional-vs-required ambiguity, structural typing matches JSON shape closely) -- a single-purpose tool is preferable to quicktype's multi-language abstraction here, since TS is the only output `web/` needs | None -- npm devDependency lives entirely inside `web/`, a directory `go install` never touches |
| **Kotlin** | Android (Mission `m-de50a0d6`, P1 shipped, P2 reconciliation) | `quicktype --lang kotlin --framework kotlinx` (npx, dev-time), fed the checked-in JSON Schema files | `contract/schema/*.json` | Quicktype was selected during P0 before Android had a wire convention. P2 now consumes its output through generated aliases and tolerant domain adapters, preserving the existing read behavior. Per-payload packages prevent independently named nested-type collisions. A new Kotlin emitter is unnecessary for this reconciliation | None -- `npx quicktype` is dev-time only, never touches the Go module |
| **C#** | WinUI 3 (Mission `m-eced4d8a`, the owner's Windows 11 ARM VM made agent-buildable 2026-10-15) | **DECIDED** (2026-10-15, once the Mission actually started): a third Go emitter backend (`internal/contract/gen -lang csharp`), the same choice as Swift's row, not `NJsonSchema`/`NSwag` | The Go type graph directly (`internal/contract.Payloads()`, reflected the same way `GenerateSchema` is) | This row was deliberately left as two live options ("deciding now would be speculation with no real C# code to validate against") until a real Windows lane existed. Trigger: Mission `m-eced4d8a` started (the VM made agent-buildable), with a parallel WinUI 3 app lane blocked on having a contract library to reference. Evidence/mechanism: reusing this package's own reflection walker -- already proven by `GenerateSchema`, and by this emitter's own embedding-promotion/nullability logic mirroring `schema.go`'s `addStructFields`/`makeNullable` exactly -- cost a few hundred lines of Go and stayed architecturally consistent with the Swift row's own reasoning ("the Swift precedent generalizes cheaply"); standing up NSwag as a second, unrelated client-codegen toolchain for the one client this unit's generator has no other use for was the worse trade. Unlike the gitignored TypeScript/Kotlin output (an external npx step with nothing to repeat if skipped), this emitter has no external toolchain at all, so its output is COMMITTED under `windows/Commandem.Contract/Generated/*.g.cs`, the same posture as `contract/schema/*.v1.json` -- `internal/contract/csharp_test.go`'s `TestContractCSharpInSync` is the drift gate, byte-for-byte like `TestContractSchemasInSync`. See `internal/contract/csharp.go`'s package doc comment for the full reasoning and `windows/Commandem.Contract/Commandem.Contract.csproj` for the consuming class library (plain `net8.0`, so a more specific TFM like the WinUI app's `net8.0-windows...` can still reference it) | None -- `go run ./internal/contract/gen -lang csharp` (or `make generate-contract-cs`), never from `go install`, exactly like the schema generator |

A bounded Swift prerequisite now exists for Mission `m-5289c6cc` (project
news), separately from the general CommandemKit migration proposed above:
`make generate-contract-swift-news` explicitly emits `project_news`,
`project_news_unavailable` and `agent_catalog` to `contract/gen/swift/`. These
generated `Decodable` types preserve required/nullable/optional distinctions
and ordered duplicate rows; they deliberately have no `Identifiable`
conformance. The catalog extension supports required nullable string arrays
and escaped Swift field keywords (wire `static` remains `static`); other
unsupported payloads/type graphs still refuse before output. Catalog DTOs
carry declarations, not discovered choices or runtime capability claims.
The separate `AgentCatalogContract` Swift package product exports only that
wire graph; native decoder tests distinguish present-null arrays from missing
required keys and reject malformed elements. Importing it does not inspect
providers or regenerate files. There is no implicit all-payload Swift backend. See
the selected-slice evidence and limits.

Android now consumes the generated Kotlin files directly through its
Gradle source set. The package is
`app.commandem.android.contract.<canonical_payload_id>`: each quicktype
invocation names nested classes independently, so a flat package causes
collisions. Kotlin's `--all-properties-optional` preserves tolerant reads
from older servers without relaxing the canonical schema. Domain adapters
supply defaults; absent `device_scope` or `allow_dispatch` denies mutation.
The six mobile payload additions use the existing registry and do not
fork the common web payload IDs. In particular,
`approval_decision_response` describes the actual `{ok,id,decision}`
success body; `dispatch` describes generic `{ok,error}` responses.

**Why not one tool for everything (quicktype, `-lang` per target)?**
Quicktype genuinely can target Swift, Kotlin, TypeScript, and C# from one
JSON Schema input, and was seriously considered as the single answer. It
is still the recommendation for Kotlin (no existing convention to
disturb). It is NOT recommended for Swift specifically because `ios/`
already has a hand-written, reviewed, idiomatic convention
(`Codable`/`Identifiable`/`Hashable`/explicit `CodingKeys`) that a
generic multi-language tool's Swift backend does not reproduce --
and TypeScript gets a sharper single-purpose tool because `web/` needs
nothing else from quicktype's multi-language surface. The project's own
"route, never rebuild" doctrine cuts the other way here too: quicktype
IS the existing tool for Kotlin, and hand-rolling a Kotlin backend before
one real Kotlin consumer has used quicktype's output would be building a
tool nobody has proven is needed yet.

## 6. The conformance suite

**Goal, restated from the brief:** recorded fixtures (unknown fields,
missing optionals, zero times, oversized strings) that every client's
decoder AND view-model layer run through, plus one shared rule for
labels / the needs-you count / per-item actions.

### 6.1 Fixture design

Fixtures are checked-in JSON files under `contract/fixtures/<payload>/`,
one payload per directory, built from REAL shapes the Go handlers
actually produce -- not invented edge cases. Deliverable 2's fixtures
are grounded this way on purpose (CLAUDE.md's causal-design directive:
"fix only what the evidence convicts"):

- **`missing_optionals`** uses `webStatusResponse`'s real optional-field
  omission path: `projectToWebJSON` (`cmd/commandem/web.go`) only sets
  `GitBranch`/`GitDirty`/`GitAhead`/`GitBehind` `if p.Git != nil` -- a
  non-git-tracked project (Commandem's "Documents/Simple/Blank starters"
  from the scope-evolution section of CLAUDE.md are a real example)
  omits all four. The fixture is exactly that shape, not a synthetic
  omission.
- **`zero_time`** uses `inboxItem`'s real zero-value path:
  `inboxReviews` (`cmd/commandem/inbox.go`) NEVER sets `Created` for a
  `review`-kind item. Because Go's `encoding/json` `omitempty` does
  NOTHING for a `time.Time` field (it is a struct, and `omitempty` only
  suppresses the protocol's own notion of empty for strings/slices/
  maps/pointers/numeric zero -- a well-known stdlib gotcha, confirmed by
  reading `inboxItem.Created time.Time \`json:"created,omitempty"\`` and
  its real construction sites), every `review` item in production JSON
  today actually carries `"created":"0001-01-01T00:00:00Z"`. This is a
  genuine client hazard (a naive "sort by Created, newest first" or "is
  this older than 48h" check silently misbehaves on a date 2000+ years
  in the past) that the fixture makes a client decoder/view-model prove
  it handles, rather than a hypothetical.
- **`oversized_string`** records an HONEST finding rather than asserting
  a bound that does not exist: `inboxReviews`' `Detail` field is set
  directly from `pr.HeadRefName` with NO length clipping (every other
  `inboxItem` construction site in `cmd/commandem/inbox.go` runs its
  `Detail`/`Title` through `clipLine(s, n)` with an explicit bound --
  200/120/110 runes -- EXCEPT this one). So the fixture's long string is
  a realistic case (a long feature-branch name), and the conformance
  assertion is deliberately a PASS: the schema has no `maxLength` for
  this field because none of the Go code enforces one, so a client must
  render this field defensively (truncate/scroll in the UI) rather than
  assume the server bounds it. Tightening the Go side (clipping
  `Detail` everywhere, then adding `maxLength` to the schema) is a
  reasonable follow-up but is NOT invented here as if it already holds.
- **`unknown_fields`** and **`normal`** are the forward-compatibility and
  baseline cases: `unknown_fields` adds keys a future server version
  might add (both at the payload root and inside a nested item), proving
  `additionalProperties` being left unset is intentional and a client
  decoder tolerates it (Swift `Decodable` does by default; the
  TypeScript/Kotlin/C# generators in section 5 were partly chosen on
  this same property).

### 6.2 What "passes" means, per client

- **Schema validation** (today, Go-only): the minimal validator proves
  each VALID fixture satisfies the generated schema, and (mirroring
  `agentdef`'s own negative controls, "validate discrimination, not
  plumbing" per CLAUDE.md) a missing-required-field instance and a
  wrong-type instance are proven to FAIL it -- built inline in the Go
  test, the same way `TestFixturesValidateAgainstSchema` does, rather
  than as additional checked-in files (keeping the fixture set at
  exactly what the brief asks for: normal / unknown fields / missing
  optionals / zero time, plus the oversized-string finding above).
- **Decoder conformance** (per client, once each language's generated
  types exist): the SAME fixture files, loaded by each client's own test
  target, through its GENERATED decoder. Swift: `XCTAssertNoThrow`
  decoding every fixture (including `unknown_fields`), and an explicit
  check that `missing_optionals`' git fields decode to `nil`, not a
  decode failure. TypeScript/Kotlin/C#: analogous assertions in each
  client's own test framework. No new shared test runner is proposed --
  each client already has one (XCTest, the web client's chosen test
  runner, Android's instrumented tests, WinAppDriver) and conformance is
  "load these JSON files, assert on the decoded values," not a new
  protocol.
- **View-model / rule conformance**, the harder half the brief names
  explicitly ("one shared rule file for labels, the needs-you count, and
  per-item actions"). The key existing decision this slots into: per
  CLAUDE.md's "Swift decoders degrade, they don't blank" doctrine and
  the broader "shell owns no business logic" architecture, labels
  (`Summary`/`Suggest`/`Title`/`Detail`), the needs-you COUNT, and
  per-item ACTIONS are already Go-computed fields in the payload, not
  client-side logic to re-implement (`rules.Suggest`, `inboxItem.Action`,
  `inboxByKind`'s `total`). So "one shared rule" is realized as a
  CONFORMANCE ASSERTION, not a second rule engine: every client's
  view-model must read `total` (or the per-item `action` string)
  VERBATIM rather than deriving it locally (e.g. `items.length` instead
  of the server's `total`, which silently diverges the moment the server
  groups/collapses items -- `inboxRoadmapConflicts` already does exactly
  this, batching N raw conflicts into ONE inbox item). The conformance
  test for this is structural: a future fixture where a naive
  client-side recomputation of the count would disagree with the
  server's `total` field, catching a client that reimplements the count
  instead of reading it. Not built in Deliverable 2 (no client-side
  count logic exists yet to catch), but the mechanism and the fixture
  shape that would catch it are specified here so whichever unit builds
  the first client's needs-you badge (Mission "One canonical needs-you
  count") has a concrete test to write.

## 7. Rollout order

1. **This unit.** The format decision (section 1), the generation
   pipeline (section 2), and a first Go-only slice: `internal/contract`
   with `StatusResponse`/`InboxResponse` types, a generator, checked-in
   schemas for both, a drift test, and fixtures/conformance coverage for
   `/api/status` and `/api/inbox`. `cmd/commandem/web.go` and `inbox.go`
   are updated to use the relocated types via Go type ALIASES
   (`type webStatusResponse = contract.StatusResponse`), so existing
   code and tests are UNCHANGED in behavior -- this slice is a pure
   relocation-plus-schema addition, not a payload redesign.
2. **Extend coverage** to the stream protocol events and
   `agents.ChatEvent` (priority 3 in section 3's table), each following
   the exact same registry-entry + drift-test pattern.
3. **Wire Swift codegen first** (feeds CommandemKit, Mission "Shared
   Swift package," directly), since it is the client with existing
   hand-written code to converge WITH (not just generate fresh for).
   TypeScript next (feeds the React web client, Mission 805, which has
   no existing hand-written models to migrate -- a clean start). Kotlin
   once Android P0 lands and has a real consumer to validate quicktype's
   output against. C# deferred to when the Windows Mission actually
   starts (section 5) -- it has, 2026-10-15: `internal/contract/gen -lang
   csharp` shipped, see section 5's C# row for the decision record.
4. **Wire each client's conformance suite** into its own existing test
   target (XCTest for Swift, the web client's test runner, Android's
   instrumented tests), gated the same way each repo already gates its
   own focused tests -- no new CI surface invented.
5. **Migrate the iOS hand-written models**, one module at a time, behind
   tests -- never a flag-day rewrite (mirrors Mission "Shared Swift
   package"'s own stated rollout: "Migrate one module at a time behind
   tests; never block either app's build"). Concretely:
   - The WIRE FORMAT is not changing in this migration -- the generated
     Swift types target the SAME existing endpoints with the SAME
     payload shapes (this unit's `internal/contract` types are relocated
     copies of what `web.go`/`inbox.go` already served, not a redesign).
     So a TestFlight build mid-migration decodes identically whether it
     is running the hand-written or the generated decoder for a given
     type -- the risk is a STRICTER generated decoder rejecting something
     the hand-written one tolerated, not a server-side behavior change.
   - The conformance fixtures (section 6.1) are exactly the regression
     guard for that risk: `missing_optionals` and `unknown_fields` prove
     the generated decoder is AT LEAST as lenient as Swift's default
     `Decodable` already is (which `ios/`'s hand-written types rely on
     implicitly today, untested) -- so the migration ships with a test
     that would have caught a stricter-generated-decoder regression,
     where today there is none.
   - Order: `Project`/`StatusResponse` first (section 3's priority-1
     payload, and the single-file diff this unit's slice directly
     backs), verified via the existing iOS test target plus a real
     TestFlight build; then `InboxResponse`/`RemoteInboxItem`; then the
     chat types, once step 2 covers `agents.ChatEvent`. Each step is an
     independent, revertable PR -- never a single multi-type rewrite.

## Deliverable 2: the first slice

Ships in this unit, Go-only, no client code changed. Summary (full
evidence in the commit body and the task's final report):

- `internal/contract`: `StatusProject`/`StatusResponse` (relocated from
  `cmd/commandem/web.go`'s `webProjectJSON`/`webStatusResponse`) and
  `InboxItem`/`InboxResponse` (relocated from `cmd/commandem/inbox.go`'s
  `inboxItem`; `InboxResponse` is a NEW named type replacing
  `handleInbox`'s anonymous map, byte-identical JSON output).
  `cmd/commandem` type-aliases the old names onto the new package so
  every existing reference compiles unchanged.
- `internal/contract/schema.go` + `internal/contract/gen/main.go`: the
  generator described in section 2, producing
  `contract/schema/status.v1.json` and `contract/schema/inbox.v1.json`
  (checked in).
- `internal/contract/schema_test.go`: `TestContractSchemasInSync` (the
  drift test -- seen RED against a locally-added, reverted field; see
  the commit body) and `TestFixturesValidateAgainstSchema` (loads the
  five fixtures under `contract/fixtures/`, validates the valid ones,
  proves a missing-required-field and a wrong-type instance fail,
  per section 6.2).
- `cmd/commandem/contract_schema_test.go`: calls the REAL
  `handleStatus`/`handleInbox` HTTP handlers via `httptest` (reusing the
  existing `newTestWebServer`/`webReq` harness from `web_test.go`),
  decodes the live response, and validates it against the generated
  schema -- proving the SERVER's actual output conforms, not just the
  fixtures.

Everything else in this document (sections 3's priority-3-and-below
surfaces, section 5's non-Swift codegen, section 6's per-client decoder
conformance) is a DESIGN for a later unit, not claimed as built here.

## Deliverable 3: stream + chat schemas, structured suggestions, TS/Kotlin codegen

Roadmap Mission 830's next slice after Deliverable 2, ships in this unit.

**1. Stream protocol + chat NDJSON schemas (section 3's priority-3 row).**
Seven new `internal/contract.Payloads()` entries, each a real Go type a
real emission path produces -- not an invented wrapper:

- `StreamHelloEvent`, `StreamSnapshotEvent`, `StreamAttentionEnterEvent`,
  `StreamAttentionLeaveEvent`, `StreamErrorEvent`, `StreamApprovalsEvent`
  (`internal/contract/stream.go`). Each carries its own `event`/`ts`
  fields rather than being wrapped by a shared envelope type, because
  that is the REAL wire shape `stream.Encoder.Emit` produces (payload
  fields + `event` + `ts`, flat, one JSON object per line).
  `StreamProject`/`FleetAttentionItem`/`SmartGroupMembership`/
  `ApprovalEntry` are RELOCATED (verbatim, then type-aliased back) from
  `cmd/commandem/status.go`'s `projectWithBucket`/`smartGroupMembership`,
  `cmd/commandem/fleet.go`'s `fleetAttnItem`, and
  `internal/approvals.Entry` -- the exact same relocate-and-alias pattern
  Deliverable 2 used for `StatusProject`/`InboxItem`, so existing code and
  JSON output are unchanged.
- `ChatEvent`/`ChatImageReference` (`internal/contract/chat.go`) are a
  deliberate exception to that pattern: a MIRROR, not a type alias.
  `agents.ChatEvent` lives in `internal/agents`, a package with a heavy
  subprocess/business-logic dependency graph this package exists to stay
  out of (see the "Precedent" section above), and aliasing would also
  require relocating `agents.ContinuityReason` itself (a named string
  type `contract.ChatEvent.ContinuityReason` can't assign across package
  boundaries without one importing the other). `chat.go`'s doc comment
  states the tradeoff in full; correctness rests on
  `cmd/commandem/contract_chatevent_test.go`'s
  `TestChatEventMirrorsAgentsType`, a reflection-based structural-parity
  test (name, JSON tag, kind) in both directions -- seen RED by
  temporarily changing `FailureKind`'s json tag, GREEN after reverting.
  This is the SAME "honest duplication, named rather than hidden" call
  section 1 already made once for the minimal validator, applied again
  here because `internal/agents/chat.go` is large and actively evolving
  (continuity reasons, `failure_kind`, and the elevated/floor/policy_ask
  confirm fields all landed recently per CLAUDE.md's changelog) and a
  parallel lane may touch it concurrently with any given unit.

**Generator fix, found by this slice, not invented speculatively.**
`StreamProject` embeds `project.Project` with no JSON tag (the field
promotes to the parent object on the wire, encoding/json's standard
anonymous-embedding behavior) -- the first registered payload to use
embedding. The reflection walker's property loop used to `continue`
(skip) any field whose JSON tag has an empty name, which silently
DROPPED every promoted field. Fixed in `schema.go`'s `addStructFields`:
an anonymous, untagged struct field now recurses and merges its own
fields into the parent's `properties`/`required`, matching
encoding/json's field promotion. Also found via a REAL fixture (not
invented): `project.Project`'s `RunningPID`/`CheckOK`/`ProgressDone`/
`ProgressTotal` (`*int`/`*bool`, no `omitempty`) and `CheckResults`
(`[]CheckResult`, no `omitempty`) all marshal to a literal JSON `null`
for an idle/non-running project -- a real shape
`contract/fixtures/stream_snapshot/missing_optionals.json` hit
immediately. The schema used to say plain `"integer"`/`"boolean"`/
`"array"`, rejecting that real, unremarkable output. Fixed via
`makeNullable` (JSON Schema 2020-12's `"type"` as an array, e.g.
`["array", "null"]`) for any no-`omitempty` pointer/slice/map field; the
minimal validator (duplicated in `internal/contract/schema_test.go` and
`cmd/commandem/contract_schema_test.go`, per section 1's "honest
duplication" policy) gained matching union-type handling
(`checkSchemaTypeUnion`/`checkContractTypeUnion`) plus a `"number"` case
(`ChatEvent.CostUSD float64`, the first float-kind field any payload
has). Both fixes apply to every future payload with these shapes, not
just the ones that surfaced them.

**Conformance.** `internal/contract/schema_test.go`'s
`TestFixturesValidateAgainstSchema` gained 15 new fixtures across the 7
new payloads (normal / unknown_fields / missing_optionals /
oversized_string, distributed per payload the way Deliverable 2's
status/inbox fixtures were -- not mechanically 4-per-payload).
`stream_snapshot`'s and `chat_event`'s fixtures are built from REAL Go
output (a throwaway scratch test exercised `rules.Bucket`/`rules.Suggest`/
`rules.SuggestAction` and `agents.ChatEvent` directly, then was deleted),
per section 6.1's standard.
`cmd/commandem/contract_stream_test.go`'s
`TestRealStreamOutputValidatesAgainstContractSchema` drives the REAL
`stream.Encoder` + `marshalProjectsWithBucket` (the exact functions
`streamTickOptions` calls), decodes the NDJSON lines it emits, and
validates each against its schema -- the stream-protocol sibling of
Deliverable 2's `TestRealHandlerOutputValidatesAgainstContractSchema`.

**2. Structured suggestion actions.** `rules.Suggest` returns a
free-text string that embeds a literal CLI command ("`commandem approve
catalyst-ui`"), rendered verbatim by the Android P0 client (2026-10-14
screenshot) with no way to turn it into a tappable button short of
parsing shell syntax. `internal/rules.SuggestAction` (`rules.go`) is the
additive, structured counterpart: it walks the EXACT SAME priority chain
as `Suggest`, branch for branch, returning `contract.SuggestionAction{
Kind, Ref, Label}` instead of a sentence. `Kind` is a closed vocabulary
(`SuggestActionNone/Open/Nudge/Approve/Monitor/Vulns/Links/Check/Log/
Review/WorkbenchLand/Custom/Ack/Snooze/Kill`, `AllSuggestActionKinds()`)
pinned in `contract/vocab.json`'s new `suggestion_action_kinds` array and
asserted against the Go consts
(`cmd/commandem/contract_test.go`'s `TestSuggestionActionKindsMatchContract`,
seen RED by dropping `kill` from the Go side) and a new Swift enum
(`SuggestionActionKindVocab`, `WireVocabTests.testModeTierAndFloorVocab`).
`StatusProject`/`StreamProject` both gain two additive fields:
`suggestion_text` (identical to `suggest`, under a name that doesn't
imply "this is a shell command") and `action` (nil when nothing is
dispatchable -- a client renders a button only when present). `Suggest`/
`suggest` are UNCHANGED and stay on the wire for back-compat; nothing
currently reading them breaks.

**3. TypeScript + Kotlin generators (section 5).** `make
generate-contract-ts` (`npx json-schema-to-typescript@15.0.3`, pinned)
and `make generate-contract-kotlin` (`npx quicktype@23.0.170 --lang
kotlin --framework kotlinx`, pinned) run against the checked-in
`contract/schema/*.v1.json` files and write into the gitignored
`contract/gen/{typescript,kotlin}/` tree -- both verified end to end
against all 9 payloads in this unit (real network, real output; see the
commit body). `go list -deps ./cmd/commandem | grep contract/gen` and
`| grep agentdef/gen` both return nothing, confirming neither Go schema
generator (nor, trivially, the npx-only TS/Kotlin path) is a `go install`
dependency. `web/` and `android/` don't exist in this tree yet (both are
P0-in-progress in parallel workbenches per section 5's table), so the TS
target stays a top-level `make` target rather than `web/`'s own `npm run
generate` (move it once `web/package.json` exists), and the Kotlin
target writes a documented, NOT-applied follow-up note naming where
Android's generated-sources path should point once that module exists --
`android/` is deliberately untouched by this unit.


## Tracked TypeScript/Kotlin client drift gate (2026-10-16)

Trigger: `TestContractSchemasInSync` covers Go-to-schema drift, and the C#
emitter has its own check; neither proves that the committed TypeScript or
Kotlin client files still match their schemas and pinned generators. Current
readiness found24 schemas,18 indexed TypeScript artifacts and9 indexed Kotlin
artifacts. Extra outputs are ignored, not a new tracking policy. The existing
section5 and Deliverable3 text above records its earlier nine-payload state;
web and Android consumers now exist.

The bounded developer gate will run the existing pinned Makefile generators
offline into private output, then compare exact bytes only for git-indexed
`contract/gen/typescript/*.ts` and `contract/gen/kotlin/*.kt`. Missing schema,
indexed file or generated output, an empty inventory and failed/unavailable
generators are failures, never empty success. It never updates baselines.
Go install/test does not acquire a Node dependency; this is an explicit
developer acceptance target.

Criteria written first in the private readiness packet:

| Criterion | Evidence / state |
| --- | --- |
| G1 offline real generation | PASS on two corrected launcher runs,33.277s/33.293s. The first launcher failed before output (duplicate npm config and ambient Go toolchain lookup); retained INVALID and corrected only the private launcher. |
| G2 deterministic exact bytes | PASS across two independent output roots for all27 tracked artifacts; no normalization. Only this host/cache is qualified: exact top-level tool versions are pinned, transitive npm dependencies are not repository-lockfile-pinned. |
| G3 bounded indexed scope | PASS. Eleven standalone controls plus actual `make check-contract-clients` pass for all27 indexed artifacts in40.178s. Missing/empty/generator-failure controls refuse; extra ignored output is irrelevant. All tracked client/schema bytes remain unchanged. |
| G4 actual schema discrimination | PASS after correcting a separately retained harness error. Healthy private status schema passes, actual generators both emit qualification_probe and the same comparator reports exactly2 changed artifacts, then exact schema restoration passes. No canonical schema/baseline change. |

This gate does not certify client compilation, full schema membership or
consumer decoder conformance. Those remain separate Mission830 objectives.


Run `make check-contract-clients` explicitly with Python3, POSIX make/process
groups and the two pinned npm generators already cached. The gate supplies
private HOME/config/output and npm/Go offline settings; it never downloads
tools or updates tracked files. `python3 scripts/check_contract_clients.py
--timeout 180` exposes the positive finite generator deadline (180s default).
Exit0 means exact match;1 means drift/missing inputs or outputs;2 means
incomplete checking, including unavailable tools and an empty inventory.

The first actual schema-discrimination run remains INVALID: all three
underlying generation/comparison outcomes were correct, but the harness
required raw `.git/index` bytes to remain identical. A separate private probe
convicted the existing Makefile `git describe --dirty` evaluation: it refreshes
cached index metadata while mode/blob/stage/path records remain identical.
The prospective correction compares those exact semantic records plus all
fixture input bytes, retains raw-index differences diagnostically, and leaves
the product checker unchanged. The corrected full three-phase sample passes.
It does not retroactively regrade the invalid run.

Existing `internal/contract` checks also pass95 test nodes,zero failures/skips.
No Go/schema/C#/Swift/Android/web consumer source was changed. The independent
source review is CLEAR. Full private logs, both readiness roots, all invalid
launchers, actual mutation outputs and child closures are retained in
`orchestration/codex-830-client-drift-20261016`. Normal hooks and immediate
workbench integration follow this qualification.
