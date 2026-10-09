# Mission 711 isolated native URL routing criteria

Written before implementation or native launch. The accepted registry eleven
tests are not rerun to substitute for external delivery. This sample measures
the real SwiftUI scene and native URL callback with inert fixture content.

## Isolation requirements (all must hold or STOP)

- A DEBUG-only explicit request validates a unique private bundle identifier,
  nonce and private evidence/support directory before normal application
  initialization. Malformed requests exit before normal lifecycle/services.
- The private bundle declares no URL schemes, documents or exported types.
  There is no signing, TCC, Accessibility, Screen Recording, enrollment,
  `lsregister`, owner-app URL, install, restart or provider operation.
- `COMMANDEM_HOME` and `COMMANDEM_SUPPORT_DIR` refer to the same private support
  directory; `COMMANDEM_SOAK=1` remains the central provider/singleton backup.
- The probe skips app initialization services, global hotkeys, notifications,
  ordinary soak/snapshots and launch/quit Terminal cleanup. Its content is an
  inert marker instead of project panes. Only fixture defaults/state may be
  written. The installed owner bundle and running owner's PID/birth remain
  unchanged. The default handler for `commandem` remains unchanged.
- Every process belongs to the private fixture or bounded runner commands.
  Termination and cleanup target only the exact fixture PID and known birth.
  Artifact preservation, child exit and resource release are distinct checks.

## Treatment and controls

0. Fail-closed isolation control: launch the reserved-ID private bundle with
   all probe/support/SOAK environment bindings absent. It must exit naturally78
   with the explicit private-identity refusal, produce no probe receipt and
   preserve owner process/bundle/default handler. A rapid natural exit before
   the first `ps` observation is not a missing-process failure. No URL is sent
   during this control.
1. Positive: launch the private fixture with the current production scene
   claim. Require exactly one registered native main window, then deliver two
   distinct nonce-bound `commandem://open/...` URLs through
   `/usr/bin/open -g -a <exact private fixture.app> <URL>`. Each real production
   `.onOpenURL` callback must log the exact token, model navigation state,
   native window number/registry census/frame/content identity. After each
   callback exactly the original one window remains. Runner exit0 alone does
   not qualify delivery.
2. Complementary opposite: the fixture invokes the genuine SwiftUI
   `openWindow(id: CommandemApp.windowID)` action. Exactly two distinct native
   registered main-window identities must appear. A census that never changes
   is invalid, not proof of reuse.
3. Negative: build the exact same pipeline with only the existing
   `.handlesExternalEvents(preferring: ["*"], allowing: ["*"])` removed.
   Actual URL delivery must create a second native window. If not, the
   proposed duplicate-window mechanism is not discriminated on this platform;
   retain the result and do not claim native acceptance.
4. Restore the exact source after the temporary negative. Preserve source,
   fixture logs, process outcomes and control verdicts. No automatic retry
   after a missing callback, unexpected schema, count, process or isolation
   failure.

## Bounds and claim limits

The runner builds no software itself. Each fixture launch/callback/opposite
phase has a 15-second observation bound, commands a 10-second bound, and the
fixture self-terminates after 75 seconds as a safety net. Only small local
positive/negative samples are allowed; no cloud quota or large study.

This qualifies native URL/scene routing and fixture-window reuse only. It does
not claim Dock/Shortcuts activation, owner preferences/project-pane state,
physical clicks, global hit testing, screenshots, or complete Mission711
acceptance. Non-native tests or source syntax alone cannot satisfy the above.

## Private-directory guard correction control

The first positive attempt stopped before validated bootstrap or URL delivery:
the real mode0700 directories were rejected because Foundation resolves the
`/private/tmp` spelling to `/tmp`, even though `/tmp` is the system symlink.
The retained sample is an instrument refusal, not a window-routing result.

Before another native sample, the exact replacement predicate must be run on
an existing ordinary mode0700 `/private/tmp` directory and its support child.
Both must pass. The same predicate on their `/tmp` alias must refuse, and a
mode0755 directory must refuse. POSIX `realpath` must equal the original exact
absolute spelling; directory type and mode checks remain unchanged. A failed
control stops the native sample. The new runner must retain an early natural
child exit code; no original failed receipt is rewritten.

## Actual bounded verdicts

- **Isolation control PASS:** `commandem-window-reuse-xclj6qv8` under
  `/private/tmp` exited naturally78 with the explicit isolation refusal and no
  probe events. Actual outer exit0; no cleanup; owner process, installed bundle
  and default `commandem` handler remained unchanged.
- **Initial positive INVALID, retained:** `commandem-window-reuse-nahsryp6`
  stopped before URL delivery with the private-directory guard refusal. Its
  result lacks a native exit field; none is retrospectively invented. Actual
  outer exit1, no events, no cleanup and all owner preservation checks passed.
  Foundation's actual resolved spelling was `/tmp/...` for both real0700
  `/private/tmp/...` directories. The exact replacement helper's focused test
  passed the private directory/support pair, refused both system aliases and
  refused0755: one test, zero failures (`m711-private-directory-control-1.log`,
  SHA256 `bac04832c76a2d1d8dd186a0e6c8729587d9b30b6f532a69e5d9f6c925743d9b`).
- **Repeated native URL PASS:** `commandem-window-reuse-qqhua49s` delivered
  two actual production callbacks and exact navigation tokens. Window180674
  retained its frame, content identity and persistent marker after each.
  Native exit0 and actual outer exit0, with no cleanup. Result SHA256
  `fa1ab1970c1f75de5ff201d8037e3620e84fbf8d658ca0c96c4e1534cfd78e59`;
  events SHA256
  `01f676c423dc6eb4d40f0b8e2adfb1bfc50be0889e07f63e0d65ee5aae547014`.
- **Explicit New Window opposite PASS:** the same positive run's genuine
  SwiftUI action added window180676 while retaining180674. This discriminates
  real creation from a permanently-one census.
- **Missing-claim negative PASS:** `commandem-window-reuse-i9vv_h0d` used
  the same probe and runner with only the scene claim line omitted. The first
  actual URL callback/navigation created180682 beside unchanged180680. Native
  exit0 and actual outer exit0, no cleanup. Result SHA256
  `42e48e17635cd5dfc86f2b36873839c01f7929679a61eefd47bdcdd116d468c6`;
  events SHA256
  `d550bcde0d71afa5a008ab303b64423d18869cbe6a87a11da402ee3813046c6d`.
- **Restoration and bounded release PASS:** the temporary App source
  `d88c2687...` restored exactly to pre-omission SHA256
  `3d7390d64f0c5ddb14963b246b19132265b319e804daed33aad266415dbad84b`,
  then the restored debug executable rebuilt successfully. Both eligible runs
  retained empty exact-fixture process census and unchanged owner
  process/bundle/handler after closure. These are bounded runner observations,
  not a whole-machine lifetime certificate.

Each root preserves every artifact it produced; qualified URL roots additionally
include sender receipts and event streams. Shell logs are the matching
`m711-native-url-*.log` files under `/private/tmp`. The sender warning that
`--env` cannot modify an already-running process is retained; the directly
launched fixture already had the validated environment and actual same-PID
callbacks delivered. The guard, refusal, positive and negative artifacts are
not rerun or rewritten.

This establishes one macOS Debug inert-scene URL/creation contrast. Stored
`@State` and `@AppStorage` initialization/defaults reads precede `App.init`;
the guard suppresses ordinary bootstrap/global effects, not every field read.
No multi-window callback receiver, owner project-pane preservation, native
Dock/Shortcuts behavior or complete original Mission711 task is certified.

## Mandatory-gate screenshot-oracle correction: criteria before controls

The first normal commit gate stopped without committing: 2656 Swift tests,
31 skips and four assertions in the existing activity-spacing case. Its
retained `rotating-0.png` is 518×259. Source-equivalent CoreGraphics decoding
finds the real word at columns37…83 and clock93…146, plus a faint captured
window edge at517. The old oracle selects the last two components, falsely
reporting a300-point gap; the actual word-clock gap is7.297 points. This
convicts the screenshot reader, not the production indicator layout.

Before another full gate, correct only that test's reader and require:

- The authentic saved capture and synthetic healthy word/clock with either
  endpoint-only or continuous faint capture edge retain the true geometry.
- Ignore only a single final-column component of intensity8…15 touching a
  crop boundary. Bright, non-boundary and interior artifacts remain unknown;
  require exactly two remaining text components, never select arbitrary last
  components. Unknown shapes must fail closed.
- Wide gaps, merged/missing clocks, a clipped clock versus the complete
  reference and a clock outside the narrow-pane bound remain rejected by the
  original gap6…11, right≤182 and full-clock-width checks. No tolerance,
  production UI, rotation, host-constraint or deadline changes.
- Run the focused reader controls and actual mounted screenshot case first.
  Only their success permits a new ordinary full commit gate. Preserve the
  initial gate log `/private/tmp/m711-native-url-commit-1.log` and original PNG.

These controls qualify the narrowly measured capture-edge classifier, not
every future WindowServer artifact. An unfamiliar artifact still blocks the
gate; the native scene qualification above is not reclassified or replayed.

Actual focused verdict: four tests PASS, zero failures/skips, natural exit0.
The archived three rows each retain word37…83/clock93…146 and gap7.297;
synthetic healthy/negative controls and the unchanged mounted UI case passed.
Log SHA256 `5bcf034397f97f4ffc7c4043c3c40af3942b435a8d9ab4343d452f7ce1a375fd`.
The original failed screenshot and gate log remain unchanged. This verdict
permits a new normal full gate; it does not stand in for that gate.

Final review found a missing `x>0` bound before reading the preceding column
on a degenerate one-pixel capture. That static negative was corrected without
changing any measured classifier/tolerance, with a one-pixel refusal control.
The final focused source run again passed all four tests, no skips/failures,
natural0; authentic three-row measurements remained identical. Its log is
`/private/tmp/m711-spacing-oracle-controls-2.log`, SHA256
`04afaa47758027cbdc7ea889fb07216c23754d084294e8e80129a6e867c85706`.
