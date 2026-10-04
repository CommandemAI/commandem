---
mission_id: m-5afd29d2
---

# Mission 486: prospective durable-feedback validation v3

## Trigger and convicted mechanism

The v2 provider sample's SymPy cell inspected its mutation and executed the
intended test. Its resumed turn then received `Unknown process id` instead of
the eventual failure feedback. Host bridge output is not proof of delivery.
That cell fails the preregistered delivery criterion and remains unchanged.

The research bridge currently makes feedback depend on a waiting shell and
deletes completed output after consumption. Native tool process handles do
not survive the autopilot's separate provider turns. The prospective change
retains bounded per-request output and exit codes, publishes completion
atomically, and provides `.in_env/result <id>` and `--latest`. Unknown/pending
is exit 125, distinct from a test failure. No production chat path changes.

## Criteria written before the new sample

One prospective SymPy 15875 cell, one worker, one attempt, at most four provider
turns, 1,200 seconds, configured USD ceiling 3. Original model/requested effort,
mutation, immutable image and full named test command stay the same. Instructions
explicitly require the durable reader; this is a disclosed repair experiment,
not a replacement observation or a comparable performance measurement. No
full batch, account switching or quota-refusal relaunch is authorized.

| Criterion | PASS evidence | Broken-design result |
| --- | --- | --- |
| C1 instrument discrimination | Existing v2 offline controls 26/26; original normal bad/gold and mutation gold/test-edit controls discriminate in all three families; xarray source-oracle bypass fails reset and passes kept | A control loses the expected distinction |
| C2 durable feedback boundary | Real shell/channel test recovers exact failure and success after caller termination and after ordinary consumption; unknown/pending 125; invalid IDs refused | Output disappears, stale completion masquerades as pending result, or codes are conflated |
| C3 treatment delivery | Archived provider tool output contains actual SymPy mutation; bridge proves full named command executed its target | Missing access or target execution |
| C4 repaired feedback delivery | Archived provider calls `.in_env/result`; its actual tool output contains the intended test's failure feedback, consistent with bridge evidence | Only host-side completion, or lost/absent target feedback |
| C5 provenance and independent grade | Archived model matches request, input/source/image hashes bound; reset and kept statuses parsed without ERROR/infrastructure substitution | Missing/mismatched model or invalid scoring |

C2 must pass before the provider call. C1 reuses the frozen unchanged scorer
and control evidence; only the bridge and delivery instruction change. Freeze
criteria, source files, plan, sample and driver hashes in a new private root
before execution. A failed criterion means NO-GO. Keep v1, v2 and v3 evidence
separate; no model-rate conclusion follows from any of these samples.
