'use strict';
// Document ownership for the two site QA clients. No transport or browser I/O.
const {performance} = require('node:perf_hooks');
let controllerSequence = 0;
const READY_EXPRESSION = `({href:location.href,complete:document.readyState==='complete',siteNavigation:!!document.querySelector('nav.home-nav')})`;

function createCdpEventTap() {
  let sequence = 0;
  const listeners = new Set();
  return {
    get sequence() { return sequence; },
    get listenerCount() { return listeners.size; },
    dispatch(message) {
      const received = ++sequence;
      for (const listener of [...listeners]) {
        // Observers cannot interrupt the existing decoder/response resolver.
        try { listener(message, received); } catch { /* isolated observer */ }
      }
    },
    subscribe(listener) { listeners.add(listener); return () => listeners.delete(listener); }
  };
}

function url(value) {
  if (typeof value !== 'string') throw Error('invalid_plan');
  const parsed = new URL(value);
  if (!['http:', 'https:'].includes(parsed.protocol) || parsed.username || parsed.password || parsed.href !== value)
    throw Error('invalid_plan');
  return parsed;
}
function validatePlan(input) {
  try {
    const request = url(input.requestUrl), terminal = url(input.terminalUrl);
    if (request.origin !== terminal.origin || !/^[a-z0-9_.:-]{1,80}$/i.test(input.routeId) ||
        !['new_document', 'new_or_owned_fragment'].includes(input.mode) ||
        !Number.isInteger(input.maxChecks) || input.maxChecks < 1 || input.maxChecks > 100 ||
        ![80, 100].includes(input.intervalMs) || ![400, 500].includes(input.settleMs)) throw Error();
    let declaredAlias;
    if (input.declaredAlias) {
      const initial = input.declaredAlias.initialCommitUrls;
      if (input.declaredAlias.terminalUrl !== terminal.href || !Array.isArray(initial) || initial.length < 1 || initial.length > 2 ||
          !initial.includes(request.href) || new Set(initial).size !== initial.length || request.href === terminal.href ||
          initial.some(x => url(x).origin !== request.origin || x === terminal.href)) throw Error();
      declaredAlias = {initialCommitUrls: [...initial], terminalUrl: terminal.href};
    } else if (request.href !== terminal.href) {
      const cleanPath = request.pathname === '/index.html' ? '/' : request.pathname.replace(/\.html$/, '');
      if (!request.pathname.endsWith('.html') || terminal.pathname !== cleanPath ||
          request.search !== terminal.search || request.hash !== terminal.hash) throw Error();
    }
    return {...input, requestUrl: request.href, terminalUrl: terminal.href, declaredAlias};
  } catch { throw failure('invalid_plan', 'admission'); }
}

// The live clean URL representation is declared policy, not a runtime-discovered
// redirect allowlist. Its actual Cloudflare/browser behavior is a separate gate.
function siteNavigationPlan({base, page, live = false, htmlSuffix = false}) {
  try {
    const origin = url(base.endsWith('/') ? base : base + '/');
    if (origin.pathname !== '/' || origin.search || origin.hash ||
        typeof page !== 'string' || !/^[a-z0-9][a-z0-9-]*(?:\.html)?(?:#[a-z0-9_-]+)?$/i.test(page))
      throw failure('invalid_plan', 'admission');
    const [leaf, fragment] = page.split('#');
    const stem = leaf.replace(/\.html$/, '');
    const requestedLeaf = htmlSuffix && !leaf.endsWith('.html') ? leaf + '.html' : leaf;
    const requestUrl = new URL(requestedLeaf + (fragment ? '#' + fragment : ''), origin).href;
    const terminalLeaf = stem === 'gallery' ? 'storefront' : stem;
    const terminalPath = live ? (terminalLeaf === 'index' ? '' : terminalLeaf) : terminalLeaf + '.html';
    const terminalUrl = new URL(terminalPath + (fragment ? '#' + fragment : ''), origin).href;
    return validatePlan({requestUrl, terminalUrl, routeId: stem,
      mode: htmlSuffix ? 'new_document' : 'new_or_owned_fragment', maxChecks: 100,
      intervalMs: htmlSuffix ? 100 : 80, settleMs: htmlSuffix ? 500 : 400,
      ...(stem === 'gallery' ? {declaredAlias: {initialCommitUrls: live ? [requestUrl, new URL('gallery', origin).href] : [requestUrl], terminalUrl}} : {})});
  } catch { throw failure('invalid_plan', 'admission'); }
}

function failure(reason, phase, witness = null) {
  const error = new Error(`CDP navigation ${reason} (${phase})`);
  error.reason = reason; error.phase = phase; error.witness = witness;
  return error;
}
function fullFrameUrl(frame) {
  if (typeof frame.url !== 'string') return null;
  return frame.url + (frame.url.includes('#') ? '' : frame.urlFragment || '');
}

function createNavigationGate({call, events, getSessionId,
  clock = {now: () => performance.now(), schedule(callback, ms) { const timer = setTimeout(callback, ms); return () => clearTimeout(timer); }},
  delay = ms => new Promise(resolve => setTimeout(resolve, ms)),
  worldName = `commandem-navigation-${++controllerSequence}`}) {
  if (typeof call !== 'function' || !events || typeof events.subscribe !== 'function' || typeof getSessionId !== 'function' ||
      typeof worldName !== 'string' || !worldName || worldName.length > 100) throw failure('invalid_controller', 'admission');
  let active = null, owned = null, retired = false, disposed = false;
  const stop = (request, reason, phase = request.phase) => {
    if (request.error || request.finished) return;
    request.error = failure(reason, phase, request.witness);
    if (request.pendingCalls) retired = true;
    request.rejectStop(request.error);
  };
  const relevant = (request, message) => {
    const p = message.params || {};
    if (message.method === 'Page.frameNavigated') return p.frame && p.frame.id === request.frameId && !p.frame.parentId;
    if (message.method === 'Page.navigatedWithinDocument') return p.frameId === request.frameId;
    if (message.method === 'Runtime.executionContextCreated') return p.context && p.context.name === worldName;
    return ['Runtime.executionContextDestroyed', 'Runtime.executionContextsCleared'].includes(message.method);
  };
  const unsubscribe = events.subscribe((message, sequence) => {
    if (disposed || !message || !message.method) return;
    if (owned && message.sessionId === owned.session) {
      const p = message.params || {};
      if (message.method === 'Page.frameNavigated' && p.frame?.id === owned.frameId ||
          message.method === 'Runtime.executionContextsCleared' ||
          message.method === 'Runtime.executionContextDestroyed' &&
            (p.executionContextUniqueId === owned.uniqueId || p.executionContextId === owned.numericId)) owned = null;
    }
    const r = active;
    if (!r || r.error || message.sessionId !== r.session || !relevant(r, message)) return;
    if (message.method === 'Page.frameNavigated' || message.method === 'Page.navigatedWithinDocument') {
      r.epoch++;
      if (r.bound) stop(r, r.phase === 'settle' ? 'superseded_during_settle' : 'document_superseded');
    }
    if (r.world && (message.method === 'Runtime.executionContextsCleared' ||
        message.method === 'Runtime.executionContextDestroyed' &&
        ((message.params || {}).executionContextUniqueId === r.world.uniqueId ||
         (message.params || {}).executionContextId === r.world.numericId))) stop(r, 'context_retired');
    if (sequence > r.fence) {
      if (r.events.length >= 64) stop(r, 'event_buffer_exhausted');
      else r.events.push({message, sequence});
    }
  });
  const check = r => {
    if (r.error) throw r.error;
    if (active !== r || r.finished) throw failure('request_retired', r.phase);
    if (clock.now() >= r.deadline) { stop(r, 'deadline'); throw r.error; }
  };
  const wait = async (r, promise) => {
    const result = await Promise.race([promise, r.stopped]); check(r); return result;
  };
  const command = async (r, method, params = {}) => {
    check(r); r.pendingCalls++;
    let result;
    try { result = call(method, params, r.session); }
    catch { r.pendingCalls--; throw failure('protocol_failed', r.phase, r.witness); }
    try { return await wait(r, Promise.resolve(result).then(value => { r.pendingCalls--; return value; }, () => {
      r.pendingCalls--; throw failure('protocol_failed', r.phase, r.witness);
    })); } catch (error) { throw error; }
  };
  const frame = async r => {
    const reply = await command(r, 'Page.getFrameTree');
    const f = reply?.frameTree?.frame;
    if (!f || typeof f.id !== 'string' || !f.id || f.parentId || typeof f.loaderId !== 'string' || !f.loaderId)
      throw failure('unsupported_document_binding', r.phase, r.witness);
    return f;
  };
  const currentFrame = async r => {
    const f = await frame(r);
    if (f.unreachableUrl || f.id !== r.frameId || f.loaderId !== r.terminalLoader || fullFrameUrl(f) !== r.plan.terminalUrl)
      throw failure('document_superseded', r.phase, r.witness);
  };
  const read = async (r, preflight = false) => {
    const epoch = r.epoch;
    if (!preflight) await currentFrame(r);
    const reply = await command(r, 'Runtime.evaluate', {expression: READY_EXPRESSION, uniqueContextId: r.world.uniqueId, returnByValue: true});
    if (reply?.exceptionDetails) throw failure('evaluation_failed', r.phase, r.witness);
    const value = reply?.result?.value;
    if (!value || typeof value.href !== 'string' || typeof value.complete !== 'boolean' || typeof value.siteNavigation !== 'boolean')
      throw failure('unsupported_document_binding', r.phase, r.witness);
    if (!preflight) {
      await currentFrame(r);
      if (r.epoch !== epoch) throw failure('document_superseded', r.phase, r.witness);
      if (value.href !== r.plan.terminalUrl) throw failure('unexpected_document', r.phase, r.witness);
    }
    return value;
  };
  const terminalCommit = r => {
    let anchored = false, terminal = null;
    for (const entry of r.events) {
      const {message, sequence} = entry;
      if (message.method !== 'Page.frameNavigated') continue;
      const f = message.params.frame;
      if (terminal) throw failure('document_superseded', r.phase, r.witness);
      if (f.unreachableUrl || !f.loaderId || f.loaderId === r.oldLoader) throw failure('unexpected_document', r.phase, r.witness);
      const href = fullFrameUrl(f);
      if (f.loaderId === r.initialLoader) {
        if (href === r.plan.terminalUrl && !anchored) terminal = {loader: f.loaderId, sequence};
        else if (r.plan.declaredAlias?.initialCommitUrls.includes(href) && !anchored) anchored = true;
        else throw failure('unexpected_destination', r.phase, r.witness);
      } else if (anchored && r.plan.declaredAlias && href === r.plan.terminalUrl) terminal = {loader: f.loaderId, sequence};
      else throw failure(anchored ? 'unexpected_destination' : 'alias_anchor_missing', r.phase, r.witness);
    }
    return terminal;
  };
  const bindWorld = async r => {
    r.phase = 'binding';
    const epoch = r.epoch;
    await currentFrame(r);
    const result = await command(r, 'Page.createIsolatedWorld', {frameId: r.frameId, worldName});
    await currentFrame(r);
    if (r.epoch !== epoch || (!Number.isSafeInteger(result?.executionContextId) || result.executionContextId <= 0))
      throw failure('unsupported_document_binding', r.phase, r.witness);
    r.numericId = result.executionContextId;
  };
  const findWorld = r => {
    const matches = r.events.filter(e => e.sequence > r.commitSequence && e.message.method === 'Runtime.executionContextCreated' &&
      e.message.params.context.id === r.numericId);
    if (!matches.length) return null;
    if (matches.length !== 1) throw failure('unsupported_document_binding', r.phase, r.witness);
    const {context} = matches[0].message.params;
    if (context.auxData?.frameId !== r.frameId || typeof context.uniqueId !== 'string' || !context.uniqueId)
      throw failure('unsupported_document_binding', r.phase, r.witness);
    const laterRetirement = r.events.some(e => e.sequence > matches[0].sequence &&
      (e.message.method === 'Runtime.executionContextsCleared' || e.message.method === 'Runtime.executionContextDestroyed' &&
      (e.message.params.executionContextId === context.id || e.message.params.executionContextUniqueId === context.uniqueId)));
    if (laterRetirement) throw failure('context_retired', r.phase, r.witness);
    return {numericId: context.id, uniqueId: context.uniqueId};
  };
  async function navigate(input, {signal} = {}) {
    if (disposed || retired) throw failure('controller_retired', 'admission');
    if (active) throw failure('busy', 'admission');
    const plan = validatePlan(input);
    const session = getSessionId();
    if (typeof session !== 'string' || !session) throw failure('missing_session', 'admission');
    if (signal?.aborted) throw failure('cancelled', 'admission');
    const r = {plan, session, frameId: null, events: [], fence: Infinity, epoch: 0, phase: 'preflight',
      pendingCalls: 0, finished: false, bound: false, world: null, witness: null,
      deadline: clock.now() + plan.maxChecks * plan.intervalMs + plan.settleMs};
    r.stopped = new Promise((_, reject) => { r.rejectStop = reject; }); r.stopped.catch(() => {});
    active = r;
    const cancelTimer = clock.schedule(() => stop(r, 'deadline'), plan.maxChecks * plan.intervalMs + plan.settleMs);
    const abort = () => stop(r, 'cancelled');
    signal?.addEventListener('abort', abort, {once: true});
    try {
      const before = await frame(r);
      r.frameId = before.id; r.oldLoader = before.loaderId;
      let oldHref = null;
      if (plan.mode === 'new_or_owned_fragment' && owned?.session === session && owned.frameId === r.frameId && owned.loaderId === r.oldLoader) {
        r.world = owned;
        oldHref = (await read(r, true)).href;
        r.world = null;
      }
      r.phase = 'dispatch'; r.fence = events.sequence;
      const reply = await command(r, 'Page.navigate', {url: plan.requestUrl, frameId: r.frameId});
      if (!reply || reply.errorText || reply.isDownload || reply.frameId !== r.frameId)
        throw failure(reply?.isDownload ? 'download' : 'navigation_failed', r.phase);
      const fragment = reply.loaderId === undefined;
      if (fragment) {
        const old = oldHref && new URL(oldHref), target = new URL(plan.requestUrl);
        if (!old || !owned || plan.mode !== 'new_or_owned_fragment' || old.href === target.href ||
            old.origin !== target.origin || old.pathname !== target.pathname || old.search !== target.search)
          throw failure('no_document_transition', r.phase);
        r.world = owned; r.terminalLoader = r.oldLoader;
      } else {
        if (typeof reply.loaderId !== 'string' || !reply.loaderId || reply.loaderId === r.oldLoader)
          throw failure('initial_loader_not_new', r.phase);
        r.initialLoader = reply.loaderId;
      }
      let worldRequested = false, checks = 0;
      for (let turn = 0; turn < plan.maxChecks; turn++) {
        check(r);
        if (!r.bound) {
          r.phase = 'commit';
          if (fragment) {
            const event = r.events.find(e => e.message.method === 'Page.navigatedWithinDocument' &&
              e.message.params.url === plan.requestUrl && e.message.params.navigationType === 'fragment');
            if (event) {
              const transitions = r.events.filter(e => ['Page.frameNavigated', 'Page.navigatedWithinDocument'].includes(e.message.method));
              if (transitions.length !== 1 || transitions[0] !== event)
                throw failure('document_superseded', r.phase, r.witness);
              r.bound = true; r.commitSequence = event.sequence;
            }
          } else {
            const terminal = terminalCommit(r);
            if (terminal) {
              r.terminalLoader = terminal.loader; r.commitSequence = terminal.sequence; r.bound = true;
              r.witness = {frameId: r.frameId, initialLoader: r.initialLoader, terminalLoader: r.terminalLoader};
            }
          }
        }
        if (r.bound && !fragment && !worldRequested) { await bindWorld(r); worldRequested = true; }
        if (r.bound && !r.world) r.world = findWorld(r);
        if (r.bound && r.world) {
          r.phase = 'readiness'; checks++;
          const value = await read(r);
          if (value.complete && value.siteNavigation) {
            r.phase = 'settle'; await wait(r, delay(plan.settleMs));
            const final = await read(r);
            if (!final.complete || !final.siteNavigation) throw failure('superseded_during_settle', r.phase, r.witness);
            owned = {session, frameId: r.frameId, loaderId: r.terminalLoader, ...r.world};
            return {kind: fragment ? 'same_document_fragment' : plan.declaredAlias ? 'declared_alias' : 'new_document',
              routeId: plan.routeId, session, frameId: r.frameId, initialLoader: r.initialLoader || r.oldLoader,
              terminalLoader: r.terminalLoader, uniqueContextId: r.world.uniqueId,
              readinessChecks: checks, postSettleRevalidated: true};
          }
        }
        await wait(r, delay(plan.intervalMs));
      }
      throw failure(!r.bound ? fragment ? 'same_document_event_missing' : 'commit_missing' : !r.world ? 'context_missing' : 'readiness_exhausted', r.phase, r.witness);
    } finally {
      r.finished = true; cancelTimer(); signal?.removeEventListener('abort', abort);
      r.events.length = 0;
      if (active === r) active = null;
    }
  }
  return {navigate,
    transportClosed() { retired = true; owned = null; if (active) stop(active, 'transport_closed'); },
    dispose() { if (disposed) return; disposed = true; retired = true; owned = null; if (active) stop(active, 'disposed'); unsubscribe(); }};
}
module.exports = {createCdpEventTap, createNavigationGate, siteNavigationPlan, READY_EXPRESSION};
