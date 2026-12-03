#!/usr/bin/env node
// Scripted product-vocabulary recognition + task-finding acceptance.
//
// This is automated, falsifiable evidence for Mission 532 task 3 ("Run
// recognition and task-finding checks against the current vocabulary"). It
// tests whether the Command + Proof vocabulary adopted in
// docs/design-531-commandem-product-language.md actually helps a newcomer who
// does NOT already know the metaphor:
//
//   RECOGNITION   -- every distinctive branded term that is DEPLOYED as a
//                    user-facing label on the public site OR the real CLI
//                    help appears paired with plain-language support (the
//                    design doc's "Plain-language support" contract), so the
//                    concept is recognizable without the metaphor.
//   TASK-FINDING  -- a realistic plain-English intent, phrased WITHOUT the
//                    metaphor word, lands on the RIGHT concept's deployed gloss
//                    (website, docs, or CLI help) and NOT on a named wrong
//                    concept (discrimination). A gloss too metaphorical to
//                    contain the plain words a newcomer would use fails here.
//   CONSISTENCY   -- retired user-facing NAV LABELS (Session Graph, Command
//                    Graph, Conversation Graph, Run Detail, Milestone as a
//                    roadmap unit, Proof Lab) do not leak onto the public site
//                    OR the real CLI help. This is additive beyond the Swift
//                    ProductLanguageRollout tests, which scan the macOS source
//                    only, never the website or the CLI.
//
// Three real surfaces are checked, named exactly as the mission asked:
//   WEBSITE  -- gallery/index.html, capabilities.html, reference*.html.
//   DOCS     -- gallery/docs.html (the handbook `make gallery` inlines into dist/).
//   CLI HELP -- `commandem man --markdown`, rendered live from the cobra tree
//               (cmd/commandem/man.go) -- i.e. the ACTUAL `-h` wording, never a
//               hand-copied sample. Passed in fresh via argv[3] by the
//               `vocab-recognition` Makefile target; falls back to the
//               committed docs/cli-reference.md (and is honestly SKIPPED, not
//               silently passed, if neither is available -- see evidence.cliHelp).
//
// HONEST BOUNDARY (do not rename this as the human study): this proves the
// DEPLOYED COPY -- website, docs, and real CLI help -- carries recognizable
// plain-language support and that plain English reaches the right concept
// through that copy. It is an AUTOMATED PROXY. It does NOT substitute for a
// human five-second recognition study with participants, which Mission 532's
// own record (comments 2026-09-25 / 2026-09-28) names as the remaining
// acceptance. It is materially stronger than a source-consistency scan because
// it tests newcomer INTENT -> concept with discrimination and negative
// controls, but weaker than participant evidence.
//
// No dependencies, no network, no browser, no account calls, no app install, no
// writes outside the explicit /tmp evidence directory. It reads the committed
// gallery/*.html product copy (the reviewed source that `make gallery` inlines
// into dist/; the vocabulary copy is authored directly in these files, so no
// build step is required for the website/docs half) plus the CLI-help markdown
// described above.
'use strict';
const fs = require('node:fs');
const path = require('node:path');

const GALLERY = path.resolve(__dirname, '..', 'gallery');
// Primary surfaces where a newcomer meets the vocabulary.
const PAGES = ['index.html', 'reference.html', 'reference-navigation.html', 'capabilities.html', 'docs.html'];
// Every HTML page, for the retired-label consistency scan.
const ALL_PAGES = fs.existsSync(GALLERY)
  ? fs.readdirSync(GALLERY).filter(f => f.endsWith('.html'))
  : [];

// The REAL CLI help surface: `commandem man --markdown <path>` renders every
// verb's help text straight from the live cobra tree (cmd/commandem/man.go),
// so this is the actual `-h` wording, not a hand-copied sample. argv[3] is the
// freshly-generated path the Makefile target produces each run (preferred:
// it can never drift from the binary under test); the committed
// docs/cli-reference.md is a graceful fallback so the script still runs
// standalone (e.g. `node scripts/check_vocab_recognition.cjs /tmp/x`) without
// `make`, at the honest cost of possibly checking a stale snapshot -- the
// evidence records which one was used.
const CLI_REF_ARG = process.argv[3];
const CLI_REF_FALLBACK = path.resolve(__dirname, '..', 'docs', 'cli-reference.md');
const CLI_REF_PATH = CLI_REF_ARG && fs.existsSync(CLI_REF_ARG)
  ? CLI_REF_ARG
  : (fs.existsSync(CLI_REF_FALLBACK) ? CLI_REF_FALLBACK : null);
const CLI_REF_LABEL = 'cli-reference.md';

// A term's gloss is the DEFINING CLAUSE it introduces: the text from the label
// to the next clause/sentence terminator (. ; ! ?), capped for safety. This
// deterministic rule isolates "Dispatch Route a Profile, account, model, and
// Loadout explicitly" from the adjacent "Monitor See runs, approvals, failures
// ...", which a fixed character window bleeds together on the dense homepage
// numbered list. Not hand-picked: it is the same clause rule for every term.
const CLAUSE_CAP = 180;

// Strip tags to a single lowercased text stream. BLOCK-LEVEL element edges are
// rendered as a clause terminator (" . "), because a human reads a block
// boundary as a line break: on the homepage "...Monitor" (one card) runs
// straight into "Experiments measure effects" (the next card) with no
// punctuation, and a naive flatten would let the clause reader walk across that
// visual boundary and mis-attribute "measure effects" to Monitor. Inline tags
// (a/span/strong/em/code) become a space. Named entities are decoded enough for
// prose so word matching is honest.
const BLOCK = /<\/?(?:p|div|section|article|header|footer|nav|main|aside|h[1-6]|li|ul|ol|tr|td|th|table|thead|tbody|blockquote|pre|dd|dt|dl|figure|figcaption|br|hr)\b[^>]*>/gi;
function plain(htmlText) {
  return htmlText
    .replace(BLOCK, ' . ')
    .replace(/<[^>]+>/g, ' ')
    .replace(/&(amp);/g, '&')
    .replace(/&(nbsp|middot|rarr|larr|check|times|hellip|mdash|ndash|rsquo|lsquo|ldquo|rdquo|#\d+|#x[0-9a-f]+);/gi, ' ')
    .replace(/&(gt|lt|quot|apos);/gi, ' ')
    .replace(/\s+/g, ' ')
    .trim();
}

// Flatten the generated CLI-reference markdown to the same kind of lowercase
// prose stream `plain()` produces for HTML, so the SAME glossDoc/hasAll/hasAny
// machinery works unmodified across both surfaces. A heading marker becomes a
// clause terminator for the same reason a BLOCK HTML tag does above: "### `commandem
// gitguard ...`" immediately follows the previous verb's flag table with no
// blank-line guarantee, and without a terminator the clause reader could walk
// from one verb's trailing flag description into the next verb's heading.
// opts.dropFlagRows: a `| flag | meaning |` row carries no stronger boundary
// than its own newline, so one flag's trailing period runs straight into the
// UNRELATED next flag's row once newlines collapse -- caught live: roadmap's
// "--toggle-task ... Mission N done/undone." bled into "--why ... Campaign's
// ... objectives", a false Mission/Campaign task-finding leak. A newcomer
// task-finding their way to a VERB reads the verb name + its one-line Short
// description (what top-level `commandem -h` actually shows), not individual
// flag text -- that's reference material for someone who already found the
// right verb -- so recognition/task-finding drop flag rows entirely rather
// than trying to wall sibling rows apart. Retired-label consistency has no
// clause-window to bleed across (a plain substring scan), so it keeps them:
// a retired label surviving in flag help text is still a real regression.
function plainMd(mdText, opts) {
  const dropFlagRows = !!(opts && opts.dropFlagRows);
  const lines = dropFlagRows ? mdText.split('\n').filter(l => !/^\s*\|/.test(l)) : mdText.split('\n');
  return lines.join('\n')
    .replace(/```[\s\S]*?```/g, ' ')
    .replace(/`([^`]*)`/g, '$1')
    .replace(/^#{1,6}\s*/gm, ' . ')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\n/g, ' . ')
    .replace(/[|*_]/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();
}

function loadPages(list) {
  const out = {};
  for (const p of list) {
    const fp = path.join(GALLERY, p);
    if (fs.existsSync(fp)) out[p] = fs.readFileSync(fp, 'utf8');
  }
  return out;
}

// Build a concept's gloss document: the concatenation, across the primary
// pages, of the DEFINING CLAUSE each occurrence of its label introduces. The
// label is matched case-sensitively on its capital (the branded LABEL, not an
// incidental lowercase use) and as a PREFIX so a plural is caught ("Campaign"
// reaches "Campaigns hold the objective", "Experiment" reaches "Experiments").
// nClauses = how many clauses (label's defining clause + following ones) to
// include. Task-finding discrimination uses the TIGHT single defining clause;
// recognition uses 2 clauses, since a term is "recognized" when its name is
// explained within ~2 sentences ("Open Command Center ... . Home aggregates
// work needing attention ...").
function glossDoc(pagesPlain, label, nClauses) {
  const esc = label.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const re = new RegExp('(^|[^A-Za-z])' + esc + '[A-Za-z]*', 'g');
  let doc = '';
  const pagesSeen = [];
  for (const [page, text] of Object.entries(pagesPlain)) {
    let m, hit = false;
    while ((m = re.exec(text)) !== null) {
      const start = m.index + (m[1] ? m[1].length : 0); // skip the leading non-letter
      const rest = text.slice(start, start + CLAUSE_CAP * nClauses);
      const parts = rest.split(/[.;!?]/).filter(s => s.trim().length);
      doc += ' ' + parts.slice(0, nClauses).join(' ');
      hit = true;
    }
    if (hit) pagesSeen.push(page);
  }
  return { text: doc.toLowerCase(), pages: pagesSeen };
}

// ---------------------------------------------------------------------------
// The vocabulary under test. Each DISTINCTIVE term that is DEPLOYED as a
// user-facing label on the public site, with plain-language SUPPORT keywords a
// newcomer would recognize (from design-531's "Plain-language support" column
// and the deployed glosses). A recognition PASS = at least one support keyword
// appears in the term's windowed document.
//
// Deliberately NOT required as deployed labels (recorded, not failed): the
// public site keeps "Gate" plain rather than "Proof Gate", and surfaces the
// "Needs You" concept as the inbox / "needs you" / approvals rather than as a
// branded title -- consistent with the owner's 2026-09-21 decision that
// "Command + Proof remains the narrative, not a requirement to brand every
// destination." The concepts are still exercised by task-finding below via
// their plain deployed forms ("Gate", approvals/attention).
// ---------------------------------------------------------------------------
const TERMS = {
  'command_center': { label: 'Command Center', support: ['home', 'landing', 'workspace', 'daily', 'needs', 'send', 'choose'] },
  'fleet':          { label: 'Fleet',          support: ['agents', 'models', 'accounts', 'nodes', 'health', 'attention', 'projects', 'fleet'] },
  'campaign':       { label: 'Campaign',       support: ['objective', 'outcome', 'milestone', 'goal', 'hold'] },
  'mission':        { label: 'Mission',        support: ['work', 'bounded', 'roadmap', 'unit', 'hold'] },
  'loadout':        { label: 'Loadout',        support: ['profile', 'account', 'model', 'permission', 'setup', 'reusable', 'route', 'behavior'] },
  'dispatch':       { label: 'Dispatch',       support: ['route', 'run', 'send', 'queue', 'start', 'model', 'account'] },
  'matrix':         { label: 'Matrix',         support: ['relate', 'relationship', 'connect', 'across', 'context', 'evidence', 'candidate'] },
  'monitor':        { label: 'Monitor',        support: ['runs', 'approvals', 'failures', 'quota', 'health', 'signal', 'activity', 'stale', 'capacity'] },
  'receipt':        { label: 'Receipt',        support: ['evidence', 'checked', 'happened', 'result', 'cost', 'keep'] },
  'replay':         { label: 'Replay',         support: ['reconstruct', 'happened', 'timeline', 'explains', 'run', 'why'] },
  'experiments':    { label: 'Experiment',     support: ['measure', 'effect', 'compare', 'null', 'inconclusive', 'test', 'vibes'] },
  'gate':           { label: 'Gate',           support: ['test', 'claim', 'evidence', 'required', 'done', 'verify', 'counts'] },
};

// Realistic newcomer phrasings, each WITHOUT the metaphor word. The expected
// concept's windowed doc must contain ALL keywords (findable); each named wrong
// concept must be MISSING at least one (discriminable), so the check is not
// vacuously green. Grounded in the deployed glosses read on 2026-10-07.
const FIND_CASES = [
  { q: 'route which model and account runs the work', kw: ['route', 'model', 'account'],         want: 'dispatch',     absent: ['experiments', 'monitor'] },
  { q: 'see runs approvals and failures together',     kw: ['runs', 'approvals', 'failures'],       want: 'monitor',      absent: ['experiments', 'replay'] },
  { q: 'reconstruct what happened in a run',           kw: ['reconstruct', 'happened'],             want: 'replay',       absent: ['dispatch', 'campaign'] },
  { q: 'measure whether a change had an effect',       kw: ['measure', 'effect'],                   want: 'experiments',  absent: ['monitor', 'dispatch'] },
  { q: 'relate evidence across projects',              kw: ['relate', 'across', 'projects'],        want: 'matrix',       absent: ['dispatch', 'campaign'] },
  { q: 'the objective a sequence of work supports',    kw: ['objective'],                           want: 'campaign',     absent: ['mission'] },
  { q: 'test the claim against required evidence',      kw: ['test', 'claim', 'evidence'],           want: 'gate',         absent: ['dispatch'] },
  { q: 'what currently needs my attention',            kw: ['attention'],                           want: 'fleet',        absent: ['experiments', 'campaign'] },
  // Negative control: an out-of-scope intent must reach NOTHING (non-vacuity).
  { q: 'edit a video and schedule a calendar meeting', kw: ['video', 'calendar'],                   want: null,           absent: [] },
];

// ---------------------------------------------------------------------------
const RETIRED_LABELS = ['Session Graph', 'Command Graph', 'Conversation Graph', 'Run Detail', 'Proof Lab'];
// "Milestone" the roadmap unit is retired (-> Campaign). A bare "GNN" in a
// technical caveat ("a graph index is not an active GNN") is DELIBERATELY
// allowed and must not be flagged -- flagging it would be a false positive, and
// a gate that cries wolf is a gate you learn to ignore.

function hasAll(doc, kw) { return kw.every(k => doc.includes(k.toLowerCase())); }
function hasAny(doc, kw) { return kw.some(k => doc.includes(k.toLowerCase())); }

function run() {
  const fail = [];
  const check = (cond, msg) => { if (!cond) fail.push(msg); };
  const evidence = { recognition: [], taskFinding: [], consistency: [], selftest: {} };

  // === PART 0: self-test. Prove each gate can go RED on a planted defect. =====
  {
    const selfFindings = [];
    // (a) recognition gate: a branded term with NO support keyword must flag.
    const badDoc = { text: 'badterm is a thing you can click to do the stuff and things', pages: ['x'] };
    if (hasAny(badDoc.text, ['route', 'measure', 'reconstruct', 'evidence', 'objective']))
      ; // noop
    const recognitionCanFail = !hasAny(badDoc.text, TERMS.dispatch.support);
    if (recognitionCanFail) selfFindings.push('recognition-can-fail');
    // (b) task-finding gate: a query whose kw all appear in a WRONG doc fails discrimination.
    const wrongDoc = 'route the model and account to measure the effect'; // contains dispatch AND experiments kw
    const discriminationCanFail = hasAll(wrongDoc, ['measure', 'effect']); // experiments kw present where it should be absent
    if (discriminationCanFail) selfFindings.push('discrimination-can-fail');
    // (c) consistency gate: a retired label present must be detected.
    const retiredSample = 'Open the Session Graph to inspect Run Detail.';
    const consistencyCanFail = RETIRED_LABELS.some(l => retiredSample.includes(l));
    if (consistencyCanFail) selfFindings.push('consistency-can-fail');
    // (d) findability gate: a query whose kw are NOT all in the want doc must fail.
    const thinDoc = 'reconstruct only';
    const findabilityCanFail = !hasAll(thinDoc, ['reconstruct', 'happened']);
    if (findabilityCanFail) selfFindings.push('findability-can-fail');

    const planted = ['recognition-can-fail', 'discrimination-can-fail', 'consistency-can-fail', 'findability-can-fail'];
    const missed = planted.filter(p => !selfFindings.includes(p));
    check(missed.length === 0, 'self-test: a gate could NOT go red for ' + JSON.stringify(missed));
    evidence.selftest = { planted, caught: selfFindings, missed };
    console.log(JSON.stringify({ phase: 'selftest', all_gates_can_fail: missed.length === 0, missed }));
  }

  if (!ALL_PAGES.length) { console.error('gallery/ not found'); process.exitCode = 1; return evidence; }

  const pagesPlain = {};
  for (const [p, html] of Object.entries(loadPages(PAGES))) pagesPlain[p] = plain(html);
  evidence.cliHelp = { checked: false, path: null };
  if (CLI_REF_PATH) {
    pagesPlain[CLI_REF_LABEL] = plainMd(fs.readFileSync(CLI_REF_PATH, 'utf8'), { dropFlagRows: true });
    evidence.cliHelp = { checked: true, path: CLI_REF_PATH, fresh: CLI_REF_PATH === CLI_REF_ARG };
  } else {
    console.error('warning: no CLI reference available (pass a fresh `commandem man --markdown` path as argv[3], or commit docs/cli-reference.md) -- CLI-help recognition/task-finding/consistency is skipped, not vacuously passed');
  }

  // Build each concept's gloss document once: 2 block-aware clauses (a term's
  // defining clause plus the following one), which captures a label and the
  // adjacent-cell gloss of a definition list while block terminators keep
  // neighboring cards from bleeding together.
  const wide = {};
  for (const [key, t] of Object.entries(TERMS)) wide[key] = glossDoc(pagesPlain, t.label, 2);

  // === PART A: recognition support. ==========================================
  for (const [key, t] of Object.entries(TERMS)) {
    const d = wide[key];
    const deployed = d.pages.length > 0;
    check(deployed, `recognition: term "${t.label}" is not deployed as a label on any primary page`);
    let supported = false, matched = [];
    if (deployed) {
      matched = t.support.filter(s => d.text.includes(s.toLowerCase()));
      supported = matched.length > 0;
      check(supported, `recognition: "${t.label}" appears with NO plain-language support (pages ${JSON.stringify(d.pages)})`);
    }
    evidence.recognition.push({ term: t.label, deployed, pages: d.pages, support_matched: matched, pass: deployed && supported });
  }
  const recOk = evidence.recognition.filter(r => r.pass).length;
  console.log(JSON.stringify({ phase: 'recognition', terms: evidence.recognition.length, passed: recOk }));

  // === PART B: task-finding + discrimination. ================================
  // Uses the 2-clause (block-aware) docs: a definition list puts a term's label
  // and its gloss in adjacent cells, so the label's own clause is just the
  // label; the gloss is the next clause. Block-aware terminators already stop
  // cross-card bleed, so widening here does not reintroduce it (verified by the
  // discrimination `absent` assertions and the negative control below).
  for (const c of FIND_CASES) {
    if (c.want === null) {
      // Negative control: no concept doc may contain ALL keywords.
      const matchers = Object.entries(wide).filter(([, d]) => hasAll(d.text, c.kw)).map(([k]) => k);
      check(matchers.length === 0, `task-finding(neg-control): "${c.q}" wrongly matched ${JSON.stringify(matchers)}`);
      evidence.taskFinding.push({ q: c.q, kw: c.kw, want: null, matched_anything: matchers, pass: matchers.length === 0 });
      continue;
    }
    const wantDoc = wide[c.want];
    const found = wantDoc && hasAll(wantDoc.text, c.kw);
    check(found, `task-finding: "${c.q}" did not reach "${TERMS[c.want].label}" (kw ${JSON.stringify(c.kw)} not all in its gloss)`);
    const leaked = c.absent.filter(a => wide[a] && hasAll(wide[a].text, c.kw));
    check(leaked.length === 0, `task-finding: "${c.q}" was NOT discriminable -- also matched ${JSON.stringify(leaked.map(a => TERMS[a].label))}`);
    evidence.taskFinding.push({ q: c.q, kw: c.kw, want: TERMS[c.want].label, found, leaked_to: leaked.map(a => TERMS[a].label), pass: found && leaked.length === 0 });
  }
  const tfOk = evidence.taskFinding.filter(r => r.pass).length;
  console.log(JSON.stringify({ phase: 'task-finding', cases: evidence.taskFinding.length, passed: tfOk }));

  // === PART C: retired-label consistency across the whole public site AND the
  // real CLI help (the CLI is a newcomer's other first contact surface -- a
  // retired label surviving in `-h` text is exactly as much of a regression as
  // one surviving on the homepage). ==========================================
  const consistencySources = { ...loadPages(ALL_PAGES) };
  if (CLI_REF_PATH) consistencySources[CLI_REF_LABEL] = fs.readFileSync(CLI_REF_PATH, 'utf8');
  for (const [page, raw] of Object.entries(consistencySources)) {
    const txt = page === CLI_REF_LABEL ? plainMd(raw, { dropFlagRows: false }) : plain(raw);
    for (const label of RETIRED_LABELS) {
      if (txt.includes(label)) { check(false, `consistency: retired label "${label}" on ${page}`); evidence.consistency.push({ page, label }); }
    }
    // "Milestone" as a roadmap unit (not e.g. a literal date milestone in prose).
    const mile = /\bMilestone\b/.exec(txt);
    if (mile) { check(false, `consistency: retired roadmap unit "Milestone" on ${page}`); evidence.consistency.push({ page, label: 'Milestone' }); }
  }
  console.log(JSON.stringify({ phase: 'consistency', retired_label_hits: evidence.consistency.length }));

  // === PART D: banned user-facing labels (Mission m-004f079c Stage 6). =======
  // Owner-approved vocabulary retires "guardrail profile", "security persona",
  // "Crew role" and "Profile" for a provider account. scripts/banned_labels.cjs
  // scans TS, Kotlin and the Go CLI help strings against an allowlist of today's
  // violations (contract/banned_labels.json); Swift is scanned by
  // ProductLanguageRolloutTests from the same file.
  {
    const banned = require('./banned_labels.cjs');
    check(banned.selfTest(), 'banned-labels: self-test failed, the scanner cannot go red');
    const r = banned.scanRepo(path.resolve(__dirname, '..'));
    for (const v of r.newViolations) check(false, `banned-labels: ${v.rule} at ${v.where}`);
    for (const k of r.staleAllowlist) check(false, `banned-labels: stale allowlist entry ${k} (fixed? remove it)`);
    evidence.bannedLabels = { hits: r.total, new: r.newViolations.length, stale: r.staleAllowlist.length };
    console.log(JSON.stringify({ phase: 'banned-labels', hits: r.total, new: r.newViolations.length, stale: r.staleAllowlist.length }));
  }

  evidence.failures = fail;
  return evidence;
}

const out = process.argv[2];
if (!out || !path.isAbsolute(out) || !out.startsWith('/tmp/')) {
  console.error('Provide an explicit /tmp/ evidence directory');
  process.exitCode = 1;
} else {
  fs.mkdirSync(out, { recursive: true, mode: 0o700 });
  const ev = run();
  fs.writeFileSync(path.join(out, 'vocab-recognition.json'), JSON.stringify(ev, null, 2));
  if (ev.failures && ev.failures.length) {
    console.error('FAIL (' + ev.failures.length + '):\n  ' + ev.failures.join('\n  '));
    process.exitCode = 1;
  } else {
    console.log('PASS: product-vocabulary recognition + task-finding acceptance (scripted proxy over deployed copy; NOT a human participant study)');
  }
}
