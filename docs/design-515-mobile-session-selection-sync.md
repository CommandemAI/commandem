---
mission_id: m-6f44ff47
---
# Phase 515 — Mobile session selection sync

## Trigger and evidence

Opening an existing mobile session constructs its route with `model` and
`effort` both set to `default`. The revisioned `/api/session` response carries
messages and provider identity, but no selection metadata, so neither the
initial load nor a later desktop-authored turn can correct those controls.

Claude persists the effective model on assistant events and effort beside the
turn. Codex persists both on `turn_context` and thread-settings events. Current
Commandem sessions contain these fields, including model changes within one
session.

## Change

- Extract the latest non-empty effective model and effort while the bounded
  Claude or Codex transcript is already being parsed.
- Add optional `model` and `effort` fields to the existing revisioned session
  snapshot. Older servers and providers without this metadata remain valid.
- Apply the values after an initial load and after a changed ETag. Map Claude's
  versioned model IDs onto its supported `sonnet`, `opus`, and `haiku` picker
  aliases. Never replace a phone selection when the server returns 304.

## Acceptance

Fixtures prove latest-value extraction, additive wire decoding, alias
normalization, and conditional-refresh behavior. Full Go and iOS suites pass,
then the signed build is installed on the paired iPhone. A live authenticated
probe must report the current Codex session's actual model and effort without
printing transcript content.
