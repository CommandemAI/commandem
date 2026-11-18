# Offline continuity contract sample — Mission m-2823edae

Criteria frozen before execution on 2026-10-04. `manifest.json` contains synthetic
cases and exact expectations; it is neither training data nor human relevance
labels. All project/Profile/session identities are fictional. No Exampleapp corpus,
provider requests, embeddings, accounts, scorer activation or installed binary is
used. The runner confines memory to a temporary support directory and disables
embedding configuration explicitly.

Pass/fail criteria:

1. Exact model/effort changes preserve native identity; cross-provider/Profile
   continuation offers a reviewed bridge rather than reusing a session.
2. Browse restores only the exact destination project session; ordinary agent
   browse is clean. Missing Profiles and blocked/privacy-incompatible routes do
   not proceed. A tombstoned session cannot resume.
3. Coincident opaque native IDs remain separate Matrix nodes by provider/Profile.
4. Real local memory retrieval returns the current superseding decision and the
   cross-project positive control. Stale decisions, unrelated queries and a
   project-excluded decision never satisfy the expected set.
5. Real bridge preview/review accepts allowed exact evidence, hides denied source
   text, refuses stale review and refuses empty candidate evidence. Requested
   model/effort stay requested; caller-supplied resolved values do not become fact.
6. Every case receives its own observed result, exact expected comparison and
   verdict. A changed expectation cannot be regenerated from the observation.
   Positive and negative controls must produce different observable results.
7. A deterministic manifest digest and canonical sorted retrieval sets make the
   run repeatable. Optional result files contain synthetic metadata only.

Any unexpected selection/refusal or missing case fails this fixture design and
blocks claims of contract readiness. A passing result establishes API behavior on
these explicit synthetic inputs only. It does not establish learned retrieval
quality, transcript parser completeness, model memory, real-user transfer, or
GNN promotion. The approved parent design's collection, grouped validation,
training and blind Exampleapp gates remain unchanged and pending.

Run: `COMMANDEM_FIXTURE_RESULTS=/tmp/continuity-results.json go test
./internal/continuityfixtures -run TestFrozenContinuityManifest -count=1 -v`.
The optional result file is mode 0600 and never touches the canonical journals.

## Integrated revision, frozen before the second run

The first 22-case API sample passed (manifest SHA-256 `64dde6dcfac8782fecd2efebe9c223b1cb7444fc0bed05e036284db1e73d1703`). Its retrieval and
bridge controls were separate. This revision strengthens criterion 5: each bridge
case must actually retrieve `current-decision` through `memory.Search`, create its
provenance-bearing candidate and preview, and exercise the real reviewed payload.
Allowed output must contain the current protocol and never the superseded one;
denied/stale output must be empty. Expected values are frozen in manifest.json
before executing this revision. No previous negative was concealed or repaired
by changing an expected selection.
