# Codex mobile transcript grouping

This increment is in qualification, not shipped. Codex mobile transcripts exposed too many separate thinking and tool disclosures. Synthetic fixtures retain the observed 17- and 29-detail kind sequences while replacing all session text. They let the same grouping contract be checked without accessing a provider or an owner's transcript.

## Presentation contract

The expanded corpus is `contract/fixtures/transcript_presentation/v1.json`: **16 cases**, SHA256 `d9070db232ec40a6d474277eb276383fd94a3cdf9122798aa6790f0c84e49e8d`. The original 14 case payloads remain unchanged; two new cases cover counted empty reasoning with a retained tool and omitted earlier activity, and an omission notice without activity. Corpus IDs remain assertion identities, not provider capabilities.

Within each assistant message, tool calls and reasoning form independent groups even when interleaved. Two or more calls fold behind a gear/count header; attached outputs do not add calls. Readable singleton reasoning stays visible without a tap. Empty-only logical reasoning has an honest unreadable state rather than an empty disclosure. Equal text in distinct records remains distinct; source normalization removes only exact duplicate summary parts within one source record.

Narration, user input and answers retain their own text surface. Resident details supply ordered activity and separate main text, not their original interleaving; clients must not invent that chronology. A missing readable summary neither decrypts content nor certifies encryption, transport or storage. Live thinking deltas and resident logical records are different inputs: an empty stream chunk does not, by itself, establish an opaque reasoning record.

The coordinator approved an additive extension to the version-1 generated client contract: optional `stepCount` on reasoning details has an effective default of **1**, and optional `earlierSteps` on messages has an effective default of **0**. Omitted fields must keep older payload decoding and encoding omissions identical. This supersedes the earlier frozen-shape statement for these two approved fields only; it is not a new provider, `Profile` route or capability claim. The current scoped five-target generation and 40-artifact guard pass; final source binding and full qualification remain pending.

Empty reasoning is counted separately from the reader's bounded **120 content-detail** window, so unreadable records cannot fill the call-admission budget and silently hide the newest tool/output. A counted summary is one resident row representing its exact logical total, never that many invented rows. The HTTP presentation caps remain **32 physical details per message** and **160 physical details per page**, not 80. When content is actually omitted, `earlierSteps` reports the exact omitted logical-step count; compacting represented reasoning into a count is distinct from omitting it. The nonzero notice **N earlier steps not shown** is message-level, outside the activity fold and visible when the activity preference is off. Narration, retained tool output and answers must stay intact. These authorized policies now have the bounded matching proofs below; normal precommit, final source binding and full qualification remain pending.

Web result attachment remains request-scoped across narration, with terminal/stale events unable to reopen an idle turn. Missing readable text still provides no encryption provenance.

## Live metadata propagation: private focused checkpoint, 2026-11-02

The additive `ChatEvent.stepCount` and `ChatEvent.earlierSteps` fields already existed, but the live consumers did not carry them through the saved-message presentation contract. Synthetic semantic REDs showed the web reducer discarding blank thinking before reading its explicit count and failing to copy omission totals, while the iOS event decoder dropped both fields. A separate completed-message RED and an actual-source callback RED distinguished metadata attached to earlier narration from metadata attached to the later answer. These are latent contract gaps, not evidence that a current provider emits these fields.

An explicit positive `stepCount` on a live thinking event creates one resident summary with that logical total, including when its text is empty; it never creates that many rows or establishes encryption provenance. Uncounted readable deltas retain their existing coalescing, blank thinking without a positive count remains ignored, and tool events do not acquire reasoning counts. A supplied positive `earlierSteps` is an absolute per-message total: replay replaces it rather than adding it again. Missing or nonpositive values leave the existing total unchanged. Legacy absent-key encoding and presentation defaults remain unchanged; this increment adds no corpus or retention policy.

The web caller establishes a delta or completed-message target before applying that event's omission metadata, and applies terminal metadata before releasing request ownership. The iOS decoder carries both optional fields into `MobileTurnAccumulator`; live, partial and final `ChatMessage` projections copy its omission total. These changes preserve narration, the answer and tool identity/output while passing supplied counts to the existing generic grouping code.

The recorded focused results in `live-count-propagation-unit-r1` are **18 web reducer tests**, **two TypeScript-AST-extracted actual-callback controls** and **four Foundation XCTest methods**, all passing after their semantic REDs; separate web typecheck and scoped offline asset generation exited **0**. The callback sample uses actual reducer exports with synthetic synchronous updater queues, not mounted React. The Foundation sample compiles the exact production `ChatModels.swift` and `MobileTranscript.swift`; `ChatView.swift` projections were source-inspected but excluded. Original compiler/path instrument-invalid attempts remain recorded separately from semantic REDs. Source adoption preserves the nine consumer/test/asset files byte-for-byte, but does not turn these historical focused results into fresh qualification on the adopted base. This checkpoint certifies no current producer emission, real route, iOS SDK app compile, browser/phone UI or provider runtime, and does not change the declaration matrix below.

## Bounded evidence, 2026-11-01

Earlier 14-case results remain historical: one Mac reference method, iOS 23 logic/four mounted tests, web 184 tests and their synthetic captures. They are not substituted for the expanded scope. All raw negatives remain recorded: iOS two metadata REDs with two healthy controls; web four expected count/omission failures; Go six reader failures plus one mapping failure; Mac three failures with one healthy legacy method; the Go first matching run's **22/23** and old 15-field inventory-guard failure; and the Mac 20-method run with **18 PASS / two expected codec failures**.

| Current finite scope | Recorded result | Claim boundary |
| --- | --- | --- |
| Go mapping | **23 root tests + 86 subtests = 109 PASS**. | Hermetic mapping/contract checks, not live provider output. |
| Codex history reader | **47 root tests + 26 subtests = 73 PASS**. | Synthetic local records, bounded counter/content retention and omission disclosure. |
| Generated clients | **Five targets** generated in R2, literal exit **0**; `check_contract_clients` checks **40 artifacts**, exit **0**. | Approved additive version-1 fields; final source binding remains separate. |
| Web | **193 tests PASS**, no skips, typecheck and asset generation exit **0**. Preserve the zero-count run's **191 PASS / two semantic failures** before the two minimum-one normalization changes. | Synthetic normalized corpus and production reducer/component code, not account or provider certification. |
| Mac | Exact **24-method** bounded cohort exits **0**, including the expanded shared corpus and matching counter/codec controls. | Current fixture proof, not a full Swift suite or live Mac runtime attestation. |
| iOS | **29 logic methods / six mounted methods**, literal native **0**. | Root personally viewed **five of the 11** current screenshots. Remaining six are inventory/automated-test evidence, not personally viewed visual proof. |
| Current web capture | **Three scenarios / five 320×900 PNGs**: original readable 29-detail case, counted 120 reasoning with retained tool/output and earlier 17-step notice, and omission-only data without activity. Node/Chrome exit **0**, no signal requests, own server closed, immediate process group absent, no runtime/network errors; root viewed all five originals. | Production React component and real CSS, not a full App, authenticated phone, physical device or live provider. Web has no activity-off preference; its omission-only case is absent activity data. iOS separately exercises its real activity preference. |

For iOS, the counted collapsed and expanded images visibly retain **120 reasoning steps**, **17 earlier steps not shown**, the retained tool/output and separate answer. The activity-hidden screenshot also visibly contains the 17-step notice. The root initially misread a resized copy as missing that line. Reopening the exact original **1178×2556** image (SHA256 `928d39fa7be6af875bcf76c3a1245a0de22ad3b28be8671fef2f2b42ffba12fa`) refuted that absence hypothesis. The original interpretation is preserved with a correction (receipt SHA256 `a39f432267cbeb6dcf7e55905c3f316b3da26e36bde4e154b68a2156c775bd1c`); no source, test, image, probe or run changed to obtain it.

Recollapse assertions establish removal of expanded content; transitional screenshots do not establish settled row geometry or a lasting blank-tail guarantee. Personally viewed settled initial states and the finite visibility observations above are the limits of the visual claim.

The earlier readable-singleton no-tap RED, neutral-copy RED and original iOS 17/29 cohort exit 65 are retained. A bounded AX diagnostic found broad `firstMatch` resolving to the `brain.head.profile` icon; the second matching text and exact actual button exposed **10 reasoning steps**. This convicted the test query route, not a product-label or VoiceOver defect. Exact button targeting repaired that instrument before the matching cohort passed. SwiftUI `accessibilityIdentifier` propagation remains **UNKNOWN**; the successful button route does not prove the identifier mechanism. The captures do not certify owner-route behavior or VoiceOver focus.

The empty-reasoning copy changed only after an actual semantic RED. Normalized details contain no encryption-provenance flag, so absent text cannot justify a stored-encrypted claim. Both clients now use **Reasoning text unavailable**, retaining the record count and keeping empty-only groups free of dead disclosures. Historical fixture IDs containing `encrypted` are preserved identities, not provenance evidence. Earlier failures and their raw logs remain recorded; corrected controls do not erase them.

Sources are `web/src/format/chatActivity*`, `web/src/components/ChatMessageBubble*`, `web/src/state/chatReducer*`, `ios/Sources/MobileTranscript.swift`, `ios/Sources/ChatView.swift`, `ios/Sources/MobileActivityFixture.swift`, and their existing tests. The additive corpus checks preserve main text/IDs and exact projected detail text; they do not substitute for mounted visibility.

The phone closure instrument's R1 remains **INSTRUMENT_INVALID**. It assumed a delivered SIGTERM must produce a nonzero/signal Chrome exit; Chrome handled TERM and returned 0. Its immediate group-presence result and later absence remain separate facts. R2 criteria were written before a new control: healthy presentation followed by a recorded request to its exact own child must produce Node 1/FAIL regardless of Chrome's exit status. That negative discriminated; the unchanged positive passed. No OS exit status was inferred from a signal request.

## Exact declaration scope

`internal/providerparity/transcript_clients.go` is a source-only sidecar. The table below records four independently scoped Codex projection test harnesses as **fixture declared** for the current 16-case count/omission contract; Windows is managed-only. These finite synthetic proofs do not promote other agents or clients by association. These declarations do not certify owner data, live provider behavior, encryption or provenance. All 42 cells retain `RuntimeVerified = false`.

D = fixture declared; U = unknown; N/A = no current detail-step renderer.

| Agent | macOS | iOS | Web | Windows preview | Android | Sessions CLI | TUI |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Claude | U | U | U | U | N/A | N/A | N/A |
| Codex | D | D | D | D | N/A | N/A | N/A |
| Gemini | U | U | U | U | N/A | N/A | N/A |
| Local | U | U | U | U | N/A | N/A | N/A |
| Antigravity | U | U | U | U | N/A | N/A | N/A |
| Grok | U | U | U | U | N/A | N/A | N/A |

Windows **D** records portable managed projection evidence only: **46 tests**, including the unchanged shared 16-case corpus, run under .NET 10 on macOS. The WinUI view is source-wired to that projection but was not compiled or mounted by this driver. Windows .NET 9 ARM64/x64 build, UI, interaction, Credential Locker, live stream adapter and provider canaries remain **UNVERIFIED**. Earlier Windows native acceptance belongs to its earlier unit, not this grouping increment.

N/A describes the existing text/status surface, not general agent support. Unknown clients/agents cannot borrow the Mac declaration. Gemini ACP is a transport distinction, not a seventh agent; Antigravity/Grok membership establishes no live canary.

The scoped order is Codex first, then separate Claude, Windows preview, Gemini/local, and Antigravity/Grok increments. Each needs its own source/event mapping and opposed controls; no client or agent advances by association. The bounded expanded-16 matching/capture proofs are recorded above; normal precommit, final source binding, full qualification, independent review and delivery remain open. This note grants no completion or shipping claim.
