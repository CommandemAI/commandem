#!/usr/bin/env node
'use strict';
// Fake CDP/time only. Never imports either executable browser client.
const assert = require('node:assert/strict');
const vm = require('node:vm');
const fs = require('node:fs');
const path = require('node:path');
const {createCdpEventTap, createNavigationGate, siteNavigationPlan, READY_EXPRESSION} = require('./lib/cdp-navigation.cjs');
const BASE = 'http://127.0.0.1:12345';
function deferred() { let resolve; const promise = new Promise(r => { resolve = r; }); return {promise, resolve}; }
async function flush() { for (let i = 0; i < 24; i++) await Promise.resolve(); }
function fixture(options = {}) {
  const events = createCdpEventTap(), timers = new Map(), calls = [], delays = [];
  let time = 0, timer = 0;
  const state = {frameId: 'main', loader: 'L0', href: BASE + '/storefront.html', complete: true, nav: true};
  const f = {events, state, calls, delays, worlds: new Map(), navigationCount: 0};
  f.advance = ms => { time += ms; for (const [id, t] of [...timers]) if (t.at <= time) { timers.delete(id); t.callback(); } };
  const clock = {now: () => time, schedule(callback, ms) { const id = ++timer; timers.set(id, {at: time + ms, callback}); return () => timers.delete(id); }};
  f.emit = (method, params, sessionId = 'session') => events.dispatch({method, params, sessionId});
  f.commit = (loader = 'L1', href = f.plan.terminalUrl, {session = 'session', frameId = 'main', unreachableUrl} = {}) => {
    if (session === 'session' && frameId === 'main') Object.assign(state, {loader, href});
    const parsed = new URL(href);
    f.emit('Page.frameNavigated', {frame: {id: frameId, loaderId: loader, url: parsed.origin + parsed.pathname + parsed.search,
      ...(parsed.hash ? {urlFragment: parsed.hash} : {}), ...(unreachableUrl ? {unreachableUrl} : {})}}, session);
  };
  f.fragment = (href, navigationType = 'fragment', frameId = 'main') => {
    if (frameId === 'main') state.href = href;
    f.emit('Page.navigatedWithinDocument', {frameId, url: href, navigationType});
  };
  f.context = (params, overrides = {}) => {
    const context = {id: 7, name: params.worldName, uniqueId: 'W-' + state.loader, auxData: {frameId: state.frameId}, ...overrides};
    if (context.uniqueId) f.worlds.set(context.uniqueId, context);
    f.emit('Runtime.executionContextCreated', {context});
  };
  const call = async (method, params, sid) => {
    calls.push({method, params, sid});
    assert.equal(sid, 'session');
    if (options.call) { const custom = await options.call(method, params, f); if (custom !== undefined) return custom; }
    switch (method) {
      case 'Page.getFrameTree': {
        const parsed = new URL(state.href);
        return {frameTree: {frame: {id: state.frameId, loaderId: state.loader, url: parsed.origin + parsed.pathname + parsed.search,
          ...(parsed.hash ? {urlFragment: parsed.hash} : {})}}};
      }
      case 'Page.navigate':
        f.navigationCount++;
        assert.equal(params.frameId, 'main'); assert.equal(params.url, f.plan.requestUrl);
        if (options.onNavigate) return options.onNavigate(f, params);
        f.commit(); return {frameId: 'main', loaderId: 'L1'};
      case 'Page.createIsolatedWorld':
        assert.deepEqual(Object.keys(params).sort(), ['frameId', 'worldName']);
        assert.equal(params.frameId, 'main');
        if (options.onWorld) return options.onWorld(f, params);
        f.context(params); return {executionContextId: 7};
      case 'Runtime.evaluate': {
        assert.equal(params.expression, READY_EXPRESSION);
        assert.equal(typeof params.uniqueContextId, 'string');
        assert.equal(params.contextId, undefined); assert.equal(params.uniqueContextId, 'W-' + state.loader);
        assert.ok(f.worlds.has(params.uniqueContextId), 'evaluation must name a delivered unique context');
        if (options.onEvaluate) { const custom = await options.onEvaluate(f, params); if (custom !== undefined) return custom; }
        const value = vm.runInNewContext(params.expression, {location: {href: state.href}, document: {
          readyState: state.complete ? 'complete' : 'loading', querySelector(selector) { assert.equal(selector, 'nav.home-nav'); return state.nav ? {} : null; }
        }}, {timeout: 50});
        return {result: {value}};
      }
      default: throw Error('unexpected fake command ' + method);
    }
  };
  f.gate = createNavigationGate({call, events, getSessionId: () => 'session', clock, worldName: 'owned-test-world',
    delay: async ms => { delays.push(ms); if (options.onDelay) await options.onDelay(f, ms); f.advance(ms); }});
  f.plan = siteNavigationPlan({base: BASE, page: 'docs.html'});
  f.run = plan => { if (plan) f.plan = plan; return f.gate.navigate(f.plan); };
  f.count = method => calls.filter(c => c.method === method).length;
  f.close = () => { f.gate.dispose(); assert.equal(events.listenerCount, 0); assert.equal(timers.size, 0); };
  return f;
}
const results = [];
const selectedControl = process.argv.find(x => x.startsWith('--control='))?.slice('--control='.length);
async function test(id, body) {
  if (selectedControl && selectedControl !== id) return;
  const fixtures = [];
  const make = options => { const f = fixture(options); fixtures.push(f); return f; };
  try { await body(make); results.push({id, verdict: 'PASS'}); console.log(JSON.stringify(results.at(-1))); }
  finally { fixtures.forEach(f => f.close()); }
}
async function refuses(promise, reason) {
  let error;
  try { await promise; } catch (e) { error = e; }
  assert.ok(error, 'known-bad input unexpectedly resolved');
  if (reason) assert.equal(error.reason, reason, error.message);
  assert.match(error.message, /^CDP navigation /);
  return error;
}
(async () => {
  await test('fresh_ack_then_commit', async make => {
    const f = make({onNavigate: () => ({frameId: 'main', loaderId: 'L1'}), onDelay(f) { if (!f.count('Page.createIsolatedWorld')) f.commit(); }});
    const result = await f.run(); assert.equal(result.kind, 'new_document'); assert.equal(result.uniqueContextId, 'W-L1');
    assert.equal(result.readinessChecks, 1); assert.equal(result.postSettleRevalidated, true); assert.equal(f.count('Runtime.evaluate'), 2); assert.equal(f.navigationCount, 1);
  });
  await test('fresh_commit_before_ack', async make => {
    const f = make(); const result = await f.run(); assert.equal(result.kind, 'new_document');
    assert.equal(f.count('Runtime.evaluate'), 2); assert.equal(f.navigationCount, 1);
  });
  await test('old_storefront_before_gallery', async make => {
    const f = make({onNavigate: () => ({frameId: 'main', loaderId: 'L1'})});
    await refuses(f.run(siteNavigationPlan({base: BASE, page: 'gallery', htmlSuffix: true})), 'commit_missing');
    assert.equal(f.delays.length, 100); assert.equal(f.count('Runtime.evaluate'), 0); assert.equal(f.count('Page.createIsolatedWorld'), 0);
    assert.equal(f.state.href, BASE + '/storefront.html'); assert.equal(f.state.complete && f.state.nav, true);
  });
  await test('replayed_old_commit', async make => {
    for (const after of [false, true]) {
      const f = make({onNavigate(f) { if (after) f.commit('L0'); return {frameId: 'main', loaderId: 'L1'}; }});
      if (!after) f.commit('L0');
      await refuses(f.run(), after ? 'unexpected_document' : 'commit_missing'); assert.equal(f.count('Runtime.evaluate'), 0);
    }
  });
  await test('wrong_session_or_frame', async make => {
    const f = make({onNavigate(f) { f.commit('L1', f.plan.terminalUrl, {session: 'foreign'}); f.commit('L1', f.plan.terminalUrl, {frameId: 'iframe'}); return {frameId: 'main', loaderId: 'L1'}; }});
    await refuses(f.run(), 'commit_missing'); assert.equal(f.count('Runtime.evaluate'), 0);
  });
  await test('navigation_failed_or_download', async make => {
    for (const reply of [{errorText: 'private arbitrary URL/content'}, {isDownload: true}, {frameId: 'foreign'}, null]) {
      const f = make({onNavigate: () => reply}); const error = await refuses(f.run(), reply?.isDownload ? 'download' : 'navigation_failed');
      assert.equal(f.count('Runtime.evaluate'), 0); assert.ok(!error.message.includes('private'));
    }
  });
  await test('initial_loader_not_new', async make => {
    const f = make({onNavigate: () => ({frameId: 'main', loaderId: 'L0'})}); await refuses(f.run(), 'initial_loader_not_new'); assert.equal(f.count('Runtime.evaluate'), 0);
  });
  await test('alias_direct_server_commit', async make => {
    const f = make(); const r = await f.run(siteNavigationPlan({base: BASE, page: 'gallery', htmlSuffix: true}));
    assert.equal(r.kind, 'declared_alias'); assert.equal(r.initialLoader, 'L1'); assert.equal(r.terminalLoader, 'L1'); assert.equal(f.count('Runtime.evaluate'), 2);
  });
  await test('alias_meta_refresh_two_loaders', async make => {
    const f = make({onNavigate(f) { f.commit('L1', f.plan.requestUrl); f.commit('L2', f.plan.terminalUrl); return {frameId: 'main', loaderId: 'L1'}; }});
    const r = await f.run(siteNavigationPlan({base: BASE, page: 'gallery', htmlSuffix: true}));
    assert.equal(r.initialLoader, 'L1'); assert.equal(r.terminalLoader, 'L2'); assert.equal(r.kind, 'declared_alias');
    assert.ok(f.calls.filter(c => c.method === 'Runtime.evaluate').every(c => c.params.uniqueContextId === 'W-L2'));
  });
  await test('alias_wrong_destination', async make => {
    const f = make({onNavigate(f) { f.commit('L1', f.plan.requestUrl); f.commit('L2', BASE + '/docs.html'); return {frameId: 'main', loaderId: 'L1'}; }});
    await refuses(f.run(siteNavigationPlan({base: BASE, page: 'gallery', htmlSuffix: true})), 'unexpected_destination');
  });
  await test('undeclared_redirect', async make => {
    const f = make({onNavigate(f) { f.commit('L1', BASE + '/storefront.html'); return {frameId: 'main', loaderId: 'L1'}; }});
    await refuses(f.run(), 'unexpected_destination');
  });
  await test('alias_terminal_without_initial_anchor', async make => {
    const f = make({onNavigate(f) { f.commit('L2'); return {frameId: 'main', loaderId: 'L1'}; }});
    await refuses(f.run(siteNavigationPlan({base: BASE, page: 'gallery', htmlSuffix: true})), 'alias_anchor_missing');
  });
  await test('numeric_context_id_reuse', async make => {
    const f = make(); f.context({worldName: 'owned-test-world'}, {uniqueId: 'W-L0'});
    const r = await f.run(); assert.equal(r.uniqueContextId, 'W-L1');
    assert.ok(f.calls.filter(c => c.method === 'Runtime.evaluate').every(c => c.params.uniqueContextId === 'W-L1' && !('contextId' in c.params)));
  });
  await test('missing_unique_context_or_aux_frame', async make => {
    for (const variant of ['missing', 'aux', 'ambiguous', 'noevent']) {
      const f = make({onWorld(f, p) {
        if (variant !== 'noevent') f.context(p, variant === 'missing' ? {uniqueId: ''} : variant === 'aux' ? {auxData: {frameId: 'iframe'}} : {});
        if (variant === 'ambiguous') f.context(p, {uniqueId: 'OTHER'});
        return {executionContextId: 7};
      }});
      await refuses(f.run(), variant === 'noevent' ? 'context_missing' : 'unsupported_document_binding'); assert.equal(f.count('Runtime.evaluate'), 0);
    }
  });
  await test('world_created_for_changed_loader', async make => {
    const f = make({onWorld(f, p) { f.context(p); f.commit('L2'); return {executionContextId: 7}; }});
    await refuses(f.run(), 'document_superseded'); assert.equal(f.count('Runtime.evaluate'), 0);
  });
  await test('context_destroyed_during_evaluate', async make => {
    for (const method of ['Runtime.executionContextDestroyed', 'Runtime.executionContextsCleared']) {
      const f = make({onEvaluate(f) { f.emit(method, {executionContextId: 7, executionContextUniqueId: 'W-L1'}); return {result: {value: {href: f.state.href, complete: true, siteNavigation: true}}}; }});
      await refuses(f.run(), 'context_retired'); assert.equal(f.count('Runtime.evaluate'), 1);
    }
  });
  await test('superseded_during_settle', async make => {
    const f = make({onDelay(f, ms) { if (ms === 400) f.commit('L2'); }});
    await refuses(f.run(), 'superseded_during_settle'); assert.equal(f.count('Runtime.evaluate'), 1); assert.equal(f.navigationCount, 1);
  });
  await test('owned_fragment_return', async make => {
    for (const beforeAck of [true, false]) {
      let fragment = false;
      const f = make({onNavigate(f) {
        if (!fragment) { f.commit(); return {frameId: 'main', loaderId: 'L1'}; }
        if (beforeAck) f.fragment(f.plan.requestUrl); return {frameId: 'main'};
      }, onDelay(f, ms) { if (fragment && !beforeAck && ms === 80) f.fragment(f.plan.requestUrl); }});
      await f.run(); const createCount = f.count('Page.createIsolatedWorld');
      f.fragment(BASE + '/docs.html#main'); fragment = true;
      const r = await f.run(); assert.equal(r.kind, 'same_document_fragment'); assert.equal(r.terminalLoader, 'L1'); assert.equal(r.uniqueContextId, 'W-L1');
      assert.equal(f.count('Page.createIsolatedWorld'), createCount); assert.equal(r.readinessChecks, 1);
    }
  });
  await test('fragment_event_before_dispatch', async make => {
    let fragment = false;
    const f = make({onNavigate(f) { if (!fragment) { f.commit(); return {frameId: 'main', loaderId: 'L1'}; } return {frameId: 'main'}; }});
    await f.run(); f.fragment(BASE + '/docs.html#main'); fragment = true;
    // This pre-fence event is stale; preserve differing current href for admission.
    f.emit('Page.navigatedWithinDocument', {frameId: 'main', url: BASE + '/docs.html', navigationType: 'fragment'});
    await refuses(f.run(), 'same_document_event_missing');
  });
  await test('fragment_unowned_wrong_or_history', async make => {
    for (const kind of ['unowned', 'disabled', 'frame', 'history', 'query', 'path', 'origin', 'retired']) {
      let fragment = false;
      const f = make({onNavigate(f) {
        if (!fragment && kind !== 'unowned') { f.commit(); return {frameId: 'main', loaderId: 'L1'}; }
        f.fragment(f.plan.requestUrl, kind === 'history' ? 'historyApi' : 'fragment', kind === 'frame' ? 'iframe' : 'main'); return {frameId: 'main'};
      }});
      if (kind !== 'unowned') await f.run(); fragment = true;
      f.state.href = BASE + '/docs.html#main';
      if (kind === 'query') f.state.href = BASE + '/docs.html?q=x#main';
      if (kind === 'path') f.state.href = BASE + '/other.html#main';
      if (kind === 'origin') f.state.href = 'http://127.0.0.1:9999/docs.html#main';
      if (kind === 'retired') f.emit('Runtime.executionContextsCleared', {});
      if (kind === 'disabled') f.plan = {...f.plan, mode: 'new_document'};
      await refuses(f.run(), ['frame', 'history'].includes(kind) ? 'same_document_event_missing' : 'no_document_transition');
    }
  });
  await test('same_url_no_transition', async make => {
    let again = false;
    const f = make({onNavigate(f) { if (!again) { f.commit(); return {frameId: 'main', loaderId: 'L1'}; } return {frameId: 'main'}; }});
    await f.run(); again = true; await refuses(f.run(), 'no_document_transition'); assert.equal(f.navigationCount, 2);
  });
  await test('handbook_navigation_expression', async () => {
    const evaluate = selector => vm.runInNewContext(READY_EXPRESSION, {
      location: {href: BASE + '/docs'},
      document: {readyState: 'complete', querySelector: query =>
        query.split(',').some(part => part.trim() === selector) ? {} : null},
    }).siteNavigation;
    assert.equal(evaluate('nav.home-nav'), true, 'the handbook navigation must qualify');
    assert.equal(evaluate('nav.unrelated'), false, 'an unrelated nav must not qualify');
  });
  await test('readiness_exhausted', async make => {
    const f = make(); f.state.complete = false; await refuses(f.run(), 'readiness_exhausted');
    assert.equal(f.count('Runtime.evaluate'), 100); assert.deepEqual(f.delays, Array(100).fill(80));
  });
  await test('live_clean_route_policy', async make => {
    const plan = siteNavigationPlan({base: 'https://commandem.ai', page: 'gallery', htmlSuffix: true, live: true});
    assert.equal(plan.requestUrl, 'https://commandem.ai/gallery.html'); assert.equal(plan.terminalUrl, 'https://commandem.ai/storefront');
    const f = make(); const r = await f.run(plan); assert.equal(r.kind, 'declared_alias');
    for (const wrong of ['https://other.invalid/storefront', 'https://commandem.ai:123/storefront', 'https://commandem.ai/storefront?x=1', 'https://commandem.ai/storefront#x', 'https://commandem.ai/storefront.html']) {
      const bad = make({onNavigate(f) { f.commit('L1', wrong); return {frameId: 'main', loaderId: 'L1'}; }});
      await refuses(bad.run(plan));
    }
    assert.equal(siteNavigationPlan({base: 'https://commandem.ai', page: 'index', htmlSuffix: true, live: true}).terminalUrl, 'https://commandem.ai/');
    assert.throws(() => siteNavigationPlan({base: BASE, page: '../docs'}), e => e.reason === 'invalid_plan');
  });
  await test('deadline_late_reply', async make => {
    const late = deferred();
    const f = make({onNavigate: () => late.promise}); const waiting = f.run(); await flush();
    assert.equal(f.navigationCount, 1); f.advance(8400); await refuses(waiting, 'deadline');
    late.resolve({frameId: 'main', loaderId: 'L1'}); f.commit(); await flush();
    await refuses(f.run(), 'controller_retired'); assert.equal(f.navigationCount, 1); assert.equal(f.count('Runtime.evaluate'), 0);
  });
  await test('cancel_dispose_transport_close', async make => {
    for (const operation of ['cancel', 'dispose', 'transport']) {
      const late = deferred(); const f = make({onNavigate: () => late.promise}); const controller = new AbortController();
      const waiting = f.gate.navigate(f.plan, {signal: controller.signal}); await flush(); assert.equal(f.navigationCount, 1);
      if (operation === 'cancel') controller.abort(); else if (operation === 'dispose') f.gate.dispose(); else f.gate.transportClosed();
      await refuses(waiting, operation === 'cancel' ? 'cancelled' : operation === 'dispose' ? 'disposed' : 'transport_closed');
      late.resolve({frameId: 'main', loaderId: 'L1'}); f.commit(); await flush();
      await refuses(f.run(), 'controller_retired'); assert.equal(f.count('Runtime.evaluate'), 0);
    }
  });
  await test('busy_and_buffer_bound', async make => {
    const late = deferred(); const f = make({onNavigate: () => late.promise}); const first = f.run(); await flush();
    await refuses(f.run(), 'busy'); assert.equal(f.navigationCount, 1); f.gate.transportClosed(); await refuses(first, 'transport_closed'); late.resolve({});
    const overflowing = make({onNavigate(f) { for (let i = 0; i < 65; i++) f.emit('Runtime.executionContextsCleared', {}); return {frameId: 'main', loaderId: 'L1'}; }});
    await refuses(overflowing.run(), 'event_buffer_exhausted'); assert.equal(overflowing.count('Runtime.evaluate'), 0);
    const tap = createCdpEventTap(); const seen = []; tap.subscribe(() => { throw Error('observer only'); }); tap.subscribe((_, seq) => seen.push(seq)); tap.dispatch({id: 1}); assert.deepEqual(seen, [1]);
  });
  await test('post_settle_readiness_revalidation', async make => {
    const f = make({onDelay(f, ms) { if (ms === 400) f.state.complete = false; }});
    await refuses(f.run(), 'superseded_during_settle');
    assert.equal(f.count('Runtime.evaluate'), 2, 'post-settle readiness is a separate delivered read');
    assert.equal(f.navigationCount, 1);
  });
  await test('existing_callers_delegate_without_browser', async () => {
    for (const [file, interactions] of [['check_docs_findability.cjs', false], ['check_site_interactions.cjs', true]]) {
      const source = fs.readFileSync(path.join(__dirname, file), 'utf8');
      const start = source.indexOf('  const navigate = async ');
      const end = source.indexOf('\n  };', start) + 5;
      assert.ok(start >= 0 && end > start);
      const calls = [], plans = [];
      const context = {base: BASE, live: false, runtimeErrors: ['old'], siteNavigationPlan,
        phase: 'startup', errorObserver: {reset() {}},
        call: async (method, params) => calls.push({method, params}),
        navigationGate: {navigate: async plan => { plans.push(plan); return {ownedNavigation: true}; }}};
      vm.createContext(context);
      vm.runInContext(source.slice(start, end) + '\n globalThis.runWrapper = navigate;', context);
      const result = interactions ? await context.runWrapper('gallery', 'dark', 390) : await context.runWrapper('docs.html');
      assert.equal(result.ownedNavigation, true); assert.equal(context.runtimeErrors.length, 0); assert.equal(plans.length, 1);
      assert.equal(plans[0].maxChecks, 100); assert.equal(plans[0].intervalMs, interactions ? 100 : 80);
      assert.equal(plans[0].settleMs, interactions ? 500 : 400);
      assert.equal(calls.length, interactions ? 2 : 0);
      if (interactions) { assert.equal(calls[0].method, 'Emulation.setDeviceMetricsOverride'); assert.equal(calls[0].params.width, 390); assert.equal(calls[1].method, 'Emulation.setEmulatedMedia'); }
      // Execute the exact existing message decoder with a fake pipe. The shared
      // tap must see the event before the existing pending response resolves.
      const trace = [], tap = createCdpEventTap(); tap.subscribe(msg => trace.push(msg.method || 'tap-response'));
      let receive; const pending = new Map([[17, {resolve: () => trace.push('resolved'), reject: () => trace.push('rejected'), timer: null}]]);
      const decoderContext = {chrome: {stdio: {4: {on: (kind, fn) => { assert.equal(kind, 'data'); receive = fn; }}}},
        buffer: '', session: 'session', runtimeErrors: [], pending, clearTimeout() {}, cdpEvents: tap};
      const decoderStart = source.indexOf("  chrome.stdio[4].on('data',");
      const decoderEnd = source.indexOf('\n  const call', decoderStart);
      assert.ok(decoderStart > 0 && decoderEnd > decoderStart);
      vm.runInNewContext(source.slice(decoderStart, decoderEnd), decoderContext);
      const frame = {sessionId: 'session', method: 'Page.frameNavigated', params: {frame: {id: 'main', loaderId: 'L1'}}};
      receive(Buffer.from(JSON.stringify(frame) + '\0' + JSON.stringify({id: 17, result: {}}) + '\0'));
      assert.deepEqual(trace, ['Page.frameNavigated', 'tap-response', 'resolved']); assert.equal(pending.size, 0);
      assert.ok(source.indexOf('navigationGate = createNavigationGate') < source.indexOf("await call('Page.enable')"));
      assert.equal((source.match(/cdpEvents\.dispatch\(msg\)/g) || []).length, 1);
      assert.ok(source.includes('navigationGate?.transportClosed()')); assert.ok(source.includes('navigationGate?.dispose()'));
    }
  });
  await test('existing_navigate_compatibility_eight_inputs', async make => {
    const cases = [['check_docs_findability.cjs', false, 'healthy'], ['check_docs_findability.cjs', false, 'exhausted'],
      ['check_docs_findability.cjs', false, 'wrong_document'], ['check_site_interactions.cjs', true, 'healthy'],
      ['check_site_interactions.cjs', true, 'exhausted'], ['check_site_interactions.cjs', true, 'wrong_document'],
      ['check_site_interactions.cjs', true, 'old_alias'], ['check_site_interactions.cjs', true, 'fresh_alias']];
    for (const [file, interactions, kind] of cases) {
      const f = make({onNavigate(f) {
        if (kind !== 'old_alias') f.commit('L1', kind === 'wrong_document' ? BASE + '/old-docs-copy.html' : f.plan.terminalUrl);
        return {frameId: 'main', loaderId: 'L1'};
      }});
      if (kind === 'exhausted') f.state.complete = false;
      const source = fs.readFileSync(path.join(__dirname, file), 'utf8');
      const start = source.indexOf('  const navigate = async '), end = source.indexOf('\n  };', start) + 5;
      const emulation = [];
      const context = {base: BASE, live: false, runtimeErrors: ['old'], siteNavigationPlan,
        phase: 'startup', errorObserver: {reset() {}},
        call: async method => emulation.push(method), navigationGate: {navigate: plan => f.run(plan)}};
      vm.createContext(context); vm.runInContext(source.slice(start, end) + '\n globalThis.runWrapper = navigate;', context);
      const page = kind.endsWith('alias') ? 'gallery' : interactions ? 'docs' : 'docs.html';
      const result = interactions ? context.runWrapper(page, 'dark', 1280) : context.runWrapper(page);
      if (['healthy', 'fresh_alias'].includes(kind)) {
        const value = await result; assert.equal(value.readinessChecks, 1); assert.equal(f.count('Runtime.evaluate'), 2);
      } else {
        await refuses(result, kind === 'exhausted' ? 'readiness_exhausted' : kind === 'old_alias' ? 'commit_missing' : 'unexpected_destination');
        assert.equal(f.count('Runtime.evaluate'), kind === 'exhausted' ? 100 : 0);
      }
      assert.equal(f.navigationCount, 1); assert.equal(emulation.length, interactions ? 2 : 0);
    }
  });

  await test('alias_same_loader_after_anchor', async make => {
    const trace = [];
    const f = make({onNavigate(f) {
      trace.push({kind:'anchor', loader:'L1', href:f.plan.requestUrl}); f.commit('L1', f.plan.requestUrl);
      trace.push({kind:'terminal', loader:'L1', href:f.plan.terminalUrl}); f.commit('L1', f.plan.terminalUrl);
      return {frameId:'main', loaderId:'L1'};
    }});
    try { await refuses(f.run(siteNavigationPlan({base:BASE, page:'gallery', htmlSuffix:true}))); }
    finally { console.log(JSON.stringify({treatment:'alias_same_loader_after_anchor', trace, navigations:f.navigationCount, evaluations:f.count('Runtime.evaluate'), isolatedWorlds:f.count('Page.createIsolatedWorld'), finalLoader:f.state.loader, finalHref:f.state.href})); }
  });
  await test('fragment_then_history_before_ack', async make => {
    let fragment = false; const trace = [];
    const f = make({onNavigate(f) {
      if (!fragment) { f.commit(); return {frameId:'main', loaderId:'L1'}; }
      trace.push({type:'fragment', href:f.plan.requestUrl}); f.fragment(f.plan.requestUrl);
      trace.push({type:'historyApi', href:f.plan.requestUrl}); f.fragment(f.plan.requestUrl, 'historyApi');
      return {frameId:'main'};
    }});
    await f.run(); f.fragment(BASE + '/docs.html#main'); fragment = true;
    const before = {navigations:f.navigationCount,evaluations:f.count('Runtime.evaluate'),isolatedWorlds:f.count('Page.createIsolatedWorld')};
    try { await refuses(f.run()); }
    finally { console.log(JSON.stringify({treatment:'fragment_then_history_before_ack', trace, before, after:{navigations:f.navigationCount,evaluations:f.count('Runtime.evaluate'),isolatedWorlds:f.count('Page.createIsolatedWorld')}, finalLoader:f.state.loader, finalHref:f.state.href})); }
  });

  assert.equal(results.length, selectedControl ? 1 : 32);
  console.log(JSON.stringify({summary: {controls: results.length, pass: results.length, fail: 0}, scope: 'fake CDP/clock only; no browser, network or permission evidence'}));
})().catch(error => { console.error(error.stack); process.exitCode = 1; });
