---
mission_id: m-9a41596e
---

# Check carried context before Claude input delivery

The exact one-turn native privacy review investigation (`t-ab45a914`) found
a separate policy coverage gap, tracked as prerequisite `t-acdf6aad`.
On baseline `3b795b04`, ordinary `Chat`
restored a synthetic persisted ledger with `NoSeed=false` and sent its
restricted context plus a clean user message to an owned fake Claude
receiver. The shared privacy gate refused those identical combined bytes
when checked directly. A clean ledger reached the receiver with the exact
expected digest. No real provider or private corpus was used.

The stdin classifier checked only the user's text, then consumed and
prepended context from its reseed holder. Persisted resume ledgers,
oversize continuation summaries and compaction context all share that
holder. Three prepared-context receiving controls reproduced the gap;
replacing context after a direct-user refusal also changed the delivered
digest without review. These controls exercised the production classifier,
gate, encoder and sender, with synthetic context supplied at the holder
handoff. The ordinary full `Chat` resume case separately qualified actual
startup, ownership, restoration and sending without that instrument seam.

## Scope and criteria

Check the composed carried context plus user text before consuming the
holder or materializing attachments. A refusal must keep the context
byte-for-byte and preserve the request's existing refusal identity. A
successful check consumes exactly the checked context once. A concurrent
setter must not replace the context between checking and consumption,
and refusal must not restore an old snapshot over a newer replacement.
Nil, disabled and empty holders must still check the user text.

`takeAfterCheck` holds the existing holder mutex through the deterministic
local gate and consumption. Its callback must not reenter the holder.
The gate performs local policy/scanning/receipt work; no provider call or
holder callback is involved. The classifier keeps the admitted context
separate from display text and composes the exact checked text for the
provider. Shared privacy policy, hard blocks, unattended behavior and
process acknowledgement options are unchanged.

Matching qualification uses the frozen receiving oracles for three context
forms and actual ordinary resumed `Chat`. Clean writes must carry the
exact expected digest; restricted context must receive zero writes with a
correlated gate refusal and remain pending. Retained tests also check a
valid synthetic attachment creates no file on refusal, clean carry is
injected once, and a barrier-held gate blocks a competing setter without
losing its replacement. Actual `Chat` NoSeed and Incognito opposites must
exclude the saved ledger while still gating direct user text.

## Qualification and limits

The focused candidate run passed all 28 reported test nodes, with no
failures or skips. The exact corrected context oracle changed all four
failing leaves to pass: three restricted context forms and the changed
context retry now receive zero writes and retain their context. The
ordinary full `Chat` restricted-ledger case changed from one exact
effective-payload write to zero writes with a correlated privacy refusal;
its clean opposite still receives one exact effective-payload write.
All four NoSeed/Incognito receipts match the preserved original-source
overlay controls. Retained receiver, attachment, one-time injection,
nil/disabled/empty and barrier-ordering tests passed. Production and
instrument hashes stayed fixed during each run.

The complete affected agents package then passed 816 test nodes with six
existing live/provider probe skips. Complete privacy gate and receipt
packages passed 32 nodes. Focused race qualification of the receiving,
holder ordering, resume/continuation, compaction and Incognito paths passed
21 nodes without failures or skips. These ran with an allowlisted offline
environment, private home/support and a fresh bounded temporary root.
All 4,863 frozen input files stayed unchanged. Normal hooks and coordinator
integration gates are recorded separately from this source qualification.

Baseline observations and corrected matching results are retained under
the private `codex-one-turn-privacy-20261017` evidence root. The original
context instrument required a successful leaked write before failing;
its receiver observations are retained, but its unconditional failure
oracle is not used for qualification. The corrected frozen oracle can
accept a real refusal with zero writes and retained context.

This narrow safety prerequisite does not implement native review or
acknowledgement delivery. The parent task remains open for original
payload binding, startup admission before hello, queued/active requests,
generation/account changes and one-use permission lifetimes. This change
also makes no stronger claim about cancellation after gate admission or
between admission and an SDK write. Normal commit and broader checks
follow focused sample review; no installed-app claim is made.
