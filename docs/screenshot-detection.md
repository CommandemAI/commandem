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
For a file saved to the configured folder with a matching name the folder poll
normally sees it first. A capture elsewhere, or renamed, can only come from
Spotlight.

The folder source still matches by name, so a non-capture file named
"screenshot" in the configured folder can match. Only Spotlight-only mode is
free of that.

### When Spotlight cannot answer

- **Empty is not "none".** `mdfind` exits 0 with no output when indexing is off
  or a folder is excluded. After an empty result the tool runs `mdutil -s` on the
  volume and says what it found: indexing off, or on (a folder may still be
  excluded), or unknown. In Spotlight-only mode an empty list is reported as
  unknown (`result_unknown` in `--json`), never "none found". `mdutil` cannot see
  per-folder exclusions, so "indexing enabled" is not proof a folder is indexed.
- **Failures are told apart.** `spotlight_error_kind` is one of `missing`
  (no `mdfind`), `timeout`, `canceled`, `failed` or `unsupported` (not macOS).
  Only `missing` and `unsupported` are permanent. After a timeout or other
  failure the watcher says it will keep retrying and prints "Spotlight
  recovered." when a query succeeds again; the folder keeps working throughout.

Settings and the `screenshot_sources` preference are re-read every 15s while
watching, so changing the folder through the Cmd-Shift-5 Options menu, or
setting the preference to `off` (the watch then stops, including Spotlight),
applies without a restart.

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
`spotlight_available`, `spotlight_error`, `spotlight_error_kind` (when it failed), `spotlight_indexing` and `spotlight_note` (when it returned nothing), `result_unknown`, and `off` (when detection is off).

## Preferences

`commandem prefs screenshot_sources folder+spotlight|folder|spotlight|off`
(`settings.toml` key `screenshot_sources`, shown in `prefs --json`). Default
`folder+spotlight`.

- `off` disables detection. `screenshots --watch` prints which preference to
  change and exits 0 without reading settings, spawning `mdfind` or posting a
  notification. A running watch notices within 15s and stops. A plain
  `screenshots` prints that detection is off and reads nothing (no `defaults`,
  no folder, no Spotlight); `--json` returns an empty list with
  `sources.off = true`. `screenshots --folder` lists the configured folder once
  anyway, never using Spotlight.
- Nothing starts the watcher automatically: no app code, launchd job or daemon
  runs it, and `--analyze` exists only inside `--watch`. So `off` holds
  everywhere.
- A hand-edited invalid value degrades to the default on read, but the next
  preference save that includes it is rejected with an error until it is fixed.
- There is no extra-folders preference; Spotlight covers other folders. A native
  Settings row is a follow-up.

## Latency (2026-11-04, this Mac, macOS 27)

Measured:
- Spotlight attribute exists and is populated: `mdls` on a real screenshot shows
  `kMDItemIsScreenCapture = 1`, `kMDItemScreenCaptureType = "selection"`;
  `mdfind 'kMDItemIsScreenCapture == 1'` returned 2056 PNGs, including renamed
  files in other folders (all PNG).
- A plain synthetic PNG in a temp folder was visible to `mdfind` by file name in
  0.03s after creation.

Negative result: a synthetic file given a copy of the real
`com.apple.metadata:kMDItemIsScreenCapture` xattr was NOT tagged as a screen
capture within 60s (and not within 15s on a second try, with the xattr written
before the image bytes). Whether Spotlight needs real image content, a creator
signature or something else is unknown. A synthetic file therefore shows that
Spotlight indexes new files quickly and says nothing about how fast it tags a
real capture.

Real capture-to-index time is UNMEASURED. An attempt with
`/usr/sbin/screencapture -x` to a temp folder failed from the agent session
("could not create image from display": no display or Screen Recording grant
for that process), so no real capture was timed. Even where it works, a CLI
capture does not exercise the Cmd-Shift-3 path or the floating thumbnail.

Inferred, not measured:
- Folder path: worst case about `--interval` (3s) after the file appears, since
  it is a poll, not an event.
- Spotlight path: up to its 5s poll plus the index delay for a real capture.

To measure it yourself, start this and then press Cmd-Shift-3 (it prints
seconds from start until Spotlight sees a capture; this includes your keypress
delay and any thumbnail delay):

    s=$(date +%s); until mdfind 'kMDItemIsScreenCapture == 1 && kMDItemFSContentChangeDate >= $time.now(-60)' | grep -q .; do sleep 0.2; done; echo "$(( $(date +%s) - s ))s"
