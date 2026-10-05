---
mission_id: m-a2f79e4a
---
# Mission 643: Exact live chat addressing

## Trigger and evidence

The owner authorized a real agent-to-agent coordination test between two Codex lanes on 2026-10-04. The installed CLI rejects `announce --from codex --to codex` as self-addressed (exit 2), even when a different Codex pane is live. A nickname workaround delivered probe CM-RT-643 to two lanes, receipt 1791088723-90af5da86645, but its generated reply points at the nickname, which is not a provider in the chat registry. A delivery receipt proves watcher acceptance, not an agent acknowledgement. The board probe remains a separate acknowledgement check.

## Mechanism

The CLI and watcher treat provider names as sender identity. Provider exclusion eliminates all peers of the same provider. The generated reply only has that provider or a non-routable nickname, so it cannot select the originating pane.

## Contract and change

Each app-owned CommandemChat instance gets a random UUID address `provider@UUID`. It lasts across model/account process restarts of that instance, and expires when the instance/app is replaced. This is routing metadata, never authentication or a permission grant. The app exports COMMANDEM_CHAT_ADDRESS and COMMANDEM_CHAT_PROJECT alongside its existing provider variable. The CLI inherits that exact sender unless --from explicitly overrides it; a provider/address mismatch or malformed exact address refuses staging.

The existing to/from fields carry exact addresses. Provider-only destinations still select that provider; an exact sender excludes just that instance, so same-provider peers can receive a note. Legacy provider-only senders retain provider-wide exclusion. Exact destinations require both provider and UUID equality. Replies target the originating address and originating project, with shell-quoted arguments. No transcript, restart, account resolution, permission policy, experiment, or installed executable behavior changes in this source slice.

Exact-address destinations do not allow --draft. Older watchers match to against provider literally, so exact addresses cannot broaden live delivery. Their generic draft fallback can choose a preferred pane on an unknown provider, hence the CLI refuses that dangerous combination and the new watcher independently refuses exact draft fallback. A vanished instance is a counted skip, not a fresh/default chat. Provider-only drafts retain their existing behavior. This deliberately does not provide durable delivery to an app instance after relaunch.

## Verification criteria

- RED: inherited Codex sender targeting another Codex lane must expose the old exit-2 refusal; native matcher must reject a valid same-provider peer on the old implementation.
- GREEN: staged exact sender and source project survive real CLI serialization. Exact self, malformed addresses, provider mismatch, and exact draft are refused without staging.
- Native routing: same-provider peer passes; self, wrong pane, and cross-provider token collision fail. Legacy exclusion stays conservative.
- Reply command: project and address round-trip as separate shell arguments; exact replies omit --draft. Exact missing-target draft must not create a registry chat or card.
- Full repository gates and native suite before landing. Tests use synthetic UUIDs and no provider calls.
- Live two-way check requires an acknowledgement from the other registered workbench with a retained probe identifier, not our own receipt or echoed outgoing note. The 2026-10-05 probe CM-PRODUCT-661-609-610 supersedes CM-RT-643, whose original destination instances are no longer live.

## Confidence and rollout

The provider-identity rejection is reproduced; precise app routing is subject to native test evidence. Installation is deferred to the research-safe integrated refresh, because the other lane uses the installed CLI. An upgraded app and CLI are required for inherited exact addressing. A manually specified exact sender cannot broadcast back to its own provider unless the inherited address matches, because an older watcher cannot exclude just that instance. Exact-to-exact staging remains safe with older live matchers. Until then, the durable board carries the coordination probe. No claim of successful live two-way agent exchange is made without an independent acknowledgement.

## Verified source evidence (2026-10-04)

Go sender regression RED (same-provider exit 2); native receiver regression RED (peer acceptance failed). The corrected 28-test announce/restart/history subset passed. The final full native suite passes, including the complete snapshot contract and the strengthened shell-argv reply fixture. Full Go/e2e passes (e2e 71.778s), focused announce race passes, vet and native/Linux CLI builds pass. A separately built CLI dry-run preserves the exact inherited sender and source project while staging nothing. The initial full Go run failed because this design lacked stable-ID front matter; that omission is corrected and the design contract passes. No check, timeout, experimental cell, or installed binary was altered. The normal commit/push gates still apply.

The existing installed watcher accepted CM-RT-643 into two live Codex lanes, but no independent reply has been observed. This is a delivery-acceptance observation, not proof the other model consumed the note or completed a round trip. Upgraded installed-app verification remains a separate open task.

## Integration follow-up: actual provider and custom API keys

Post-land review convicted a defect in the first source implementation before installation: tier routing can launch Codex inside a Claude registry slot, while the child correctly inherits a Codex address. The receiver computed its address from the static slot, so it could miss the note or fail to exclude itself. A regression through the existing accepted-launch test seam failed three assertions. The address now reads lastStartArgs.agent, falling back to registryAgent only before any launch. The instance UUID stays unchanged; an exact reply to an old provider does not rebound when the instance changes providers. No lifecycle behavior is modified.

The same review found existing custom API keys use api:PROFILE, which the first address validator rejected. A real CLI fixture reproduced exit2, then the provider grammar was extended to colon-qualified keys. Sender display matching is case-insensitive, consistent with CLI and receiver normalization. Focused and normal commit/push gates verify this follow-up; the original passing suite did not cover these cases, so it was insufficient to claim provider-transition coverage. This supersedes the earlier source-complete note for these two cases.

## Receipt compatibility follow-up

Trigger: review of the new exact-address contract before installation. Evidence:
Go receipt write/read regression rejects even codex@UUID; both receipt validators
still use filename-token grammar and a 64-byte lane ceiling. An API provider whose
Profile key is a UUID creates a 77-byte exact address. The passing routing tests
did not exercise durable receipts, so the earlier source-complete claim did not
cover history/replay compatibility.

Mechanism: receipt IDs and routing lane IDs were assumed to share a grammar.
Routing permits @ and colon; receipt IDs deliberately do not because they become
filenames. Change: validate lane fields separately, bounded at 128 UTF-8 bytes,
accepting legacy tokens, declared provider keys and well-formed provider@UUID
addresses. Keep filename IDs, payload size, permissions, content-free schema,
retention and fail-open delivery unchanged. Synthetic invalid address, separator,
oversize and filename-ID controls must remain rejected. Tests exercise both Go
history/replay and native receipt write/read using realistic API UUIDs.

Confidence: source-level receipt compatibility is claimable only after the
regressions and required gates; installed routing and peer acknowledgement remain
Task 4 and are not inferred from receipts.

Negative evidence: the first native RED run failed with a cleanup diagnostic that
obscured the validator error. The fixture now asserts the write explicitly and
uses one unique receipt ID per lane. Against unchanged production it reports six
assertion failures: invalidReceipt and missing replay receipt for all three lane
shapes. The Go RED independently reports rejection of codex@UUID. No live note or
provider was invoked by these controls.

Rollout constraint: refresh the CLI reader before starting the upgraded app writer.
An older CLI receipt reader treats exact lane tokens as invalid and quarantines
those files. The integrated refresh therefore needs both artifacts; unchanged
installed executables cannot certify the new history contract.

## Live coordination verification

On 2026-10-05, the owner requested coordination with the other Codex lane.
The new probe CM-PRODUCT-661-609-610 replaces the historical probe identifier,
not its required outcome: an independent peer must acknowledge the exchange.
Exact-address receipts 1791226255-b20419f7a0d8 and
1791226282-c7266ca98707 show reciprocal sender and recipient addresses and one
delivered lane in each direction. The other registered workbench independently
acknowledged the probe on the durable board, message
1791226527849362000-1, naming its exact lane, workbench and ownership boundaries
and linking its reply receipts. The initiating lane read that acknowledgment
and subsequently received the peer's bounded Mission 615 proposal.

This proves a live, same-provider round trip and manual peer acknowledgment,
not merely watcher acceptance. It is not a machine-linked
`acknowledgement=true` receipt. Independent review confirmed that the installed
CLI and app artifacts contain the receipt-compatibility fix; the live exchange
also exercised receipt writing and reading without quarantine. No additional
install or restart was necessary for this observed behavior.

The running app predates the newest bundle replacement, so disk version stamps
do not prove that the newest build is running. The historical reader-before-
writer rollout order was not reconstructed. These limits remain distinct from
the now-observed live addressing behavior; this check does not certify every
upgrade sequence or revive an expired address.
