---
mission_id: m-668cab14
---
# Mission 518: multi-account usage widget

## Trigger and evidence

The Home usage widget summarizes providers, but its subscription rows have no
account identity. After provider-neutral account profiles shipped, a machine
with two Codex or Claude subscriptions still saw one ambiguous row. The fleet
wire contract contains `provider`, `kind`, and `window`, but no `account`, and
`usage --fleet` reads only the inherited Claude cache while emitting one generic
Codex and Gemini row.

## Mechanism

Account selection is isolated correctly at process launch, but usage evidence
is collapsed before it reaches Home. Claude's per-turn rate-limit event is also
discarded for named profiles to avoid overwriting the default cache. Codex has
an account-addressable, read-only quota RPC that consumes no model turn. Gemini
does not expose a quota percentage or reset through its CLI.

## Change

Add an optional `account` field to each fleet usage row and emit subscription
rows for every configured Claude, Codex, and Gemini profile. Keep the existing
schema version because this is an additive JSON field.

- Persist Claude rate-limit windows in an account-scoped cache. Preserve the
  existing default cache path for compatibility.
- Read Codex quota for each configured profile through its read-only account
  RPC, concurrently and with a bounded timeout. Render the provider's reported
  windows; a failed or unsigned-in profile remains an account-labeled unknown.
- Emit an account-labeled Gemini row while stating that Gemini exposes no quota
  percentage. Do not apply the legacy global 429 observation to every named
  profile because that evidence lacks account attribution.
- Show the account between provider and window in Home and in the fleet text
  output. API-key spend and aggregate transcript estimates remain unlabeled
  because Commandem cannot attribute those legacy receipts to a profile.

## Effect and claim boundary

The widget distinguishes configured identities and never merges one account's
headroom into another's. Exact Claude numbers appear after that account has
produced a rate-limit event. Codex reads are exact and spend no model turn.
Gemini remains explicitly unknown until its CLI exposes an account quota
contract. Account names are local data and are not added to fixtures, docs, or
committed snapshots.

## Verification

- Go tests pin account-scoped Claude persistence and fleet folding for multiple
  Claude, Codex, and Gemini profiles.
- Swift tests decode the additive field and pin account labels in the rendered
  document.
- A hermetic fleet invocation proves default-only compatibility and named
  profile separation without real credentials.
- Build and inspect the deterministic Home fixture; no physical mobile test is
  required because this phase changes only the macOS Home widget and CLI.
