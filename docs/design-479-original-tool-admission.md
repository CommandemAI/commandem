---
mission_id: m-29777014
---
# Preserve the historical tools while admitting a frozen additive server schema

Owner 2026-10-16: “Repair and retry within $6 (Recommended)”. This separately
amends the [sole preregistration](design-479-api-local-validation-preregistration.md)
after the [zero-spend admission stop](data-vakra-api-local-admission-20261016.md).
The old attempt/diagnostic are retained; one new controller attempt is authorized
after qualification, under the original aggregate USD6, not a fresh budget.

The strict source refused newly registered getters after selecting a dataset.
An inference-free inventory using the exact old `433d2963` modules observed:

| Domain | Before / after | Original definitions and relative order | Exact additions |
|---|---:|---|---|
| address | 9 / 9 | unchanged | none |
| airline | 9 / 9 | unchanged | none |
| authors | 26 / 35 | unchanged | get_Ids, get_Titles, get_Years, get_ConferenceIds, get_JournalIds, get_Keywords, get_ShortNames, get_FullNames, get_HomePages |
| books | 9 / 9 | unchanged | none |
| cars | 26 / 37 | unchanged | get_data_IDs, get_data_mpgs, get_data_cylinderss, get_data_displacements, get_data_horsepowers, get_data_weights, get_data_accelerations, get_data_models, get_data_car_names, get_price_IDs, get_price_prices |

Every full definition is retained privately, not merely these names/counts.
The source-bound router registers getters after its metadata becomes available;
its merge can retain old-universe getters. Therefore no getter-prefix rule or
assumption about selected columns is valid. The new opt-in contract binds the
exact full before/after lists, explicit additions, domain, UUID and immutable
source pins. Missing/changed/reordered originals, duplicates, arbitrary or
changed additions and wrong bindings refuse. The agent still receives exactly
the ordered PRE-switch definitions. Actual serializer membership is separately
checked, full payload hashes retained, and the first inference must match its
capture. Plain/gated pairing remains unchanged. Unamended sessions stay strict.

Old body refusals were injected into nested SDK context managers, which wrapped
them during teardown; generic wrappers then obscured the original cause. The
protocol now owns propagation: exit the transport normally, then propagate the
body refusal. A real teardown exception still refuses closure, is recorded
separately and is never automatically closed again. Receipts preserve bounded,
allowlisted codes, never arbitrary exception text. A child's absence alone does
not establish context closure. The old authors/cars inventory contexts remain
unqualified even though all five captured children naturally exited0/absent.

Criteria were written before controls in the prereg amendment and private
CRITERIA.md. Old-source fake controls produced two intended schema/cleanup
assertion failures; separate observer controls produced five intended failures.
The actual old-source inventory reproduced both additive refusals, with zero
inference. A prepared-pack duplicate-key discriminator also reached the runtime
on old parsing; bounded duplicate-refusing parsing repairs that ambiguity.
An initial miswired version of that test refused on invalid credential JSON,
so it was not a valid RED; its receipt is retained separately.

Full old-source inventory:72.304s, controller78/reaped, five full contract drafts,
original databases and archive hashes unchanged. Real receiving qualification on the repaired source passed: authors and cars
each serialized exactly26 original tools, with no extra getters exposed, zero
inference, and both contexts/created children qualified closed (41.868s,
controller0/reaped). Complete final VAKRA discovery355PASS/0SKIP; focused
experiment metadata PASS. No paid call is part of these qualifications. Protocol S1–S7 remain live criteria, not established by a
fake pipeline or these tools-only observations.
