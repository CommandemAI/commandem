# Screenshot detection

`commandem screenshots` lists recent screenshots, and `--watch` notices new ones
(notification plus the ready `commandem analyze` command; `--analyze` is the
only thing that spends quota, unchanged).

## Two detectors, one announcement

1. **Folder (fast path).** The save folder is read from
   `defaults read com.apple.screencapture`: `location-screenshot` first, then
   `location`, then `~/Desktop`. The folder is polled every `--interval`
   (default 3s). A file counts by name (the configured prefix, or "Screenshot" /
   "Screen Shot") and image extension. This path never waits on Spotlight.
2. **Spotlight (backstop).** `mdfind 'kMDItemIsScreenCapture == 1 && ...'`
   finds captures in any folder under any name, and does not match a file that
   is merely named "screenshot". It runs in its own goroutine every 5s (or the
   interval, if longer) with a 6s timeout, so a slow query cannot delay the
   folder path. The child is killed with the watcher; no process is left behind.

Both feed one announcer keyed by the symlink-resolved path. Whichever sees a
file first announces it; the other stays silent. Only files modified after the
watcher started count, so a backlog or an old file moved in is not announced.
If `mdfind` is missing, fails, or Spotlight is off or excludes a folder, the
watcher says so once on stderr and carries on with the folder. Non-macOS builds
treat Spotlight as unavailable.

Settings are re-read every 15s while watching, so changing the folder through
the Cmd-Shift-5 Options menu applies without a restart.

## `target-screenshot`

If `target-screenshot` is anything other than `file` (clipboard, mail, messages,
preview), new captures leave no file. `screenshots` prints a note and `--json`
carries `sources.target`, `sources.target_is_file` and `sources.warning`.

## What cannot be seen

Clipboard captures, and destinations such as Mail, Messages or Preview, never
become a file, so neither detector can see them. Screen recordings are not
screenshots and are not watched.

## Floating thumbnail delay

With the floating thumbnail on (the macOS default), macOS writes the file only
after the thumbnail is dismissed or times out (about 5 seconds), so detection
cannot be earlier than that. To remove the delay: Cmd-Shift-5, Options, untick
"Show Floating Thumbnail" (or `defaults write com.apple.screencapture
show-thumbnail -bool false`).

## `--json`

Existing `location` and `screenshots` keys are unchanged. Additive: each shot
has `source` (`folder`, `spotlight` or `folder+spotlight`), and a top-level
`sources` object: `mode`, `location_key`, `target`, `target_is_file`, `warning`,
`spotlight_available`, `spotlight_error`.

## Preferences

`commandem prefs screenshot_sources folder+spotlight|folder|spotlight|off`
(`settings.toml` key `screenshot_sources`, shown in `prefs --json`). Default
`folder+spotlight`. `off` disables detection: `screenshots --watch` prints which preference to change and exits 0 without reading settings, spawning `mdfind` or posting a notification. A plain `screenshots` says detection is off and still lists the configured folder (a one-time list, not a watcher). Nothing starts the watcher automatically (no app code, launchd job or daemon runs it; `--analyze` exists only inside `--watch`), so `off` holds everywhere. An invalid hand-edited value degrades to the default. There
is no extra-folders preference; Spotlight covers other folders. A native
Settings row is a follow-up.

## Latency (2026-11-04, this Mac, macOS 27)

Measured:
- Spotlight attribute exists and is populated: `mdls` on a real screenshot shows
  `kMDItemIsScreenCapture = 1`, `kMDItemScreenCaptureType = "selection"`;
  `mdfind 'kMDItemIsScreenCapture == 1'` returned 2056 PNGs, including
  renamed files in other folders (none non-PNG).
- A plain synthetic PNG in a temp folder was visible to `mdfind` by file name in
  0.03s after creation.
- A synthetic file given a copy of the real `kMDItemIsScreenCapture` xattr was
  NOT indexed as a screen capture within 60s (and not within 15s on a second
  try). So a synthetic file shows Spotlight indexes new files fast, but says
  nothing about how fast it tags a real capture.

Inferred, not measured:
- Folder path: worst case about `--interval` (3s) after the file appears, since
  it is a poll, not an event. Typical half of that.
- Spotlight path: up to its 5s poll plus the index delay for a real capture,
  which is unmeasured. The folder normally wins for the configured folder.

Real capture-to-index time needs a real screenshot. To measure it, start this
and then press Cmd-Shift-3 (it prints seconds from start until Spotlight sees
the capture):

    s=$(date +%s); until mdfind 'kMDItemIsScreenCapture == 1 && kMDItemFSContentChangeDate >= $time.now(-60)' | grep -q .; do sleep 0.2; done; echo "$(( $(date +%s) - s ))s (includes your keypress delay)"

Note it also includes any thumbnail delay.
