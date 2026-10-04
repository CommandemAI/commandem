/* Actual shared helper controls, without network, browser permissions or quota. */
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const source = fs.readFileSync(require('node:path').join(__dirname, '../gallery/site.js'), 'utf8');
function fixture(fetch, clipboard, protocol = 'https:', clock = {setTimeout, clearTimeout}) {
  const status = {textContent: ''};
  const parent = {querySelector: () => status, appendChild() {}};
  const attributes = {};
  const button = {textContent: 'Copy', dataset: {}, closest: () => parent,
    setAttribute: (key, value) => {attributes[key] = value;},
    removeAttribute: key => {delete attributes[key];},
    getAttribute: key => attributes[key]};
  const window = {fetch, navigator: clipboard ? {clipboard} : {}, location: {protocol},
    setTimeout: clock.setTimeout, clearTimeout: clock.clearTimeout};
  vm.runInNewContext(source, {window, document: {readyState: 'loading', addEventListener() {}, getElementById: () => status}, AbortController});
  return {api: window.CommandemSite, status, button};
}
(async () => {
  const success = fixture(null, {writeText: async text => assert.equal(text, 'safe fixture')});
  await success.api.copy('safe fixture', success.button);
  assert.equal(success.button.textContent, 'Copied');
  assert.equal(success.button.dataset.copyState, 'success');
  assert.equal(success.button.getAttribute('aria-disabled'), undefined);
  for (const clipboard of [null, {writeText: async () => {throw Error('Denied');}}]) {
    const f = fixture(null, clipboard);
    await f.api.copy('safe fixture', f.button);
    assert.equal(f.button.textContent, 'Copy failed');
    assert.equal(f.button.dataset.copyState, 'error');
    assert.equal(f.button.getAttribute('aria-disabled'), undefined);
    assert.match(f.status.textContent, /manually/);
  }
  const timers = new Map();
  let timerID = 0;
  const clock = {setTimeout(callback) {timers.set(++timerID, callback); return timerID;},
    clearTimeout(id) {timers.delete(id);}};
  let writes = 0, resolveWrite;
  const repeated = fixture(null, {writeText: () => {writes++; return new Promise(resolve => {resolveWrite = resolve;});}}, 'https:', clock);
  repeated.button.textContent = 'Copy prompt template';
  const first = repeated.api.copy('safe fixture', repeated.button);
  assert.equal(repeated.button.textContent, 'Copying…');
  assert.equal(repeated.button.getAttribute('aria-disabled'), 'true');
  assert.equal(repeated.button.getAttribute('aria-busy'), 'true');
  assert.equal(repeated.button.dataset.copyState, 'pending');
  await repeated.api.copy('safe fixture', repeated.button);
  assert.equal(writes, 1, 'a pending click must not issue another clipboard write');
  resolveWrite(); await first;
  assert.equal(repeated.button.textContent, 'Copied');
  const oldTimer = timerID;
  const second = repeated.api.copy('safe fixture', repeated.button);
  assert.equal(timers.has(oldTimer), false, 'a new click cancels the earlier reset');
  resolveWrite(); await second;
  assert.equal(timers.size, 1);
  timers.get(timerID)(); timers.clear();
  assert.equal(repeated.button.textContent, 'Copy prompt template');
  assert.equal(repeated.button.dataset.copyState, undefined);
  assert.equal(repeated.status.textContent, '');
  let denied = true;
  const retry = fixture(null, {writeText: async () => {if (denied) throw Error('Denied');}}, 'https:', clock);
  await retry.api.copy('safe fixture', retry.button);
  assert.equal(retry.button.textContent, 'Copy failed');
  assert.equal(timers.size, 0, 'failure feedback persists until the next attempt');
  denied = false;
  await retry.api.copy('safe fixture', retry.button);
  assert.equal(retry.button.textContent, 'Copied');
  timers.get(timerID)(); timers.clear();
  assert.equal(retry.button.textContent, 'Copy');
  let calls = 0;
  const f = fixture(async url => {
    calls++; assert.equal(url, '/api/registry/v1/recipes');
    return {ok: true, json: async () => ({recipes: []})};
  });
  const result = await f.api.registry('/api/registry', ['/v1/recipes'], 10);
  assert.equal(result.length, 1); assert.match(f.status.textContent, /checked/);
  await f.api.registry('https://example.invalid', ['/v1/recipes'], 10);
  assert.equal(calls, 1); assert.match(f.status.textContent, /invalid registry/);
  const offline = fixture(() => {throw Error('Must not fetch');}, null, 'file:');
  await offline.api.registry('/api/registry', ['/v1/recipes'], 10);
  assert.match(offline.status.textContent, /Offline preview/);
  for (const fetch of [async () => ({ok: false}), async () => ({ok: true, json: async () => ({})}),
    () => new Promise(() => {}), async () => {throw Error('Offline');}]) {
    const failed = fixture(fetch);
    assert.equal((await failed.api.registry('/api/registry', ['/v1/recipes'], 10)).length, 1);
    assert.match(failed.status.textContent, /incomplete/);
  }
  const proxySource = fs.readFileSync(require('node:path').join(__dirname, '../functions/api/registry/[[path]].js'), 'utf8');
  const {onRequest} = await import('data:text/javascript;base64,' + Buffer.from(proxySource).toString('base64'));
  const originalFetch = global.fetch;
  try {
    let proxyCalls = 0;
    global.fetch = async (url, options) => {
      proxyCalls++; assert.equal(url, 'https://registry.commandem.app/v1/recipes');
      assert.equal(options.redirect, 'manual'); assert.ok(options.signal);
      return {ok: true, status: 200, json: async () => ({recipes: []})};
    };
    const context = (method, path) => ({request: {method}, params: {path}});
    assert.equal((await onRequest(context('POST', ['v1', 'recipes']))).status, 405);
    assert.equal((await onRequest(context('GET', ['admin']))).status, 404);
    assert.equal(proxyCalls, 0);
    assert.equal((await onRequest(context('GET', ['v1', 'recipes']))).status, 200);
    global.fetch = async () => {throw Error('Upstream error');};
    const unavailable = await onRequest(context('GET', ['v1', 'recipes']));
    assert.equal(unavailable.status, 502);
    assert.equal(unavailable.headers.get('cache-control'), 'no-store');
    assert.equal(unavailable.headers.get('x-commandem-registry-failure'), 'fetch_failed');
    assert.deepEqual(await unavailable.json(), {error: 'Community registry unavailable', reason: 'fetch_failed'});
    global.fetch = async () => ({ok:false, status:503});
    assert.equal((await onRequest(context('GET', ['v1', 'recipes']))).headers.get('x-commandem-registry-failure'), 'upstream_http_503');
    global.fetch = async () => ({ok:false, status:302});
    const redirectRejected = await onRequest(context('GET', ['v1', 'recipes']));
    assert.equal(redirectRejected.status, 502);
    assert.equal(redirectRejected.headers.get('x-commandem-registry-failure'), 'upstream_http_302');
    global.fetch = async () => ({ok:true, status:200, json:async()=>{throw Error('private upstream body');}});
    assert.equal((await onRequest(context('GET', ['v1', 'recipes']))).headers.get('x-commandem-registry-failure'), 'json_failed');
    global.fetch = async () => {throw new DOMException('private diagnostic', 'TimeoutError');};
    assert.equal((await onRequest(context('GET', ['v1', 'recipes']))).headers.get('x-commandem-registry-failure'), 'deadline');
  } finally {global.fetch = originalFetch;}
  console.log('site control tests passed: clipboard failure controls; registry deadline/config/schema/offline; read-only proxy allowlist/failure');
})().catch(error => {console.error(error); process.exitCode = 1;});
