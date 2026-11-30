'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const crypto = require('node:crypto');
const {parseArgs} = require('node:util');
const {values} = parseArgs({options: {docs: {type: 'string'}, site: {type: 'string'}, 'baseline-site': {type: 'string'}}});
const docs = values.docs || path.join(__dirname, 'check_docs_findability.cjs');
const site = values.site || path.join(__dirname, 'check_site_interactions.cjs');
const {createBrowser, SYSTEM_CHROME} = require('./lib/browser.cjs');
// Resolve against an empty home so the expectation is the system-Chrome
// fallback regardless of which managed shells this machine has installed.
const browser = createBrowser({env: {}, home: '/nonexistent-home-for-test'});
const pins = new Map();
function capture(file, platform, profile = '/tmp/evidence/chrome-owned') {
  const source = fs.readFileSync(file, 'utf8'), pin = crypto.createHash('sha256').update(source).digest('hex');
  if (pins.has(file)) assert.equal(pin, pins.get(file), 'source changed between controls');
  pins.set(file, pin);
  const match = /\bconst chrome\s*=\s*spawn\(/.exec(source);
  assert.ok(match, 'actual spawn exists');
  const end = source.indexOf('});', match.index); assert.ok(end > match.index, 'actual spawn ends');
  let observation, minted = 0;
  vm.runInNewContext(source.slice(match.index, end + 3), {browser, cloneMark: new Set(), output: '/tmp/evidence', path, process: {platform},
    fs: {mkdtempSync(prefix) { minted++; assert.equal(prefix, path.join('/tmp/evidence', 'chrome-')); return profile; }},
    spawn(executable, argv, options) { observation = JSON.parse(JSON.stringify({executable, argv, options})); return {}; }});
  assert.equal(minted, 1); assert.deepEqual(observation.argv.filter(x => x.startsWith('--user-data-dir=')), ['--user-data-dir=' + profile]);
  return observation;
}
const results = [];
function test(id, body) {
  try { body(); results.push({id, verdict: 'PASS'}); }
  catch (error) { results.push({id, verdict: 'FAIL', error: error.message}); }
  console.log(JSON.stringify(results.at(-1)));
}
test('actual_site_darwin_mock_keychain_required', () => {
  assert.equal(capture(site, 'darwin').argv.filter(x => x === '--use-mock-keychain').length, 1, 'SITE_DARWIN_MOCK_KEYCHAIN_MISSING');
});
test('actual_docs_darwin_mock_keychain_healthy', () => {
  assert.equal(capture(docs, 'darwin').argv.filter(x => x === '--use-mock-keychain').length, 1);
});
test('both_nonmac_omit_mock_keychain', () => {
  for (const file of [docs, site]) assert.equal(capture(file, 'linux').argv.includes('--use-mock-keychain'), false);
});
test('existing_headless_fresh_profile_pipe_and_stdio_retained', () => {
  for (const file of [docs, site]) for (const platform of ['darwin', 'linux']) {
    const result = capture(file, platform);
    assert.equal(result.executable, SYSTEM_CHROME);
    assert.deepEqual(result.options, {stdio: ['ignore', 'ignore', 'ignore', 'pipe', 'pipe']});
    const expected = ['--headless=new', '--disable-gpu', '--no-first-run', '--no-default-browser-check',
      '--disable-background-networking', '--remote-debugging-pipe'];
    for (const flag of expected) assert.equal(result.argv.filter(x => x === flag).length, 1);
    assert.deepEqual(result.argv.filter(x => x !== '--use-mock-keychain' && !x.startsWith('--user-data-dir=')), expected);
  }
});
test('unusual_profile_remains_one_literal_argument', () => {
  const profile = '/tmp/owned space/name;$(literal) [x]';
  for (const file of [docs, site]) assert.equal(capture(file, 'darwin', profile).argv.at(-1), '--user-data-dir=' + profile);
});
if (values['baseline-site']) test('candidate_only_adds_one_darwin_flag', () => {
  for (const platform of ['darwin', 'linux']) {
    const before = capture(values['baseline-site'], platform).argv, after = capture(site, platform).argv;
    assert.deepEqual(after.filter(x => x !== '--use-mock-keychain'), before);
    assert.equal(after.length - before.length, platform === 'darwin' ? 1 : 0);
  }
});
for (const [file, pin] of pins) assert.equal(crypto.createHash('sha256').update(fs.readFileSync(file)).digest('hex'), pin);
const failures = results.filter(x => x.verdict === 'FAIL');
console.log(JSON.stringify({summary: {controls: results.length, pass: results.length - failures.length, fail: failures.length},
  sourcePins: {docs: pins.get(docs), site: pins.get(site)},
  scope: 'Actual source spawn blocks in fake Node VM only; no browser/native/keychain/network execution'}));
process.exitCode = failures.length ? 1 : 0;
