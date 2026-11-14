---
mission_id: m-3724e00d
---
# Mission 545 design: Privacy suite

Mission ID: `m-3724e00d`

Status: implementing

Scope: Data Use Gate + Incognito, with a Strict Privacy preset

## Trigger, evidence, and claim

The owner asked for two related guarantees:

1. stop sensitive work from reaching an account whose provider may use it for
   model improvement; and
2. let a session end without leaving conversational artifacts on the local
   machine.

Those are different boundaries. The first controls **egress and provider data
use**. The second controls **local retention**. Commandem's existing Private /
Local Loadout changes routing but still permits ordinary transcript, draft,
attachment, cache, provider-session, and indexing persistence. The current
Claude disclosure also hard-codes a consumer-policy default that is no longer a
sound universal claim. A single `private` boolean would hide both problems.

The product claim is therefore deliberately narrower and testable:

> Before Commandem launches a provider client or sends a request, the Privacy
> suite evaluates the project's sensitivity, the context Commandem can observe,
> the selected Profile's evidence-backed data-use posture, and the requested
> retention mode. It blocks, reroutes, redacts, or asks when those facts do not
> satisfy policy. Incognito removes Commandem-owned conversational artifacts
> and supported provider-session artifacts at session end. Unknowns and durable
> side effects remain visible; they are never relabeled as private.

This is not a promise that Commandem can prove a provider's internal behavior,
detect every sensitive fact, erase data already transmitted, or observe every
file a provider-native CLI reads.

## One suite, three independent controls

Privacy is a vector, not a mode:

| Dimension | Values | Question answered |
|---|---|---|
| Egress | `local_only`, `provider_cloud`, `third_party_tools` | Where may bytes go? |
| Provider data use | `local`, `verified_no_training`, `attested_no_training`, `training_eligible`, `unknown` | What evidence supports the provider/account posture? |
| Local retention | `standard`, `incognito` | What conversational material may remain on this device? |

The UI may offer presets, but every receipt and gate decision stores all three
dimensions. In particular, Incognito is never described as preventing provider
training, and a no-training Profile is never described as leaving no local
history.

### Presets

- **Standard** uses the project's normal routing and retention policy. The Data
  Use Gate still enforces the project's minimum privacy requirement.
- **Incognito** keeps the normal eligible routing policy but requests ephemeral
  local retention. The provider posture remains visible beside it.
- **Strict Privacy** combines Incognito with `local_only` or a Profile whose
  no-training posture satisfies the project's minimum. Unknown or
  training-eligible Profiles are ineligible; Commandem reroutes or blocks.

Do Not Disturb remains a notification/attention mode. It can be scheduled beside
a privacy preset, but it is not part of the privacy guarantee.

## Provider posture is evidence, not a provider label

The unit of configuration is a named **Profile**, because two accounts for the
same provider can have different product terms and account controls. A Profile
stores only non-secret posture metadata; provider-owned credentials stay in
their existing roots.

```text
ProviderDataUsePosture
  provider
  product_family          consumer | business | api | local | unknown
  auth_family             api_key | subscription | managed | local | unknown
  status                  local | verified_no_training |
                          attested_no_training | training_eligible | unknown
  evidence[]              source URL, source revision, observed fact, checked_at
  account_attestation?    operator statement, recorded_at, valid_until
  retention_caveats[]
  expires_at
```

`verified_no_training` means Commandem can derive the claim from the product /
credential family and a current first-party policy. `attested_no_training`
means the provider offers a setting that Commandem cannot read and the operator
has confirmed its state. It must never render as verified. A missing, expired,
conflicting, or unrecognized fact produces `unknown`, not an optimistic default.

The provider-policy registry is versioned, ships with source URLs and review
dates, and expires facts after a bounded interval. Runtime decisions record the
registry revision used. It is data, not scattered conditional copy in
`claudeauth.go` or a Swift view.

### Baseline as of 2026-09-23

This table seeds the first registry; it is not a timeless product promise.

| Provider product family | Initial posture | Evidence boundary |
|---|---|---|
| Anthropic commercial/API | `verified_no_training` | Anthropic says commercial inputs/outputs are not used for training by default, subject to explicit opt-in/feedback exceptions. |
| Anthropic Free/Pro/Max, including Claude Code | `attested_no_training`, `training_eligible`, or `unknown` | The current consumer policy ties model improvement to the user's choice and other stated exceptions; Commandem cannot read the account toggle. The existing blanket “on by default” warning must be removed. |
| OpenAI Business/Enterprise/Edu/API | `verified_no_training` | OpenAI says business/API inputs and outputs are not used for training by default; API abuse-monitoring retention is a separate caveat. |
| OpenAI personal/Codex | `attested_no_training`, `training_eligible`, or `unknown` | The personal improvement control and Codex environment-sharing control are separate settings Commandem cannot currently read. |
| Gemini API paid services | `verified_no_training` with retention caveats | Google's current terms say paid-service prompts/responses are not used to improve products, while safety/abuse retention may still apply. |
| Gemini API unpaid services | `training_eligible` | Google's terms permit product/model improvement and warn against submitting sensitive material. |
| Local model endpoint | `local` only after transport validation | `localhost` is insufficient if a proxy or tool can egress; validate endpoint and tool capabilities. |

Primary policy sources:

- [Anthropic consumer model-training policy](https://privacy.claude.com/en/articles/10023580-is-my-data-used-for-model-training)
- [Anthropic commercial model-training policy](https://privacy.claude.com/en/articles/7996868-is-my-data-used-for-model-training)
- [OpenAI personal-service data controls](https://help.openai.com/en/articles/5722486-how-your-data-is-used-to-improve-model-performance)
- [OpenAI business data privacy](https://openai.com/business-data/)
- [OpenAI API data controls](https://platform.openai.com/docs/models/default-usage-policies-by-endpoint)
- [Gemini API terms](https://ai.google.dev/gemini-api/terms)
- [Gemini API zero-data-retention guidance](https://ai.google.dev/gemini-api/docs/zdr)
- [Gemini Apps Privacy Hub](https://support.google.com/gemini/answer/13594961?hl=en)

## Policy ownership

The layers have distinct authority:

- **Project** owns the minimum sensitivity and privacy requirement:
  `public`, `internal`, `confidential`, or `restricted`, plus optional
  restricted paths and data categories.
- **Profile** owns the provider/account identity and its evidence-backed data-use
  posture.
- **Loadout** requests a privacy preset, eligible Profile, tools, and a fallback
  Profile/local route. It may strengthen, never weaken, the project minimum.
- **Mission / automation / chat** chooses an eligible Loadout for a run. An
  unattended path cannot acknowledge an unresolved privacy prompt.
- **Fleet policy** may impose a stronger minimum across every project and node.

Scheduled Loadout changes may automatically move to a stricter posture. A
schedule may not silently lower the active project's minimum or end Incognito;
such a transition waits for an explicit approval and produces a receipt.

## Data Use Gate

### Inputs

The gate combines explicit classification with local evidence:

1. project and restricted-path policy;
2. the Context manifest's Commandem-owned task, memory, attachment, steer/A2A,
   and retrieval entries;
3. deterministic local detectors for credential material, high-confidence PII,
   health/financial/customer/legal categories, and operator-defined patterns;
4. the effective Profile posture and source freshness;
5. the provider client's workspace and tool capabilities; and
6. the requested retention mode.

Scanning is local. Raw matches do not enter telemetry, receipts, notifications,
or a cloud classifier. Low-confidence detections warn; they do not silently
rewrite source code. High-confidence credentials block or offer a local
redaction before any request leaves the process.

The existing `internal/secrets` checks are reusable primitives, not the gate:
today they redact display output and scan commits, but do not mediate every
outbound request.

### Addendum 2026-11-13: personal data is logged, not refused

Owner decision, 2026-11-13: "Log-only everywhere for personal data; refuse only
credentials and projects I marked restricted". It followed the owner's remark
"i thought we changed the privacy settings to just log concerns without making
them critical", and supersedes the parts of the guardrail redesign (design
review 19, rows 4, 12 and 14) that refused or asked about personal data.

What is logged and sent. A personal-data finding (email address, US SSN
shape, payment card number) in the text of a request is admitted for every
authorship (the owner's typing, inserted text, relayed notes, automatic turns,
agents, unknown clients), in a watched chat or an unattended run, in standard
and incognito mode. Each such send writes a privacy receipt carrying the
resolved authorship, the rule id, the finding kinds and the unattended flag,
and a watched chat shows a quiet label on the message. No value, line or path
is recorded. If the receipt cannot be written the request is refused, because
the receipt is the only record.

What is still refused, whatever the settings say:

- any credential finding;
- a confidential or restricted project, an explicit minimum posture, or
  restricted paths, when the provider posture does not satisfy them;
- strict mode with a provider that is neither local nor no-training;
- the owner's own configured sensitive patterns and declared data categories
  (acknowledge in the Mac app in a watched chat; refused in an unattended
  run).

In one sentence each (follow-up of 2026-11-13, after the re-audit):

- Logged and sent: personal data (email address, SSN shape, card number) in
  any text Commandem sends, from anyone, watched or unattended. Every such
  send has a receipt naming the finding kinds, and a label where there is a
  chat to show it.
- Refused: credentials always; a confidential or restricted project when the
  provider does not meet its requirement; strict mode without a local or
  no-training provider; your configured patterns and declared categories
  until you acknowledge them.
- A confidential or restricted project whose provider DOES meet its
  requirement is not a refusal case. The request is sent, and personal data
  in it is labelled and receipted (rule `posture_satisfied_label`, source
  `project_classification`). The two message settings below do not apply in
  such a project, and `privacy show` says so. Earlier text here and in the
  prefs help read as if such projects were always refused; they were not, and
  personal data went out with finding counts but no label.

Records, and how long they last. `privacy_receipts.jsonl` keeps the last 2000
labelled sends, 500 other allow decisions and 500 refusals or review
decisions, each class separately. An unattended run that sent personal data
also has its finding kinds in `privacy_run_labels.jsonl` (last 2000 lines), so
its Debrief can say so from any later process; the run receipt carries the
same kinds as `personal_data_sent`. The kinds are not a field on the run
record itself.

Who can answer under `ask`. A refusal is answered from the Mac app (or a
terminal) on the chat process's own standard input, for that exact text. A
client attached to a shared session, the web client and the phone cannot: an
acknowledgement line from them is dropped, the gate refuses it, and the
refusal they are shown offers no answer. A value allowed this way is covered
for that chat only (project, provider and account, in memory, 12 hours), is
consulted only when the rule is `ask`, and so never overrides `block` and
never crosses into another project. The legacy `--privacy-ack` flag needs a
terminal and covers one refused request. Over the shared-session transport
every declared authorship reads as unknown, whatever spelling of the key a
client sends.

Opt-in stricter rules, each `label` (default), `ask` or `block`, global with a
per-project override in the owner's settings (never the committed manifest):

- `commandem prefs privacy_owner_messages <value> [<project>]` for the owner's
  own messages in a watched chat;
- `commandem prefs privacy_other_messages <value> [<project>]` for text the
  owner did not write and for every unattended run. Under `ask` a watched chat
  can acknowledge the exact refused message once; an unattended run is
  refused, because no one is there to answer.

`commandem privacy show <project> --json` states the rule and its source for
each authorship under `effective.authorship`, and lists what is always refused.

This gate sees the text Commandem sends. It does not see files a provider
client reads after launch or where an agent sends them; `autopilot --sandbox`
and the egress allow-list bound that.

### The opaque-client boundary

For API-shaped integrations, Commandem can evaluate and optionally redact the
request it constructs. Provider-native clients are different: after launch they
may add system context, read files, compact transcripts, or call tools outside
the exact payload Commandem saw.

Therefore confidential/restricted decisions happen **before process spawn** and
use the client's entire granted workspace/tool capability. A prompt-level scan
cannot authorize a native CLI against a restricted workspace. If Commandem
cannot constrain or observe that capability, the decision records the unknown
and blocks Profiles that do not satisfy the project's workspace-level policy.
The Knowledge & Context inspector continues to show provider-added context and
file reads as unknown; the Privacy suite consumes that honest boundary instead
of pretending the inspector saw them.

### One mandatory launch seam

Every execution path calls one provider-neutral preflight before starting a
client or sending bytes:

- interactive chat and resume;
- `autopilot`, `orchestrate`, and `conduct`;
- model-backed review, suggestion, analysis, and evaluation helpers;
- attachments, A2A, MCP/tool context, and memory seeds;
- scheduled/background automation; and
- remote nodes and mobile-triggered turns.

No caller may directly spawn a provider client with privacy-relevant context.
The implementation should move process creation behind this seam rather than
attempting to remember a growing list of call-site checks.

### Decisions

The deterministic result is one of:

- `allow`;
- `allow_with_redaction` (only where Commandem owns the complete payload);
- `reroute` to an eligible Profile or local provider;
- `require_acknowledgement` for a policy-permitted, interactive exception; or
- `block`.

Restricted policy can forbid acknowledgement entirely. Unattended work either
reroutes or blocks with a self-explaining reason. The decision names the trigger,
observed evidence, governing rule, chosen mechanism, expected effect, and
unknowns.

## Incognito retention contract

Incognito means **no Commandem-owned conversational content survives the
session**. It covers:

- transcripts and summaries;
- drafts and composer recovery state;
- copied or generated attachments and thumbnails;
- context manifests, memory candidates, search/index entries, and smart-reply
  caches;
- provider-session files created in an isolated state root; and
- temporary logs containing prompt, response, or tool output.

Each provider adapter declares `supported`, `partial`, or `unsupported` with an
artifact inventory. Full support requires an ephemeral provider state root or a
documented no-history mode, plus a credential mechanism that does not copy a
long-lived secret into that root. An adapter with unavoidable history is not
shown as fully Incognito.

The active session has a persistent, unmistakable Incognito indicator. **End &
Purge** closes the provider process, deletes the inventory, invalidates in-memory
caches, and verifies absence. A crash-safe tombstone written before launch lets
the next app start finish an interrupted purge before opening normal history.

Incognito does not erase:

- repository/filesystem changes the agent intentionally made;
- Git commits, messages, or external side effects;
- content already sent to a provider; or
- the minimum security receipt described below.

The UI states those exclusions before starting the session. A tool-capable
Incognito run may therefore leave work product even though its conversation is
gone.

## Privacy receipts without content leakage

Privacy decisions need evidence, but an audit record must not become a shadow
transcript. The suite writes a separate 0600, capped `PrivacyReceipt` containing:

```text
schema_version, decision_id, timestamp
trigger_kind, run/session reference (opaque identifier only)
project classification + policy revision
finding categories + counts + salted digests (never raw matches)
Profile/provider/product family + posture + evidence revision
egress posture, retention posture
decision, rule id, fallback/override authority + expiry
artifact-inventory result and purge result
unknowns and limits
```

Existing safety receipts for executed tools remain subject to their own bounded
retention because workspace mutations must be attributable. Incognito suppresses
prompt/response/task/diff content in the joined view; exact paths or arguments
that contain detected sensitive text are locally redacted. The start sheet says
that a content-free privacy/security receipt remains.

Replay and Monitor link the decision to the Context manifest while it exists.
After Incognito purge, they retain only the content-free receipt and show that
the conversational artifact was deliberately purged, not “missing.”

## Product surface

The suite lives in **Settings > Security > Privacy** rather than creating
another top-level settings category.

- **Privacy overview:** effective Fleet minimum, provider registry freshness,
  active Incognito sessions, residual artifacts, and last failed gate.
- **Profile:** a Data use badge (`Verified`, `Attested`, `Eligible`, `Unknown`,
  `Local`), source/caveat detail, account attestation, expiry, and recheck.
- **Loadout:** Standard / Incognito / Strict Privacy preset, required minimum,
  preferred fallback Profile/local route, and schedule. Inherited project rules
  are visible and not editable from the Loadout.
- **Project:** sensitivity, restricted paths/categories, and a dry-run scan that
  never uploads matches.
- **Composer:** a compact preflight chip such as
  `Confidential · Codex personal · Opt-out attested · Standard retention`.
  A blocked chip opens the causal gate sheet.
- **Dock/menu-bar context menu:** a Privacy Mode submenu for Standard,
  Incognito, and Strict Privacy. Unsupported combinations explain why instead
  of silently degrading. The active Incognito/Strict state has a visual
  indicator.
- **Monitor / Replay / Notifications:** show blocks, reroutes, stale evidence,
  failed purges, and expiring attestations. Privacy alerts use the notification
  priority policy but cannot be made silent when action is required to prevent
  egress.

The Evidence-backed Gate Composer may display and explain a privacy gate, but a
Mission cannot edit or satisfy the system privacy rule with task evidence. The
Privacy suite remains a mandatory system gate.

## Delivery slices

1. **Correctness baseline:** replace the static Claude warning with the
   versioned provider-policy registry and `verified / attested / unknown`
   language; expose it on Profiles and in `doctor`.
2. **Classification and dry run:** project policy, local detectors, context
   inventory, and a no-egress evaluation command/UI.
3. **Mandatory launch seam:** route all interactive, unattended, scheduled,
   mobile, and remote provider starts through one decision engine; land block
   and reroute first, redaction only on complete API-shaped payloads.
4. **Incognito adapters:** artifact inventories, ephemeral roots, visible state,
   End & Purge, crash recovery, and provider support matrix.
5. **Integrated suite:** Loadout presets/schedules, Dock menu, receipts,
   Monitor/Replay/Notification integration, and polished snapshots.

## Implementation record

The provider correctness baseline is implemented in registry revision
`2026-09-23.2`. `internal/privacy/provider_postures.json` is the shipped data
source; it records product/auth family, posture, first-party evidence URL and
revision, the observed fact, review time, retention caveats, settings URL, and
an expiry. The loader validates identities, statuses, evidence completeness,
timestamps, HTTPS sources, and revision agreement. Unknown identities and
expired or invalid evidence fail closed to `unknown`.

The registry includes Anthropic consumer/commercial, OpenAI consumer/business/API,
and Gemini paid/unpaid API facts. `doctor` and the node startup disclosure now
derive their Anthropic result from that registry. Consumer subscription auth remains `unknown` because Commandem
cannot inspect Model Improvement; commercial API auth is
`verified_no_training` only while its qualified first-party evidence is
current. OpenAI consumer is likewise unknown until attested; business/API facts
are qualified verified defaults. Gemini unpaid API is training-eligible (with
the documented regional exception retained as a caveat), while paid API is a
qualified verified default with explicit retention caveats. Tests pin every
baseline, expiry downgrade, unrecognized-family behavior, and defensive
registry reads. Local transport validation remains part of the gate rather than
a provider-label shortcut.

Profiles now persist a non-secret product-family binding and an optional bounded
operator attestation beside their provider-owned credential root. Existing
registries decode without migration and default conservatively: Claude and
Codex consumer Profiles are `unknown` until attested; Gemini unpaid API is
`training_eligible`. Verified business/API facts come only from current registry
evidence. A consumer operator statement can yield `attested_no_training` or
`training_eligible`, carries recorded/expiry times, and automatically returns to
`unknown` when stale. It cannot override a verified or training-eligible
provider fact, and it cannot upgrade expired registry evidence.

`commandem account --agent <provider> privacy [profile]` owns the mutation;
`account ... list --json` projects the effective posture, evidence revision,
caveats, reason, and attestation window without exposing a credential path. The
Profiles manager presents the same causal fields and first-party links next to
routing and Loadouts. Snapshot `26e-account-profile` pins the 600×760 layout.

The mandatory launch seam is implemented in `internal/privacygate`. The
`internal/agents` process boundaries cover persistent Claude chat, every
resume-per-turn adapter, and all headless Claude work; the `internal/llm`
resolver returns guarded providers for CLI and HTTP queries. Targeted review,
codebase evaluation, roadmap suggestion, memory import, commit drafting, and
adoption bind the target working directory instead of relying on the caller's
current directory. Mobile and remote/scheduled launches inherit those same
runtime boundaries. Named role Profiles are resolved before configured model
queries and their provider state root is selected for Claude, Codex, and
Gemini.

The gate currently implements `allow`, interactive `require_ack`, and `block`.
Unattended acknowledgement is refused. Deterministic reroute remains owned by
the declared Profile fallback chain, and payload redaction remains deferred
until an API-shaped adapter can prove it owns the complete payload. For a
persistent native chat, workspace eligibility is checked before spawn and each
later user payload is checked before write; this proves refused bytes were not
sent, while honestly not claiming that a process already admitted for the
workspace was never started before a later sensitive turn arrived.

The first provider-aware Incognito adapter is also implemented. Claude launches
with `--no-session-persistence`, must start fresh, disables Commandem's
last-session/handoff/Mission-anchor/re-seed/refusal-content stores and sidecar
sessions, and places decoded attachments in one 0700 per-session root. A 0600
content-free tombstone makes normal End & Purge verifiable and lets the next
Commandem process remove roots whose owner died. The provider support table is
fail-closed: Codex, Gemini, Local, Antigravity, and Goose refuse Incognito until
each has a verified ephemeral conversation mechanism. The additive chat hello
field exposes active Incognito state for the UI slice without confusing it
with provider data-use posture.

The integrated Privacy surface is now implemented. Security owns the default
privacy mode and routes directly to Profile evidence and Loadout presets;
Loadouts persist Standard, Incognito, or Strict Privacy; the Dock menu can
switch the default without opening the app. Each composer resolves pane,
project, then global mode, shows a content-free preflight chip with the project
classification, selected Profile, and observed posture, and starts private
modes as fresh conversations. Private drafts and transcript caches are not
written, provider/model auto-routing is disabled, and unsupported adapters are
both disabled in the picker and refused at the Go boundary. Monitor has a
Privacy scope, while Replay correlates privacy decisions to a run and states
when conversational evidence was deliberately purged.

Every launch decision and Incognito purge now writes a bounded 0600 JSONL
privacy receipt. Receipts contain the decision identity, classification,
provider/Profile, posture evidence revision, egress and retention mode, rule,
counts, installation-salted finding digests, acknowledgement state, and named
unknowns—never prompts, matched values, response text, or raw paths. A failed
receipt write fails the launch closed. The ledger retains 500 records; tests
prove a credential match is represented only by its count/digest and an
Incognito prompt/attachment is absent after verified End and Purge.

## Acceptance gates

- A stale policy source or changed/unknown credential family becomes `unknown`;
  it never remains green from cached copy.
- Consumer opt-out state renders `attested_no_training`, never verified. An
  API/business Profile backed by a current first-party fact can render verified.
- A fake restricted project plus an ineligible Profile is blocked before the
  fake provider process writes its spawn marker.
- The same fixture reroutes to an eligible local/Profile fallback when policy
  allows it, and the privacy receipt names the exact rule and evidence revision.
- Every model-launching command is enumerated by a coverage test; a new direct
  spawn fails architecture validation.
- A raw secret fixture is absent from receipts, logs, notifications, manifests,
  and the generated support bundle.
- Prompt-only safety is not claimed for an opaque client: restricted workspace
  access plus unknown provider posture blocks even when the typed prompt is
  harmless.
- After normal Incognito exit and a simulated crash, transcript, draft,
  attachment, thumbnail, provider-session, context, cache, memory, and index
  fixtures are absent. The content-free receipt remains and reports purge
  success. Intentional repository changes remain and are disclosed.
- Unsupported/partial providers cannot display the full Incognito guarantee.
- Swift document tests and snapshots cover Security, Profile, Loadout, composer,
  Dock/menu-bar, and blocked-decision states at their real pane sizes.

## Non-goals and honest remainder

- Certifying a provider's compliance or legal interpretation.
- Perfect classification of secrets, PII, regulated data, or proprietary code.
- Retrospective deletion from a provider or third-party tool.
- Inferring hidden provider context, file reads, or account settings.
- Treating “local endpoint” as no-egress without validating its transport and
  tools.
- Replacing enterprise DLP, legal review, or operating-system isolation.

The suite is useful precisely because these remainders are explicit. It makes a
bounded decision from current evidence and blocks when the boundary prevents a
privacy claim.
