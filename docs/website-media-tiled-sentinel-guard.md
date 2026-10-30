# Bounded fixed-sentinel website-media test guard

The standing website-media canary stopped recognizing a rendered planted sentinel in the dense 1160×730 Table fixture. The unchanged planted test failed in the broader suite and in isolation, so a healthy pass could no longer demonstrate discrimination. Numeric-only diagnostics confirmed that the glyphs reached the bitmap while Vision recognition lost or garbled them. The internal Vision cause remains unknown.

The owner approved a measured fallback after a same-bitmap experiment. With the current accurate/en-US/language-correction-on request, full-frame recognition found the plain sentinel but missed it in the dense fixture. A position-independent 768×512 grid with 400px overlap recognized both and produced no healthy match. Across three images, that experiment used 27 tile requests and 1.810047 seconds of summed request time. These fixed-order observations are not a latency benchmark or recognition proof at every position.

The change is confined to `WebsiteMediaPrivacyCanaryTests.swift`. It tries the existing full-frame request first. If no individual observation contains either fixed sentinel, it tries at most nine crops: x=[0,368,392], y=[0,112,218]. It stops on a hit, for a maximum of ten Vision calls per image. Full-frame observations remain separate. Within one fallback crop, observations may also be joined; a positive joined candidate reaches the existing detector. Text is never joined across crops, frames or images. Unsupported dimensions, crop/recognition errors and admission-limit violations throw rather than reporting a healthy result.

The original helper had no observation or character limits. This unit adds aggregate limits of 4096 raw observations and 1,000,000 normalized characters per image, counting overlap duplicates. Every returned batch is checked before accepting a hit. These admission limits apply after Vision returns; they do not bound Vision's internal memory or raw string allocation. A synthetic positive joined candidate is separately bounded by the same character ceiling.

The original planted/healthy assertion blocks and 800ms capture wait remain unchanged. Verification:

- The current unchanged-source baseline ran exactly three tests: detector and healthy passed; planted failed its existing OCR-exposure assertion, followed by the known `idle -> failed(deinit)` cleanup error. Native exit 1 was natural after 257.661 seconds including build. The external runner exited 0 after preserving that negative; this was an expected semantic RED, not a passing suite.
- The candidate passed all 15 tests with zero failures or skips: the original three, a real plain-marker positive, and request-count, grid, same-tile join, cross-region/image, error and cap controls. Inputs exactly at each cap are accepted; oversized batches containing a marker are still refused. Native and external exits were both 0; 15.824 seconds included the incremental build and selected tests took 4.646 seconds. The original process group was absent afterward.
- Independent source and raw-result reviews passed. Normal commit hooks remain a separate acceptance step. The coordinator accepted focused tests plus ordinary hooks for this test-only unit; an unfiltered Swift rerun is not required. Land-only `COMMANDEM_HOOK_DRYRUN=1` is explicitly authorized to avoid an unnecessary App/CLI replacement; commit and push hooks stay intact.

Two existing gate-list decode warnings remain recorded. The fixture sets its CLI path to nil; a Gate card reads the textual missing-path refusal as JSON. That specific capture path returns before spawning a process. No unrelated source fix is included.

This guard recognizes two fixed synthetic sentinels in one calibrated fixture, view, theme and bitmap size. It is neither a general secret/PII detector nor a runtime scanner of arbitrary published assets. No other OCR consumer changes. Raw OCR text and captured pixels are not exported.

Mission: m-914cd4b5; task t-048933b4. Evidence: `orchestration/evidence/codex-canary-tiled-guard-20261030` and the preceding `codex-mailbox-lock-timing-20261029/canary-tiled-run-r1`.
