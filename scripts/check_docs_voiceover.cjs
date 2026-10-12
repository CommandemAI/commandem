#!/usr/bin/env node
// Live VoiceOver announcement acceptance for the handbook (Mission 637, Task 5
// remainder). `make docs-a11y` / check_docs_findability.cjs already prove the
// DOM and the on-page search BEHAVE correctly in a real browser. It explicitly
// does NOT prove what a real screen reader actually SAYS -- that gap is this
// script.
//
// What is genuinely scriptable, confirmed by driving the real macOS
// Accessibility stack (see docs/design-637-website-documentation-guides.md
// for the dated evidence trail): VoiceOver.app ships a real AppleScript
// dictionary (`sdef /System/Library/CoreServices/VoiceOver.app`). Its
// `last phrase`'s `content` property is literally the text VoiceOver just
// spoke, and `vo cursor`'s `text under cursor` is the text of whatever the VO
// cursor currently sits on. Both are readable with NO human ear involved --
// so a real VoiceOver session CAN be driven and its REAL announcement queue
// CAN be asserted against, not merely the ARIA that implies what a screen
// reader "should" say.
//
// What is NOT used here, and why: the generic Accessibility (AX) permission
// bucket System Events needs for keystroke/UI-element scripting
// (`osascript is not allowed assistive access`, -25211) is a one-time,
// human-only System Settings grant that this script cannot obtain for
// itself -- confirmed by direct probe, not assumed. So navigation here drives
// ONLY VoiceOver's own documented AppleScript verbs (`move`, `select`,
// `perform action`, `last phrase`), which only need Apple Events Automation
// consent for the (caller -> VoiceOver) pair, not the broader AX bucket.
// Text entry into the search field has no AppleScript "type text" verb
// either, so this script sets the field's value and dispatches a real
// `input` event via Safari's `do JavaScript` -- the exact event the page's
// own listener reacts to -- and then reads VoiceOver's REAL spoken response
// to that change. That is a disclosed scope line (character-by-character
// keystroke simulation is out), not a faked result: the thing actually being
// proven -- does VoiceOver announce the live-region update correctly -- is
// still exercised by the real screen reader, for real.
//
// What remains genuinely human and is NOT claimed here: whether the spoken
// result sounds natural (voice, pacing, phrasing) is a perceptual judgment
// no script can make. Cross-reader parity (NVDA/JAWS on Windows) is outside
// what macOS can run at all. Both stay open; see the design doc.
//
// SAFETY, because this is the one check in the suite that drives a real,
// system-wide assistive-technology engine on a live machine rather than a
// disposable headless browser: it is OFF by default. `--run` additionally
// requires COMMANDEM_DOCS_VOICEOVER=1. It mutes system output volume before
// doing anything and restores the original level in a guaranteed cleanup
// path, even on error. It defensively kills VoiceOver's background helper
// processes (ScreenReaderOutput's `scrod`, BrailleTranslationService, the
// VoiceOver Quickstart tutorial window) after quitting the app, because a
// plain `tell application "VoiceOver" to quit` was directly observed to
// leave those running. The FIRST live run on a given macOS account may show
// VoiceOver's one-time Quickstart tutorial window (directly observed during
// development) and/or an Apple Events consent dialog for controlling
// VoiceOver -- both are OS-level, human-only consent gates this script
// cannot and must not try to bypass. `--check` (the default with no flags)
// never launches VoiceOver, never touches audio, and never opens a window;
// it only inspects whether the dictionary this script depends on still
// exists and reports exactly what manual setup (if any) is outstanding.
'use strict';
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const {spawnSync} = require('node:child_process');

const osascript = (script, {timeoutMs = 12000} = {}) => {
  const r = spawnSync('osascript', ['-e', script], {encoding: 'utf8', timeout: timeoutMs, killSignal: 'SIGKILL'});
  if (r.error && r.error.code === 'ETIMEDOUT') return {ok: false, timedOut: true, stdout: '', stderr: 'osascript timed out after ' + timeoutMs + 'ms'};
  if (r.error) return {ok: false, timedOut: false, stdout: '', stderr: String(r.error.message || r.error)};
  return {ok: r.status === 0, timedOut: false, stdout: (r.stdout || '').trim(), stderr: (r.stderr || '').trim()};
};

const psMatches = pattern => {
  const r = spawnSync('ps', ['axo', 'pid,command'], {encoding: 'utf8'});
  return (r.stdout || '').split('\n').filter(line => line.includes(pattern))
    .map(line => +line.trim().split(/\s+/)[0]).filter(pid => Number.isInteger(pid) && pid > 1);
};
const killLingeringVoiceOverHelpers = () => {
  // Confirmed by direct observation (2026-10-12): app-level `quit` leaves
  // these running. Named narrowly (full framework paths) so this can never
  // match an unrelated process.
  const patterns = [
    'VoiceOver Quickstart.app/Contents/MacOS/VoiceOver Quickstart',
    'ScreenReaderOutput.framework/Resources/scrod',
    'BrailleTranslation.framework/Versions/A/XPCServices/BrailleTranslationService.xpc',
  ];
  const killed = [];
  for (const pattern of patterns) for (const pid of psMatches(pattern)) {
    try { process.kill(pid, 'SIGKILL'); killed.push({pattern, pid}); } catch (_) {}
  }
  return killed;
};

const REQUIRED_DICTIONARY_TOKENS = [
  '<property name="last phrase"', '<property name="content"', '<property name="vo cursor"',
  '<property name="text under cursor"', '<command name="move"', '<command name="select"',
  '<command name="perform action"', '<command name="grab screenshot"',
];

function preflight(output) {
  const report = {mode: 'check', platform: os.platform(), checks: []};
  const add = (name, ok, detail) => report.checks.push({name, ok, detail});

  if (os.platform() !== 'darwin') {
    add('platform', false, 'VoiceOver is macOS-only; this check is a no-op elsewhere.');
    report.pass = false;
    return report;
  }
  add('platform', true, 'darwin');

  const voiceOverApp = '/System/Library/CoreServices/VoiceOver.app';
  const appExists = fs.existsSync(voiceOverApp);
  add('voiceover_app_present', appExists, appExists ? voiceOverApp : 'not found at ' + voiceOverApp);

  // Dictionary self-test: this is OUR version of check_docs_findability's
  // "plant a defect first" discipline. The behavioral flow below hard-codes
  // the dictionary's own property/command names as confirmed by `sdef`
  // (docs/design-637-website-documentation-guides.md has the full dump);
  // this assertion is what would go RED if a future macOS VoiceOver release
  // renamed or dropped one of them, instead of the flow silently breaking
  // for an unrelated-looking reason.
  let dictOk = false, dictDetail = 'skipped (VoiceOver.app missing)';
  if (appExists) {
    const sdef = spawnSync('sdef', [voiceOverApp], {encoding: 'utf8'});
    if (sdef.status !== 0) { dictDetail = 'sdef failed: ' + (sdef.stderr || '').trim(); }
    else {
      const xml = sdef.stdout;
      const missing = REQUIRED_DICTIONARY_TOKENS.filter(tok => !xml.includes(tok));
      dictOk = missing.length === 0;
      dictDetail = dictOk ? 'all required VoiceOver AppleScript verbs present' : 'missing: ' + missing.join(', ');
    }
  }
  add('voiceover_dictionary_intact', dictOk, dictDetail);

  const running = psMatches('VoiceOver.app/Contents/MacOS/VoiceOver').length > 0;
  add('voiceover_currently_running', true, running ? 'yes (a live --run will reuse/restart it)' : 'no (a live --run will launch it)');

  // Baseline Apple Events automation (the bucket a live --run actually
  // needs) vs. the broader Accessibility/AX bucket (not needed by this
  // script's flow, only noted here for completeness). Both probes are
  // read-only and were chosen specifically because neither launches
  // VoiceOver, touches audio, or steals keyboard focus.
  const frontmost = osascript('tell application "System Events" to return (name of first process whose frontmost is true)');
  add('apple_events_automation_baseline', frontmost.ok, frontmost.ok ? 'ok (frontmost app readable via System Events)' : (frontmost.timedOut ? 'timed out -- a consent dialog may be waiting on screen' : frontmost.stderr));

  const axProbe = osascript('tell application "System Events" to return (count of (UI elements of (first process whose frontmost is true)))');
  const axDenied = !axProbe.ok && /-25211|not allowed assistive access/i.test(axProbe.stderr);
  add('accessibility_ax_bucket', axProbe.ok, axProbe.ok
    ? 'granted (not required by this script; only relevant to a future keystroke-based fallback)'
    : (axDenied
      ? 'not granted -- NOT required by this script (it drives VoiceOver\'s own AppleScript verbs, not System Events keystrokes); only needed if a future change adds literal Tab-key simulation'
      : 'probe error: ' + axProbe.stderr));

  report.pass = report.checks.every(c => c.ok || c.name === 'accessibility_ax_bucket' || c.name === 'voiceover_currently_running');
  report.oneTimeHumanSetupNote =
    'A live --run launches the real VoiceOver engine. On a macOS account where VoiceOver has ' +
    'never run, the FIRST launch shows VoiceOver\'s own "Quickstart" tutorial window, which needs ' +
    'a human to dismiss or skip once (directly observed 2026-10-12; VoiceOver.app\'s AppleScript ' +
    '"quit" does not close it -- this script kills it defensively afterward, but cannot dismiss it ' +
    'while it is showing). Sending VoiceOver its first Apple Event from a never-approved caller may ' +
    'also show a one-time Automation consent dialog. Both are OS-level human-consent gates by ' +
    'design; after either is satisfied once, --run no longer needs a human present.';

  if (output) {
    fs.mkdirSync(output, {recursive: true, mode: 0o700});
    fs.writeFileSync(path.join(output, 'voiceover-preflight.json'), JSON.stringify(report, null, 2));
  }
  return report;
}

function liveRun(output) {
  if (process.env.COMMANDEM_DOCS_VOICEOVER !== '1') {
    console.error('commandem: --run refused. Set COMMANDEM_DOCS_VOICEOVER=1 to confirm you want to launch the real ' +
      'VoiceOver engine on this machine (it will mute output volume, briefly take over a Safari window, and ' +
      'speak through VoiceOver\'s own queue -- muted here, but it genuinely enables system AT state for the run).');
    process.exitCode = 1;
    return;
  }
  if (os.platform() !== 'darwin') { console.error('commandem: VoiceOver is macOS-only.'); process.exitCode = 1; return; }
  const dist = path.resolve(__dirname, '../dist');
  const docsPath = path.join(dist, 'docs.html');
  if (!fs.existsSync(docsPath)) throw new Error('Build the site first (make gallery); dist/docs.html is missing');
  fs.mkdirSync(output, {recursive: true, mode: 0o700});

  const fail = [];
  const check = (cond, msg) => { if (!cond) fail.push(msg); };
  const evidence = {steps: []};
  const record = (name, data) => { evidence.steps.push({name, ...data}); return data; };

  const volResult = osascript('output volume of (get volume settings)');
  const originalVolume = /^\d+$/.test(volResult.stdout) ? volResult.stdout : null;
  const wasRunningBefore = psMatches('VoiceOver.app/Contents/MacOS/VoiceOver').length > 0;

  const lastPhrase = () => {
    const r = osascript('tell application "VoiceOver" to return (get content of (get last phrase))', {timeoutMs: 8000});
    return r.ok ? r.stdout : (r.timedOut ? '<timed out waiting for VoiceOver>' : '<error: ' + r.stderr + '>');
  };
  const textUnderCursor = () => {
    const r = osascript('tell application "VoiceOver" to return (text under cursor of (get vo cursor))', {timeoutMs: 8000});
    return r.ok ? r.stdout : (r.timedOut ? '<timed out waiting for VoiceOver>' : '<error: ' + r.stderr + '>');
  };
  // Bounded scan: move the REAL VoiceOver cursor item-by-item (not a
  // simulated Tab order) until either phrase or text-under-cursor contains
  // one of the wanted substrings, or the step budget runs out. Bounded and
  // substring-based on purpose -- it tolerates incidental reordering of the
  // page's own accessibility tree without needing this script to hard-code
  // an exact step count.
  const scanFor = (wantedSubstrings, maxSteps) => {
    for (let i = 0; i < maxSteps; i++) {
      osascript('tell application "VoiceOver" to move right');
      const phrase = lastPhrase(), cursor = textUnderCursor();
      const hit = wantedSubstrings.find(w => phrase.includes(w) || cursor.includes(w));
      if (hit) return {found: hit, steps: i + 1, phrase, cursor};
    }
    return {found: null, steps: maxSteps, phrase: lastPhrase(), cursor: textUnderCursor()};
  };

  try {
    osascript('set volume output volume 0');
    record('mute', {originalVolume, wasRunningBefore});

    const safariOpen = osascript(`tell application "Safari" to make new document with properties {URL:"file://${docsPath}"}`, {timeoutMs: 15000});
    check(safariOpen.ok, 'could not open docs.html in Safari: ' + safariOpen.stderr);
    osascript('tell application "Safari" to activate');

    const launched = osascript('tell application "VoiceOver" to launch', {timeoutMs: 15000});
    check(launched.ok || launched.timedOut === false, 'VoiceOver launch reported an error: ' + launched.stderr);
    record('launch', {ok: launched.ok, timedOut: launched.timedOut});

    // Move the VO cursor into the frontmost (Safari) window before scanning.
    osascript('tell application "VoiceOver" to move into item');

    const skip = scanFor(['Skip to documentation'], 40);
    check(!!skip.found, 'VoiceOver scan: skip link announcement not found within ' + skip.steps + ' moves (last phrase: "' + skip.phrase + '")');
    record('skip-link', skip);

    const search = scanFor(['Find a topic'], 60);
    check(!!search.found, 'VoiceOver scan: search field label "Find a topic" not found within ' + search.steps + ' moves (last phrase: "' + search.phrase + '")');
    record('search-field', search);
    if (search.found) osascript('tell application "VoiceOver" to select (get vo cursor)');

    // Text entry has no VoiceOver AppleScript verb; dispatch the real DOM
    // `input` event the page's own listener reacts to, then read VoiceOver's
    // REAL spoken response to the resulting live-region change.
    const setQuery = osascript(`tell application "Safari" to do JavaScript "(function(){var q=document.getElementById('docs-query');q.value='notifications';q.dispatchEvent(new Event('input',{bubbles:true}));return document.getElementById('docs-search-status').textContent;})()" in document 1`, {timeoutMs: 10000});
    record('set-query', {ok: setQuery.ok, statusTextSeenByJS: setQuery.stdout});
    check(setQuery.ok, 'could not dispatch input event via Safari do JavaScript: ' + setQuery.stderr);

    const announced = lastPhrase();
    const announcedOk = /\btopics?\s+found\./i.test(announced);
    check(announcedOk, 'VoiceOver did not announce the live-region result count for "notifications" (last phrase: "' + announced + '")');
    record('live-region-announcement', {query: 'notifications', announced, announcedOk});

    const resultLink = scanFor(['Clear notifications and recover safely'], 40);
    check(!!resultLink.found, 'VoiceOver scan: result link to the #recover guide not found within ' + resultLink.steps + ' moves');
    record('result-link', resultLink);
    if (resultLink.found) {
      const activated = osascript('tell application "VoiceOver" to perform action (get vo cursor)', {timeoutMs: 10000});
      record('activate-result', {ok: activated.ok, error: activated.stderr});
      const arrived = scanFor(['Clear notifications and recover safely'], 10);
      check(!!arrived.found, 'VoiceOver did not confirm arrival at the #recover section after activating the result link');
      record('arrived-at-target', arrived);
    }

    const shot = osascript('tell application "VoiceOver" to return (grab screenshot of (get vo cursor))', {timeoutMs: 10000});
    if (shot.ok && shot.stdout) {
      try {
        const dest = path.join(output, 'voiceover-cursor.png');
        fs.copyFileSync(shot.stdout, dest);
        record('screenshot', {sourcePath: shot.stdout, savedTo: dest});
      } catch (e) { record('screenshot', {sourcePath: shot.stdout, copyError: String(e.message || e)}); }
    } else {
      record('screenshot', {ok: false, error: shot.stderr});
    }
  } finally {
    osascript('tell application "VoiceOver" to quit', {timeoutMs: 8000});
    const killed = killLingeringVoiceOverHelpers();
    record('cleanup', {killedHelpers: killed});
    if (originalVolume !== null) osascript('set volume output volume ' + originalVolume);
    record('volume-restored', {to: originalVolume});
  }

  evidence.failures = fail;
  fs.writeFileSync(path.join(output, 'voiceover-run.json'), JSON.stringify(evidence, null, 2));

  if (fail.length) {
    console.error('FAIL (' + fail.length + '):\n  ' + fail.join('\n  '));
    process.exitCode = 1;
  } else {
    console.log('PASS: live VoiceOver announcement acceptance for the handbook search-and-navigate flow (scripted; real VoiceOver, no human ear)');
  }
}

(() => {
  const args = process.argv.slice(2);
  const run = args.includes('--run');
  const outputArg = args.find(a => !a.startsWith('--'));
  const output = outputArg && path.isAbsolute(outputArg) ? outputArg : null;

  if (!run) {
    const report = preflight(output);
    console.log(JSON.stringify(report, null, 2));
    if (report.oneTimeHumanSetupNote) console.log('\n' + report.oneTimeHumanSetupNote);
    process.exitCode = report.pass ? 0 : 1;
    return;
  }
  if (!output) throw new Error('Provide an explicit /tmp/ evidence directory for --run');
  if (!output.startsWith('/tmp/')) throw new Error('Provide an explicit /tmp/ evidence directory for --run');
  liveRun(output);
})();
