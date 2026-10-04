---
mission_id: m-bf5eb082
---

# Adapter catalog browser

## Trigger, evidence and mechanism

The owner asked for visible product progress while a research run retains the
installed CLI. The existing Collaboration adapters panel renders every provider
as a long sequential card. There is no search, resource/location filter or
selected capability inspection. The contract already contains exact operation,
field and feature declarations, including unsupported reasons; the old cards
show only a resource summary. The gap is presentation, not an absent adapter.

## Change and affordance ledger

Add a read-only browser inside the same panel. Search matches provider identity,
capability names and limits, never Note/Comment bodies or credentials. Resource
filters use declared Note/Comment resources; On this Mac uses the contract's
network flag, never a provider-name heuristic. Counts mean matching catalog
entries, not healthy/configured or release-certified adapters.

Selection is a local link run in one native document, bounded to 80 matches.
One selected adapter's detail is another native document, with operation,
field, feature, support and reason evidence. Existing privacy, watcher health,
Sync Activity and reviewed recovery remain unchanged. No repeated composed
provider cards are added. Lost: simultaneous full-card details for every provider.
Retained: selectable/copyable metadata, explicit credential/network posture,
private-resource status, evidence revision, conformance and current limits.
New: search, resource/location filters, clear filters and exact support reasons.

The detail render budget is 24 KiB plus a short truncation disclosure. Each
field, group and resource output has a separate render bound; catalog decoding
and capability sorting still read the complete metadata. Empty or
missing declarations remain unknown; reference evidence is explicitly not live
provider certification. Test-only records are excluded even if accidentally
passed directly to the browser. Unknown local link targets are handled without
opening external applications or invoking the CLI.

## Verification and remaining scope

Focused tests cover provider/capability/limit search, fixture exclusion, filters
against declared resources/network, missing selection, exact local links,
unsupported and unknown evidence, Unicode bounds and truncation. Native
snapshots cover the panel/browser and unmatched query before shipping.

This is a bounded slice of Mission 615's operator catalog task, not completion
of the full provider setup or certification mission. Binding setup, live
private-resource evidence, physical mobile parity, latency measurements and
provider-wave certification remain separate acceptance work. No provider call,
binding/outbox mutation, background retry, installer or research change is added.

## Verified result (2026-10-04)

Source landed as `25c27c0b`. The final focused gate passed 30 Swift tests with
zero failures, including existing catalog/recovery regressions. The mandatory
full Swift/native snapshot commit gate passed; no Go source changed. Secret,
roadmap and workbench guards passed. The commit hook's install dry-run preserved
the installed application, experiment CLI and helpers.

The manual catalog rendered 198 PNGs successfully. Actual inspection of the
panel, matching browser and unmatched-query fixtures found that a fixed 180-point
inventory wasted 108 points for the current one-provider catalog. A tested
72–180-point row-count clamp now leaves more room for capability evidence.
Corrected captures from the mandatory hook were inspected by both implementer
and integration owner: privacy/recovery controls, selection, operation reasons
and empty state remained legible without clipping. This is geometry evidence,
not a throughput or latency measurement.

Two early compilation checks failed: a local formatting helper was shadowed by
a closure parameter, then a source edit raced the next compile. The shadow was
renamed and sources held stable before the successful focused and full gates.
No live provider certification or private-resource round trip was attempted;
the original eight setup/certification tasks remain open.
