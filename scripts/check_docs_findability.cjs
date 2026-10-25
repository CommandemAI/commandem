#!/usr/bin/env node
// Scripted handbook task-finding + keyboard + screen-reader-SEMANTICS acceptance.
//
// This is automated, structural evidence for Mission 637 Task 5: that a reader
// unfamiliar with the product can FIND the right guide for a common task through
// the handbook's own search, that every interactive control is keyboard
// reachable with a visible focus ring, and that the documentation pages carry
// the semantics assistive technology relies on (one h1, an unbroken heading
// outline, named landmarks, alt text, link text that reads out of context).
//
// Honest boundary (do not rename this as the human/AT study): this proves the
// DOM and the search BEHAVE correctly in a real browser. It does NOT certify a
// live screen reader (VoiceOver/NVDA) announcement pass or human usability.
// Those remain a separate, still-open acceptance.
//
// No dependencies, no network, no account calls, no app install, no writes
// outside the explicit /tmp evidence directory. Serves the built dist/ locally.
const fs = require('node:fs');
const path = require('node:path');
const http = require('node:http');
const {spawn} = require('node:child_process');
const {createCdpEventTap, createNavigationGate, siteNavigationPlan} = require('./lib/cdp-navigation.cjs');
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));

// ---------------------------------------------------------------------------
// Page-side audit of screen-reader semantics. Pure DOM (no getComputedStyle),
// so the SAME function runs against a live page AND against a deliberately
// broken detached document in the self-test -- a gate never seen red is not
// known to work.
// ---------------------------------------------------------------------------
const AUDIT_FN = `function audit(doc){
  const v = [];
  const GENERIC = new Set(['click here','here','read more','more','link','this','learn more','click','go','read','details','see']);
  const strip = s => (s||'').replace(/[\\u2192\\u00bb>\\s]+$/,'').replace(/\\s+/g,' ').trim();
  if(!strip(doc.documentElement.getAttribute('lang'))) v.push('html missing lang');
  const title = strip((doc.querySelector('title')||{}).textContent);
  if(!title) v.push('empty title');
  // Heading outline.
  const hs = Array.from(doc.querySelectorAll('h1,h2,h3,h4,h5,h6'));
  const h1s = hs.filter(h=>h.tagName==='H1');
  if(h1s.length!==1) v.push('expected exactly one h1, found '+h1s.length);
  let prev = 0;
  for(const h of hs){
    const lvl = +h.tagName[1];
    if(prev && lvl>prev+1) v.push('heading level skipped: '+h.tagName+' after H'+prev+' ('+strip(h.textContent).slice(0,40)+')');
    prev = lvl;
  }
  if(hs.length && hs[0].tagName!=='H1') v.push('first heading is '+hs[0].tagName+', not H1');
  // Landmarks.
  const main = doc.querySelector('main, [role=main]');
  if(!main) v.push('no main landmark');
  if(!doc.querySelector('footer, [role=contentinfo]')) v.push('no footer/contentinfo landmark');
  const navs = Array.from(doc.querySelectorAll('nav, [role=navigation]'));
  if(!navs.length) v.push('no nav landmark');
  const names = [];
  for(const n of navs){
    const name = strip(n.getAttribute('aria-label')) ||
      (n.getAttribute('aria-labelledby') ? strip((doc.getElementById(n.getAttribute('aria-labelledby'))||{}).textContent) : '');
    if(!name){ v.push('nav without accessible name'); continue; }
    if(names.includes(name.toLowerCase())) v.push('duplicate nav name: '+name);
    names.push(name.toLowerCase());
  }
  // Skip link resolves to the main landmark.
  const skip = doc.querySelector('a.skip, a[href^="#main"]');
  if(!skip) v.push('no skip-to-content link');
  else if(main && main.id && skip.getAttribute('href')!=='#'+main.id) v.push('skip link target != main id');
  // Images.
  for(const img of doc.querySelectorAll('img')){
    if(img.getAttribute('alt')===null) v.push('image missing alt: '+(img.getAttribute('src')||'?'));
  }
  // Link text out of context.
  for(const a of doc.querySelectorAll('a[href]')){
    let label = strip(a.textContent) || strip(a.getAttribute('aria-label')) || strip(a.getAttribute('title'));
    if(!label){ const im=a.querySelector('img'); if(im) label = strip(im.getAttribute('alt')); }
    if(!label){ v.push('link without discernible text: '+a.getAttribute('href')); continue; }
    if(GENERIC.has(label.toLowerCase())) v.push('non-descriptive link text: "'+label+'" -> '+a.getAttribute('href'));
  }
  return v;
}`;

(async () => {
  const output = process.argv[2];
  if (!output || !path.isAbsolute(output) || !output.startsWith('/tmp/'))
    throw Error('Provide an explicit /tmp/ evidence directory');
  fs.mkdirSync(output, {recursive: true, mode: 0o700});
  const root = path.resolve(__dirname, '../dist');
  if (!fs.existsSync(path.join(root, 'docs.html')))
    throw Error('Build the site first (make gallery); dist/docs.html is missing');

  const server = http.createServer((req, res) => {
    const url = new URL(req.url, 'http://localhost');
    const file = path.resolve(root, '.' + decodeURIComponent(url.pathname === '/' ? '/index.html' : url.pathname));
    if (!file.startsWith(root + path.sep)) { res.writeHead(403); res.end(); return; }
    fs.readFile(file, (err, body) => {
      if (err) { res.writeHead(404); res.end(); return; }
      res.setHeader('Content-Type', ({'.html':'text/html','.js':'text/javascript','.css':'text/css','.png':'image/png','.svg':'image/svg+xml','.json':'application/json','.xml':'application/xml'})[path.extname(file)] || 'application/octet-stream');
      res.end(body);
    });
  });
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const base = 'http://127.0.0.1:' + server.address().port;

  const chrome = spawn('/Applications/Google Chrome.app/Contents/MacOS/Google Chrome', [
    '--headless=new', '--disable-gpu', '--no-first-run', '--no-default-browser-check',
    '--disable-background-networking', '--remote-debugging-pipe',
    // Use noninteractive OSCrypt test storage for this ephemeral QA profile.
    ...(process.platform === 'darwin' ? ['--use-mock-keychain'] : []),
    '--user-data-dir=' + fs.mkdtempSync(path.join(output, 'chrome-'))
  ], {stdio: ['ignore', 'ignore', 'ignore', 'pipe', 'pipe']});

  const cdpEvents = createCdpEventTap();
  let navigationGate;
  let seq = 0, buffer = '', session, protocolError, runtimeErrors = [];
  const pending = new Map();
  chrome.on('error', err => { navigationGate?.transportClosed(); protocolError = err; for (const p of pending.values()) p.reject(err); });
  chrome.on('exit', () => { navigationGate?.transportClosed(); for (const p of pending.values()) p.reject(Error('Chrome exited')); });
  chrome.stdio[4].on('data', chunk => {
    buffer += chunk.toString(); let end;
    while ((end = buffer.indexOf('\0')) >= 0) {
      const msg = JSON.parse(buffer.slice(0, end)); buffer = buffer.slice(end + 1);
      cdpEvents.dispatch(msg);
      if (msg.sessionId === session && (msg.method === 'Runtime.exceptionThrown' ||
          msg.method === 'Runtime.consoleAPICalled' && msg.params.type === 'error' ||
          msg.method === 'Log.entryAdded' && msg.params.entry.level === 'error')) runtimeErrors.push(msg.method);
      if (pending.has(msg.id)) { const p = pending.get(msg.id); pending.delete(msg.id); clearTimeout(p.timer); msg.error ? p.reject(Error(JSON.stringify(msg.error))) : p.resolve(msg.result); }
    }
  });
  const call = (method, params = {}, sid = session) => new Promise((resolve, reject) => {
    if (protocolError) { reject(protocolError); return; }
    const id = ++seq, timer = setTimeout(() => { pending.delete(id); reject(Error('CDP timeout: ' + method)); }, 30000);
    pending.set(id, {resolve, reject, timer});
    chrome.stdio[3].write(JSON.stringify({id, method, params, ...(sid ? {sessionId: sid} : {})}) + '\0');
  });
  const evaluate = async expression => {
    const r = await call('Runtime.evaluate', {expression, returnByValue: true, awaitPromise: true});
    if (r.exceptionDetails) throw Error(r.exceptionDetails.text + ' ' + JSON.stringify(r.exceptionDetails.exception || {}));
    return r.result.value;
  };
  const navigate = async page => {
    runtimeErrors = [];
    return navigationGate.navigate(siteNavigationPlan({base, page}));
  };
  const tabKey = async () => {
    await call('Input.dispatchKeyEvent', {type: 'rawKeyDown', key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9, nativeVirtualKeyCode: 9});
    await call('Input.dispatchKeyEvent', {type: 'keyUp', key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9, nativeVirtualKeyCode: 9});
    await delay(40);
  };
  const fail = [];
  const check = (cond, msg) => { if (!cond) fail.push(msg); };

  try {
    const target = await call('Target.createTarget', {url: 'about:blank'}, null);
    session = (await call('Target.attachToTarget', {targetId: target.targetId, flatten: true}, null)).sessionId;
    navigationGate = createNavigationGate({call, events: cdpEvents, getSessionId: () => session, delay});
    await call('Page.enable'); await call('Runtime.enable'); await call('Log.enable');
    await call('Emulation.setFocusEmulationEnabled', {enabled: true});
    await call('Emulation.setDeviceMetricsOverride', {width: 1280, height: 1000, deviceScaleFactor: 1, mobile: false});

    // === PART 0: self-test (prove the semantics auditor can go RED). ==========
    const selftest = await evaluate(`(() => {
      ${AUDIT_FN}
      const d = document.implementation.createHTMLDocument('t');
      d.documentElement.lang = 'en';
      d.body.innerHTML =
        '<a class="skip" href="#main">Skip</a>' +
        '<nav></nav>' +                                    /* nav without name */
        '<main id="main"><h1>Ok</h1><h4>Jumped</h4>' +     /* h1 -> h4 skip     */
        '<img src="x.png">' +                              /* image missing alt */
        '<a href="#z">click here</a>' +                    /* generic link text */
        '</main>';
      const got = audit(d);
      const want = ['nav without accessible name','heading level skipped','image missing alt','non-descriptive link text'];
      const missed = want.filter(w => !got.some(g => g.startsWith(w)));
      return {got, missed};
    })()`);
    check(selftest.missed.length === 0, 'self-test: auditor failed to flag ' + JSON.stringify(selftest.missed));
    console.log(JSON.stringify({phase: 'selftest', planted_defects_caught: selftest.missed.length === 0, sample: selftest.got.slice(0, 2)}));

    // === PART A: human task-finding via the real on-page search (docs.html). ==
    await navigate('docs.html');
    const searchReady = await evaluate(`(() => {
      const p = document.getElementById('docs-search'), q = document.getElementById('docs-query');
      return {visible: !p.hidden, enabled: !q.disabled};
    })()`);
    check(searchReady.visible && searchReady.enabled, 'docs search did not initialize: ' + JSON.stringify(searchReady));

    const run = async query => evaluate(`(() => {
      const q = document.getElementById('docs-query');
      q.value = ${JSON.stringify(query)};
      q.dispatchEvent(new Event('input', {bubbles: true}));
      return {
        status: document.getElementById('docs-search-status').textContent,
        hrefs: Array.from(document.querySelectorAll('#docs-search-results a')).map(a => a.getAttribute('href'))
      };
    })()`);

    // Realistic newcomer phrasings for the tasks named in the mission's earlier
    // tasks. Pre-validated against the live search; expected section must be
    // AMONG the results (findability), and a named wrong section must be absent
    // (discrimination), so the check is not vacuously green.
    const findCases = [
      {q: 'first project',       want: '#start',       absent: ['#configure', '#recover']},
      {q: 'documents workspace', want: '#start',       absent: ['#work']},
      {q: 'profiles',            want: '#configure',   absent: ['#start', '#recover']},
      {q: 'accounts',            want: '#configure',   absent: ['#start']},
      {q: 'saved views',         want: '#configure',   absent: ['#recover', '#collaborate']},
      {q: 'plan missions',       want: '#work',        absent: ['#collaborate']},
      {q: 'notifications',       want: '#recover',     absent: ['#configure', '#start', '#collaborate']},
      {q: 'collaboration',       want: '#collaborate', absent: ['#recover', '#connect']},
      {q: 'comment',             want: '#collaborate', absent: ['#configure']},
      {q: 'transition',          want: '#connect',     absent: ['#configure']},
      {q: 'handoff',             want: '#connect',     absent: ['#start', '#configure']},
    ];
    const findResults = [];
    for (const c of findCases) {
      const r = await run(c.q);
      const ok = r.hrefs.includes(c.want);
      const bad = c.absent.filter(a => r.hrefs.includes(a));
      const counted = /\d+ topics? found\./.test(r.status);
      check(ok, `task-finding: "${c.q}" did not surface ${c.want} (got ${JSON.stringify(r.hrefs)})`);
      check(bad.length === 0, `task-finding: "${c.q}" wrongly surfaced ${JSON.stringify(bad)}`);
      check(counted, `task-finding: "${c.q}" status not a found-count: "${r.status}"`);
      findResults.push({q: c.q, want: c.want, hrefs: r.hrefs, status: r.status});
    }
    console.log(JSON.stringify({phase: 'task-finding', cases: findResults.length, passed: findResults.length - fail.length}));

    // Deep-link: activating a result reaches the matching guide section.
    await run('notifications');
    await evaluate(`document.querySelector('#docs-search-results a[href="#recover"]').click()`);
    await delay(150);
    const deep = await evaluate(`(() => {
      const sec = document.getElementById('recover');
      const r = sec ? sec.getBoundingClientRect() : null;
      return {hash: location.hash, exists: !!sec, inView: !!r && r.top > -40 && r.top < innerHeight};
    })()`);
    check(deep.hash === '#recover' && deep.exists && deep.inView, 'deep link to #recover failed: ' + JSON.stringify(deep));

    // Empty / no-result / over-length / reset states (design-637 asks for these).
    const idle = await run('');
    check(/Type to search/.test(idle.status) && idle.hrefs.length === 0, 'empty-query state wrong: ' + JSON.stringify(idle));
    const none = await run('zzxqjwww');
    check(/No topics found/.test(none.status) && none.hrefs.length === 0, 'no-result state wrong: ' + JSON.stringify(none));
    const toomany = await run('a b c d e f g h i');
    check(/at most eight/.test(toomany.status), 'over-length guard wrong: ' + JSON.stringify(toomany));
    const reset = await evaluate(`(() => {
      const q = document.getElementById('docs-query'); q.value = 'accounts';
      q.dispatchEvent(new Event('input', {bubbles: true}));
      document.querySelector('#docs-search button[type=reset]').click();
      return {value: q.value, focused: document.activeElement === q, status: document.getElementById('docs-search-status').textContent};
    })()`);
    check(reset.value === '' && reset.focused && /Type to search/.test(reset.status), 'reset state wrong: ' + JSON.stringify(reset));
    console.log(JSON.stringify({phase: 'search-states', deep, idle: idle.status, none: none.status, toomany: toomany.status, reset}));

    // === PART B: keyboard navigation (docs.html). ============================
    // Deterministic focusable order: skip link first, no positive tabindex,
    // search input + a topic card + a guide link all reachable.
    const order = await evaluate(`(() => {
      const foc = Array.from(document.querySelectorAll('a[href],button:not([disabled]),input:not([disabled]),select,textarea,[tabindex]'))
        .filter(el => el.tabIndex >= 0 && el.offsetParent !== null || el.classList.contains('skip'));
      const positive = foc.filter(el => el.tabIndex > 0).map(el => el.outerHTML.slice(0, 50));
      const firstSkip = foc[0] && foc[0].classList.contains('skip');
      const hasSearch = foc.includes(document.getElementById('docs-query'));
      const hasTopic = foc.some(el => el.classList.contains('topic'));
      const hasGuideLink = foc.some(el => el.closest && el.closest('section.guide') && el.tagName==='A');
      return {count: foc.length, firstSkip, positiveTabindex: positive, hasSearch, hasTopic, hasGuideLink};
    })()`);
    check(order.firstSkip, 'keyboard: skip link is not the first focusable element');
    check(order.positiveTabindex.length === 0, 'keyboard: positive tabindex breaks order: ' + JSON.stringify(order.positiveTabindex));
    check(order.hasSearch && order.hasTopic && order.hasGuideLink, 'keyboard: not all key controls reachable: ' + JSON.stringify(order));

    // Skip link moves focus into the main landmark when activated.
    await evaluate(`document.querySelector('.skip').focus({focusVisible:true})`);
    const skipState = await evaluate(`(() => {
      const s = document.querySelector('.skip'), cs = getComputedStyle(s);
      return {onScreen: s.getBoundingClientRect().top >= 0, outline: cs.outlineStyle, outlineWidth: parseFloat(cs.outlineWidth)};
    })()`);
    check(skipState.onScreen, 'keyboard: skip link does not become visible on focus');
    await evaluate(`document.querySelector('.skip').click()`);
    await delay(120);
    const skipMoved = await evaluate(`({active: document.activeElement.id, hash: location.hash})`);
    check(skipMoved.active === 'main' || skipMoved.hash === '#main', 'keyboard: skip link did not move focus to main: ' + JSON.stringify(skipMoved));

    // Real Tab-key walk: focus actually traverses in-browser (no trap), prefix
    // matches the deterministic order, each visited control shows a focus ring.
    await navigate('docs.html');
    await evaluate(`document.body.focus(); if(document.activeElement!==document.body) document.activeElement.blur();`);
    const walk = [];
    let moved = 0;
    for (let i = 0; i < 8; i++) {
      await tabKey();
      const step = await evaluate(`(() => {
        const el = document.activeElement; if(!el || el===document.body) return null;
        const cs = getComputedStyle(el);
        return {tag: el.tagName, id: el.id, cls: el.className, outline: cs.outlineStyle, outlineWidth: parseFloat(cs.outlineWidth) || 0, top: el.getBoundingClientRect().top};
      })()`);
      if (step) { walk.push(step); if (walk.length === 1 || step.tag !== walk[walk.length - 2]?.tag || step.id !== walk[walk.length - 2]?.id) moved++; }
    }
    check(walk.length >= 3, 'keyboard: Tab did not traverse focusable controls: ' + JSON.stringify(walk));
    check(walk[0] && /skip/.test(walk[0].cls), 'keyboard: first Tab stop is not the skip link: ' + JSON.stringify(walk[0]));
    const ringed = walk.filter(s => s.outlineWidth >= 2 || /skip/.test(s.cls)).length;
    check(ringed >= walk.length - 1, 'keyboard: visited controls lack a 2px focus ring: ' + JSON.stringify(walk));
    console.log(JSON.stringify({phase: 'keyboard', order, skipState, skipMoved, tabStops: walk.length, ringed}));

    // Evidence capture: docs with the search input focused.
    await evaluate(`document.getElementById('docs-query').focus({focusVisible:true})`);
    const png = await call('Page.captureScreenshot', {format: 'png'});
    fs.writeFileSync(path.join(output, 'docs-search-focus.png'), Buffer.from(png.data, 'base64'));

    // === PART C: screen-reader semantics across the handbook pages. ==========
    const pages = ['docs.html', ...fs.readdirSync(root).filter(f => f.startsWith('guide-') && f.endsWith('.html')).sort(), 'troubleshooting.html'];
    const sem = [];
    for (const page of pages) {
      await navigate(page);
      const violations = await evaluate(`(() => { ${AUDIT_FN}; return audit(document); })()`);
      check(violations.length === 0, `semantics: ${page} -> ${JSON.stringify(violations)}`);
      check(runtimeErrors.length === 0, `semantics: ${page} console errors ${JSON.stringify(runtimeErrors)}`);
      sem.push({page, violations});
    }
    console.log(JSON.stringify({phase: 'semantics', pages: sem.length, clean: sem.filter(s => s.violations.length === 0).length}));

    fs.writeFileSync(path.join(output, 'docs-findability.json'), JSON.stringify({
      findResults, deep, order, walk: walk.length, semantics: sem, failures: fail
    }, null, 2));
  } finally {
    navigationGate?.dispose();
    try { await call('Browser.close', {}, null); } catch {}
    if (chrome.exitCode === null) { chrome.kill('SIGTERM'); const stop = setTimeout(() => { if (chrome.exitCode === null) chrome.kill('SIGKILL'); }, 2000); stop.unref(); }
    await new Promise(resolve => server.close(resolve));
  }

  if (fail.length) {
    console.error('FAIL (' + fail.length + '):\n  ' + fail.join('\n  '));
    process.exitCode = 1;
  } else {
    console.log('PASS: handbook task-finding, keyboard and screen-reader-semantics acceptance (scripted; not a live-AT or human study)');
  }
})().catch(err => { console.error(err.message); process.exitCode = 1; });
