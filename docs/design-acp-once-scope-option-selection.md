---
mission_id: m-b4e341f6
---

# Keep a one-time ACP decision within one-time protocol choices

This unit constrains client protocol option selection. Offline acceptance and
release delivery are separate from native-provider qualification.

The trigger was the Kiro/Muse adapter assessment's unqualified persistent-option path. Commandem documents an empty approval `Scope` as one-time (`decisionLine` in `internal/agents/chat.go`). The ordinary desktop Allow callback emits no scope. ACP peers independently offer opaque option IDs labeled with kinds such as `allow_once` and `allow_always`.

The existing human-decision branch first selected `allow_once`, falling back to `allow_always`, and only afterward inspected the decision's scope. A peer offering only a persistent allow plus reject could therefore receive the persistent option ID for an empty-scope human Allow. That is an observable client-protocol scope mismatch, without needing to infer how any installed vendor implements persistence.

The retained R3 controlled-peer baseline used actual initialize/session/prompt, a real presented card and correlated callback, peer-side reply capture, terminal result, direct context state and joined child cleanup. On unchanged engine source it produced the named `ACP_ONCE_DECISION_SELECTED_PERSISTENT_OPTION` assertion in exactly the empty-scope persistent-only arm. Four actual-peer opposites passed: ordinary once preferred over persistent, explicit deny, cancellation without a reject option, and an explicit session-scope precise owned-file grant. The independent pure observer control also passed. These are local synthetic protocol observations; the complete raw sample, source freeze and independent grade remain under orchestration evidence `codex-new-agent-support-20261028/acp-choice-review/r3/overlay-sample/` and its review receipt. Those originals remain unchanged.

## Narrow change

The human Allow branch now seeks `allow_once` first. It consults `allow_always` only if no once option exists AND the human decision supplied a nonempty scope. An empty-scope decision with no once option follows the existing unsupported-allow denial path, replying with the available reject option or cancellation; it never chooses the persistent allow ID.

A nonempty scope is not sufficient authorization on its own. The existing precise-action check, restricted-action handling, explicit policy denial, and `policy.AddGrant` success all still run before an approval can be sent. The explicit-session regression uses one precise edit path under a fresh owned project directory; its private grant document must contain exactly one session grant with the expected project, conversation, provider and `file.write` action. Its synthetic target remains absent because no file tool is executed. This preserves the existing client protocol branch; it does not prove that a vendor's persistent option has the same lifetime as Commandem's session scope.

Reject-option preference, timeout/cancellation, unattended behavior, mode gates, hook paths and the automatic existing-grant/guarded path are unchanged. In particular, this fix is not evidence that every automatic ACP decision has been audited or that a standing shared grant and native persistent authority are equivalent. Those paths need separately scoped evidence if migrated later.

## Acceptance and limits

The same seven test nodes passed against the candidate, including all five actual peer arms and the independent observer control. The previously failing empty-scope assertion became GREEN while the four actual-peer opposites stayed GREEN. The same 86 affected ACP test nodes then passed normally and with the race detector. Read, decode, shape, private-store, context and join failures remain instrument failures rather than a permission verdict.

A root evidence parser initially tried to decode a long observation from one incomplete Go output chunk. That refusal and an affected normal run started before the parser grade completed are retained in the private evidence. Per-test output reassembly and independent grading verified the original observations without rerunning them. The race gate began after the independent matching grade.

The regression code re-enters the owned Go test executable with explicit private HOME/support/TMP/XDG paths and an empty child PATH; it invokes no vendor, help/version/auth/model turn, provider registration or live canary. Empty-scope and denial arms must leave private grants empty. The explicit-scope arm may write only the fresh private Commandem grant record. Its live desktop card routing is source-traced rather than UI-mounted. No native Kiro/Muse compatibility, real-provider persistence, actual UI-created grant, sandbox, OS process containment or egress is certified.

Roadmap: one scoped follow-up under Mission `m-b4e341f6`, with the observed client scope mismatch and preserved controls as the causal record. The larger agent qualification and native canary tasks remain open.
