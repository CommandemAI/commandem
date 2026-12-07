#!/usr/bin/env node
// Banned user-facing labels (Mission m-004f079c Stage 6, slice 2).
//
// The owner-approved vocabulary (contract/vocab.json concept_labels) retires
// four phrasings as user-facing text. This scanner reads contract/banned_labels.json
// (patterns plus an allowlist of today's violations as "path#hash of the literal") and scans
// TS, Kotlin and Go (CLI help) string literals. The Swift side runs the same
// JSON from ProductLanguageRolloutTests (Swift sources of menubar and ios).
// A hit that is not allowlisted fails; an allowlist entry that no longer hits
// also fails, so the list can only shrink as later slices fix the labels.
//
// Standalone: node scripts/banned_labels.cjs [--root DIR]   (exit 1 on drift)
'use strict';
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');

const REPO = path.resolve(__dirname, '..');
const CONFIG = path.join(REPO, 'contract', 'banned_labels.json');
// Languages this runner owns; Swift is scanned by the XCTest.
const ROOTS = [
  { dir: 'web/src', exts: ['.ts', '.tsx'], raw: ['`'] },
  { dir: 'android/app/src/main', exts: ['.kt'], raw: ['"""'] },
  { dir: 'cmd/commandem', exts: ['.go'], raw: ['`'] },
];
const SKIP = /(_test\.go|\.test\.tsx?|node_modules|[\\/]dist)/;

function loadConfig() { return JSON.parse(fs.readFileSync(CONFIG, 'utf8')); }

function compile(cfg) {
  return cfg.phrases.map(p => ({ id: p, re: new RegExp(p.replace(/ /g, '\\s+'), 'i') }))
    .concat([{ id: 'profile-for-account', test: l => /\bprofiles?\b/i.test(l) && new RegExp(cfg.account_words, 'i').test(l) }])
    // The fleet orchestrator is the Admiral (Stage 6 follow-up, 2026-12-03). The old name Commander is a
    // hidden alias and a stored slug; as a visible word (capitalized) it is banned. Case matters: the
    // lowercase slug `commander` is a key, not a label.
    .concat([{ id: 'visible-commander', test: l => /\bCommander\b/.test(l) }]);
}

// Lines that can hold a user-facing literal: not a comment; returns the text of
// the string literals on the line (or the whole line inside a raw string).
function literalLines(text, rawDelims) {
  const out = [];
  let inRaw = null;
  text.split('\n').forEach((line, i) => {
    const t = line.trim();
    const wasRaw = inRaw;
    for (const d of rawDelims) {
      const n = line.split(d).length - 1;
      if (n % 2 === 1) inRaw = inRaw === d ? null : (inRaw || d);
    }
    if (!wasRaw && (t.startsWith('//') || t.startsWith('*') || t.startsWith('/*'))) return;
    if (wasRaw || inRaw) { out.push([i + 1, line]); return; }
    // Only the text inside string literals counts, never identifiers.
    const lits = line.match(rawDelims.includes('`') ? /"(?:[^"\\]|\\.)*"|`[^`]*`?/g : /"(?:[^"\\]|\\.)*"/g);
    if (lits) out.push([i + 1, lits.join(' ')]);
  });
  return out;
}

// Swift string interpolations hold identifiers, never visible words. They are
// removed before matching, so an interpolated identifier such as
// `profile` inside backslash-paren is not a label; the allowlist key still
// hashes the full literal text.
function visibleText(line) {
  return line.replace(/\\\((?:[^()]|\((?:[^()]|\([^()]*\))*\))*\)/g, ' ');
}

function scanText(text, rawDelims, rules) {
  const hits = [];
  for (const [n, line] of literalLines(text, rawDelims)) {
    const seen = visibleText(line);
    for (const r of rules) {
      if (r.re ? r.re.test(seen) : r.test(seen)) { hits.push({ line: n, rule: r.id, text: line.trim() }); break; }
    }
  }
  return hits;
}

// Allowlist entries are keyed by path plus a hash of the offending literal text,
// never by line number, so unrelated edits to a file do not turn the lint red.
// Format: "path#hash12  preview" (only the part before the first space is the
// key). The list is a multiset: a repeated literal needs a repeated entry.
function keyOf(file, text) {
  return file + '#' + crypto.createHash('sha256').update(text).digest('hex').slice(0, 12);
}
function entryOf(file, text) {
  return keyOf(file, text) + '  ' + text.slice(0, 70);
}
function count(keys) {
  const m = new Map();
  for (const k of keys) m.set(k, (m.get(k) || 0) + 1);
  return m;
}

function walk(dir, exts, acc) {
  if (!fs.existsSync(dir)) return acc;
  for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
    const p = path.join(dir, e.name);
    if (SKIP.test(p)) continue;
    if (e.isDirectory()) walk(p, exts, acc);
    else if (exts.includes(path.extname(e.name))) acc.push(p);
  }
  return acc;
}

function scanRepo(root) {
  const cfg = loadConfig();
  const rules = compile(cfg);
  const found = [];
  for (const r of ROOTS) {
    for (const f of walk(path.join(root, r.dir), r.exts, [])) {
      for (const h of scanText(fs.readFileSync(f, 'utf8'), r.raw, rules)) {
        const rel = path.relative(root, f);
        found.push({ key: keyOf(rel, h.text), where: rel + ':' + h.line, rule: h.rule, entry: entryOf(rel, h.text) });
      }
    }
  }
  const owned = ROOTS.map(r => r.dir + '/');
  const listed = cfg.allowlist.concat((cfg.exemptions || []).map(x => x.entry));
  const allow = count(listed.map(e => e.split(' ')[0]).filter(k => owned.some(d => k.startsWith(d))));
  const have = count(found.map(h => h.key));
  const newViolations = [];
  const seen = new Map();
  for (const h of found) {
    const n = (seen.get(h.key) || 0) + 1;
    seen.set(h.key, n);
    if (n > (allow.get(h.key) || 0)) newViolations.push(h);
  }
  const staleAllowlist = [];
  for (const [k, n] of allow) for (let i = have.get(k) || 0; i < n; i++) staleAllowlist.push(k);
  return { newViolations, staleAllowlist, total: found.length, found };
}

// Self-test: every language shape must be caught, clean text must not.
function selfTest() {
  const rules = compile(loadConfig());
  // Every permanent exemption must carry a written reason.
  if ((loadConfig().exemptions || []).some(x => typeof x.reason !== 'string' || x.reason.trim().length < 40 || !/^[^ ]+#[0-9a-f]{12} /.test(x.entry))) return false;
  const bad = [
    ['const t = "Guardrail profile";', ['`']],
    ['label = "Crew role: none"', ['"""']],
    ['Short: "Security personas for agents",', ['`']],
    ['const t = `Pick a Profile to sign in`;', ['`']],
    ['const t = "Summon the Commander agent here";', ['`']],
  ];
  // An interpolated identifier is not visible text.
  const interpolated = 'Text("\\(identity.provider) account \\(identity.profile)")';
  const clean = [
    ['// guardrail profile in a comment', ['`']],
    ['const t = "Guardrails";', ['`']],
    ['const t = "Profile: reviewer";', ['`']],
    ['const slug = "commander";', ['`']],
    ['// Commander in a comment', ['`']],
  ];
  if (scanText(interpolated, ['"""'], rules).length !== 0) return false;
  return bad.every(([s, d]) => scanText(s, d, rules).length === 1) && clean.every(([s, d]) => scanText(s, d, rules).length === 0);
}

module.exports = { keyOf, entryOf, scanRepo, selfTest, scanText, compile };

if (require.main === module) {
  const i = process.argv.indexOf('--root');
  const root = i > 0 ? path.resolve(process.argv[i + 1]) : REPO;
  if (!selfTest()) { console.error('banned-labels self-test: scanner cannot go red'); process.exit(2); }
  const r = scanRepo(root);
  console.log(JSON.stringify({ phase: 'banned-labels', hits: r.total, new: r.newViolations.length, stale: r.staleAllowlist.length }));
  if (r.newViolations.length || r.staleAllowlist.length) {
    for (const v of r.newViolations) console.error('banned label (' + v.rule + '): ' + v.where);
    for (const k of r.staleAllowlist) console.error('stale allowlist entry (fixed? remove it): ' + k);
    process.exit(1);
  }
  console.log('PASS: banned labels (TS, Kotlin, CLI help)');
}
