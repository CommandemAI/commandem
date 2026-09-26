---
mission_id: m-8add7644
---
# Mission 580 — Release-safe snapshot fixtures

Status: implemented and verified 2026-09-26

## Trigger and evidence

The canonical debug suite compiled and rendered every expected snapshot, but
`./menubar/build.sh release` failed in `Snapshot.swift`: the snapshot renderer
called `ChatProviderModels.installLocalCatalogFixture`, while that fixture seam
was removed from optimized builds by `#if DEBUG`. Snapshot mode is a supported
runtime path in both debug and release builds, so the compile configurations
disagreed about a call that remains in production source.

## Change

Keep the narrow in-memory fixture setter available in every build
configuration. It changes only process-local model catalog state and is called
only by the explicit snapshot renderer. It performs no network, filesystem, or
credential work.

## Verification

1. The focused snapshot test still renders its expected PNG corpus.
2. The canonical optimized app build compiles, wraps, and signs the bundle.
3. The release build no longer relies on a debug-only declaration.

## Claim boundary

This repairs the configuration mismatch at the convicted call site. It does
not make every debug test helper part of the release binary and does not claim
to resolve unrelated compiler warnings.
