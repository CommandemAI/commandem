'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const crypto = require('node:crypto');
const path = require('node:path');
const {parseArgs} = require('node:util');
const {values} = parseArgs({options: {caller: {type: 'string'}, observer: {type: 'string'}}});
const observerFile = values.observer ? path.resolve(values.observer) : path.join(__dirname, 'lib/runtime-error-observer.cjs');
const {createRuntimeErrorObserver} = require(observerFile);
const sourceFile = values.caller ? path.resolve(values.caller) : path.join(__dirname, 'check_site_interactions.cjs');
const source = fs.readFileSync(sourceFile, 'utf8');
const base = 'http://127.0.0.1:12345';
const declaredPageUrls = ['index', 'docs', 'journal', 'storefront', 'gallery', 'playground', 'guide-first-project'].map(page => base + '/' + page + '.html');
const makeObserver = () => createRuntimeErrorObserver({baseUrl: base, declaredPageUrls});
const canary = 'RAW_CANARY_7091_PRIVATE_TEXT_ID_PATH';
const log = (entry = {}) => ({sessionId: 'owned', method: 'Log.entryAdded', params: {entry: {source: 'network', level: 'error', ...entry}}});

let decoderMode;
function decoder() {
  const observer = makeObserver();
  const start = source.indexOf("  chrome.stdio[4].on('data',");
  const end = source.indexOf('\n  const call', start);
  assert.ok(start >= 0 && end > start);
  const original = source.slice(start, end);
  assert.equal(original.split('runtimeErrors.push(msg.method);').length, 2);
  const installedCalls = (original.match(/\berrorObserver\.record\s*\(/g) || []).length;
  assert.ok(installedCalls <= 1, 'handler must not record an error twice');
  // Integration mode executes the actual installed handler verbatim. The
  // preintegration branch is proposal qualification only, explicitly reported.
  decoderMode = installedCalls === 1 ? 'actual_handler' : 'proposal_injected_handler';
  const handler = installedCalls === 1 ? original : original.replace('runtimeErrors.push(msg.method);',
    '{ runtimeErrors.push(msg.method); errorObserver.record(msg, {phase}); }');
  let receive;
  const context = {chrome: {stdio: {4: {on(kind, fn) { assert.equal(kind, 'data'); receive = fn; }}}},
    buffer: '', session: 'owned', pending: new Map(), runtimeErrors: [], clearTimeout,
    cdpEvents: {dispatch() {}}, errorObserver: observer, phase: 'navigation'};
  vm.createContext(context); vm.runInContext(handler, context);
  return {observer, context, send(messages) { receive(Buffer.from(messages.map(value => JSON.stringify(value) + '\0').join(''))); }};
}
let passed = 0;
function test(id, body) { body(); passed++; console.log(JSON.stringify({id, verdict: 'PASS'})); }

test('actual_decoder_known_log_fact_and_unchanged_assertion', () => {
  const d = decoder(); d.send([log({text: 'Failed net::ERR_ABORTED', url: declaredPageUrls[4]})]);
  assert.deepEqual(Array.from(d.context.runtimeErrors), ['Log.entryAdded']);
  assert.deepEqual(d.observer.snapshot().facts, [{order: 1, method: 'Log.entryAdded', source: 'network',
    level: 'error', netError: 'ERR_ABORTED', httpStatus: null, urlCategory: 'declared_page', assetKind: 'other', sameOriginFaviconIco: false, phase: 'navigation'}]);
  const assertion = source.split('\n').find(line => line.includes("if(!observe && runtimeErrors.length) throw Error(page+': browser errors '"));
  assert.ok(assertion); d.context.observe = false; d.context.page = 'gallery';
  assert.throws(() => vm.runInContext(assertion, d.context), /gallery: browser errors Log\.entryAdded/);
});
test('all_original_error_kinds_and_repeats_retained', () => {
  const d = decoder(); d.send([log({text: 'net::ERR_FILE_NOT_FOUND'}),
    {sessionId: 'owned', method: 'Runtime.exceptionThrown', params: {exceptionDetails: {text: canary}}},
    {sessionId: 'owned', method: 'Runtime.consoleAPICalled', params: {type: 'error', args: [{value: canary}]}}, log()]);
  assert.deepEqual(Array.from(d.context.runtimeErrors), ['Log.entryAdded', 'Runtime.exceptionThrown', 'Runtime.consoleAPICalled', 'Log.entryAdded']);
  const snapshot = d.observer.snapshot(); assert.equal(snapshot.totalSeen, 4);
  assert.deepEqual(snapshot.facts.map(f => f.method), Array.from(d.context.runtimeErrors));
  assert.equal(snapshot.facts[0].netError, 'ERR_FILE_NOT_FOUND');
  assert.equal(snapshot.facts[1].netError, 'unknown'); assert.equal(snapshot.facts[2].level, 'error');
});
test('bounded64_explicit_loss_original_collector65', () => {
  const d = decoder(); d.send(Array.from({length: 65}, () => log({text: canary})));
  const s = d.observer.snapshot(); assert.equal(d.context.runtimeErrors.length, 65);
  assert.equal(s.totalSeen, 65); assert.equal(s.retained, 64); assert.equal(s.dropped, 1); assert.equal(s.truncated, true);
  assert.deepEqual(s.facts.map(f => f.order), Array.from({length: 64}, (_, i) => i + 1));
});
test('raw_canaries_absent_from_export', () => {
  const o = makeObserver();
  o.record(log({text: canary + ' net::ERR_ABORTED', url: base + '/' + canary + '.js', requestId: canary,
    source: canary, level: canary}), {phase: canary});
  o.record({method: canary, params: {entry: {text: canary}, exceptionDetails: {text: canary}}});
  const s = o.snapshot(), serialized = JSON.stringify(s);
  assert.ok(!serialized.includes(canary)); assert.ok(!serialized.includes(base));
  assert.equal(s.facts[0].urlCategory, 'asset'); assert.equal(s.facts[0].source, 'unknown');
  assert.equal(s.facts[0].level, 'unknown'); assert.equal(s.facts[0].phase, 'unknown'); assert.equal(s.facts[1].method, 'unknown');
});
test('generic_malformed_ambiguous_code_unknown', () => {
  const o = makeObserver();
  for (const text of ['permission denied', 'Failed to load resource', 'net::ERR_UNKNOWN_CANARY', 'net::ERR_ABORTED net::ERR_FAILED', null, {}]) {
    o.record(log({text}));
  }
  o.record(null); o.record({method: 'Log.entryAdded', params: {entry: null}});
  const s = o.snapshot(); assert.equal(s.totalSeen, 8);
  assert.ok(s.facts.every(f => f.netError === 'unknown'));
  assert.equal(s.facts[6].method, 'unknown'); assert.equal(s.facts[7].source, 'unknown');
  assert.equal(s.facts[7].level, 'unknown');
});
test('original_predicate_excludes_foreign_and_nonerrors', () => {
  const d = decoder(); d.send([{...log(), sessionId: 'foreign'}, log({level: 'warning'}),
    {sessionId: 'owned', method: 'Runtime.consoleAPICalled', params: {type: 'log'}}, {id: 99, result: {value: canary}}]);
  assert.equal(d.context.runtimeErrors.length, 0); assert.equal(d.observer.snapshot().totalSeen, 0);
});
test('url_categories_and_phase_enums', () => {
  const o = makeObserver();
  const cases = [[declaredPageUrls[0], 'declared_page'], [declaredPageUrls[0] + '#fragment', 'other'],
    [base + '/site.js', 'asset'], [base + '/unlisted.html', 'other'], ['https://elsewhere.invalid/site.js', 'other'],
    [undefined, 'unknown'], ['not a url', 'unknown'], ['file:///private/canary.js', 'unknown']];
  const phases = ['startup', 'navigation', 'inspection', 'cleanup', 'unknown', 'unrecognized', null, {}];
  cases.forEach(([url], i) => o.record(log({url}), {phase: phases[i]}));
  const facts = o.snapshot().facts;
  assert.deepEqual(facts.map(f => f.urlCategory), cases.map(c => c[1]));
  assert.deepEqual(facts.map(f => f.phase), ['startup', 'navigation', 'inspection', 'cleanup', 'unknown', 'unknown', 'unknown', 'unknown']);
});
test('reset_and_snapshot_copy', () => {
  const o = makeObserver(); o.record(log()); const first = o.snapshot(); first.facts[0].method = canary; first.facts.push({text: canary});
  assert.equal(o.snapshot().facts.length, 1); assert.equal(o.snapshot().facts[0].method, 'Log.entryAdded');
  o.reset(); assert.deepEqual(o.snapshot(), {totalSeen: 0, retained: 0, dropped: 0, truncated: false, facts: []});
  o.record(log()); assert.equal(o.snapshot().facts[0].order, 1);
});

test('http404_icon_and_script_original_assertion_unchanged', () => {
  const d = decoder();
  d.send([log({text: 'Failed to load resource: the server responded with a status of 404 (Not Found)', url: base + '/favicon.ico'}),
    log({text: 'Failed to load resource: the server responded with a status of 404 (Not Found)', url: base + '/site.js'})]);
  const facts = d.observer.snapshot().facts;
  assert.deepEqual(facts.map(f => [f.httpStatus, f.assetKind, f.netError]), [[404, 'icon', 'unknown'], [404, 'script', 'unknown']]);
  assert.equal(d.context.runtimeErrors.length, 2);
  const assertion = source.split('\n').find(line => line.includes("if(!observe && runtimeErrors.length) throw Error(page+': browser errors '"));
  d.context.observe = false; d.context.page = 'gallery';
  assert.throws(() => vm.runInContext(assertion, d.context), /gallery: browser errors Log\.entryAdded, Log\.entryAdded/);
});
test('asset_kind_closed_suffix_vocabulary', () => {
  const o = makeObserver();
  const rows = [['a.js', 'script'], ['a.mjs', 'script'], ['a.css', 'style'], ['a.ico', 'icon'],
    ['favicon.png', 'image'], ['a.svg', 'image'], ['a.woff2', 'font'], ['a.ttf', 'font'],
    ['a.js.map', 'source_map'], ['a.html', 'other']];
  for (const [leaf] of rows) o.record(log({url: base + '/' + leaf}));
  o.record(log({url: 'bad-url'}));
  assert.deepEqual(o.snapshot().facts.map(f => f.assetKind), [...rows.map(row => row[1]), 'unknown']);
});
test('status_strict_single_token_and_ambiguous_net_codes', () => {
  const o = makeObserver(); const prefix = 'server responded with a status of ';
  const rows = [[prefix + '100', 100], [prefix + '599', 599], [prefix + '99', null], [prefix + '600', null],
    [prefix + '4040', null], [prefix + '404.5', null], [prefix + '404_CANARY', null], ['HTTP 404', null],
    [prefix + '404 ' + prefix + '404', null], [prefix + '404 ' + prefix + '500', null],
    [prefix + 'unknown ' + prefix + '404', null]];
  for (const [text] of rows) o.record(log({text}));
  o.record(log({text: 'net::ERR_ABORTED net::ERR_FILE_NOT_FOUND'}));
  assert.deepEqual(o.snapshot().facts.slice(0, rows.length).map(f => f.httpStatus), rows.map(row => row[1]));
  assert.equal(o.snapshot().facts.at(-1).netError, 'unknown');
});
test('inspection_boundaries_and_overlong_canary_count_preserved', () => {
  const d = decoder();
  const prefix = 'net::ERR_ABORTED server responded with a status of 404 ';
  const text4096 = prefix + 'x'.repeat(4096 - prefix.length);
  const urlPrefix = base + '/';
  const url2048 = urlPrefix + 'x'.repeat(2048 - urlPrefix.length - 3) + '.js';
  assert.equal(text4096.length, 4096); assert.equal(url2048.length, 2048);
  d.send([log({text: text4096, url: url2048}),
    log({text: prefix + canary + 'x'.repeat(4097 - prefix.length - canary.length),
      url: urlPrefix + canary + 'x'.repeat(2049 - urlPrefix.length - canary.length - 3) + '.js'})]);
  const s = d.observer.snapshot(); assert.equal(s.totalSeen, 2); assert.equal(d.context.runtimeErrors.length, 2);
  assert.deepEqual(s.facts.map(f => [f.netError, f.httpStatus, f.urlCategory, f.assetKind]),
    [['ERR_ABORTED', 404, 'asset', 'script'], ['unknown', null, 'unknown', 'unknown']]);
  assert.ok(!JSON.stringify(s).includes(canary)); assert.ok(!JSON.stringify(s).includes(urlPrefix));
});

test('default_icon_identity_exact_vs_other_icon', () => {
  const d = decoder();
  d.send([log({url: base + '/favicon.ico', text: 'server responded with a status of 404 (Not Found)'}),
    log({url: base + '/other.ico', text: 'server responded with a status of 404 (Not Found)'})]);
  const facts = d.observer.snapshot().facts;
  assert.deepEqual(facts.map(f => [f.sameOriginFaviconIco, f.assetKind, f.httpStatus]), [[true, 'icon', 404], [false, 'icon', 404]]);
  assert.equal(d.context.runtimeErrors.length, 2);
});
test('default_icon_identity_origin_query_hash_and_path_opposites', () => {
  const o = makeObserver();
  const urls = ['https://elsewhere.invalid/favicon.ico', 'http://127.0.0.1:54321/favicon.ico', 'https://127.0.0.1:12345/favicon.ico',
    base + '/favicon.ico?v=1', base + '/favicon.ico#x', base + '/favicon.ico?', base + '/favicon.ico#',
    base + '/FAVICON.ICO', base + '/%66avicon.ico', base + '/icons/favicon.ico', base + '//favicon.ico'];
  for (const url of urls) o.record(log({url}));
  assert.ok(o.snapshot().facts.every(f => f.sameOriginFaviconIco === false));
});
test('default_icon_identity_malformed_overlong_canary_and_assertion', () => {
  const d = decoder();
  const urls = [undefined, 'bad url', null, {}, 'http://user:password@127.0.0.1:12345/favicon.ico',
    base + '/' + canary + 'x'.repeat(2050) + '.ico', base + '/' + canary + '.ico'];
  d.send(urls.map(url => log({url, text: canary, requestId: canary})));
  const snapshot = d.observer.snapshot();
  assert.equal(d.context.runtimeErrors.length, urls.length);
  assert.equal(snapshot.totalSeen, urls.length);
  assert.ok(snapshot.facts.every(f => f.sameOriginFaviconIco === false));
  const serialized = JSON.stringify(snapshot); assert.ok(!serialized.includes(canary)); assert.ok(!serialized.includes(base));
  const assertion = source.split('\n').find(line => line.includes("if(!observe && runtimeErrors.length) throw Error(page+': browser errors '"));
  d.context.observe = false; d.context.page = 'gallery';
  assert.throws(() => vm.runInContext(assertion, d.context), /gallery: browser errors Log\.entryAdded/);
});

console.log(JSON.stringify({summary: {controls: passed, pass: passed, fail: 0},
  decoderMode, scope: 'synthetic Node VM decoder only; no browser/native/network or permission evidence',
  sourcePins: {'scripts/check_site_interactions.cjs': crypto.createHash('sha256').update(source).digest('hex'),
    'scripts/lib/runtime-error-observer.cjs': crypto.createHash('sha256').update(fs.readFileSync(observerFile)).digest('hex')}}));
