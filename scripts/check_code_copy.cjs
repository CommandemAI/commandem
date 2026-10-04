#!/usr/bin/env node
// Real documentation-copy checks. Private CDP pipe, local pages, no dependencies.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const http = require('node:http');
const {spawn} = require('node:child_process');
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));

const pages = ['docs', 'contribute', 'guide-first-project', 'guide-accounts',
  'guide-collaboration', 'guide-handoff', 'guide-verified-run', 'reference-cli'];

(async () => {
  const output = process.argv[2];
  if (!output || !path.isAbsolute(output) || !output.startsWith('/tmp/'))
    throw Error('Provide an explicit /tmp/ evidence directory');
  const live = process.argv.includes('--live');
  const keyboardOnly = process.argv.includes('--keyboard-only');
  const root = path.resolve(__dirname, '../dist');
  for (const page of live ? [] : pages) {
    if (!fs.existsSync(path.join(root, page + '.html')))
      throw Error('Build the reviewed website before browser verification');
  }
  fs.mkdirSync(output, {recursive: true, mode: 0o700});
  const server = live ? null : http.createServer((req, res) => {
    const url = new URL(req.url, 'http://localhost');
    if (url.pathname.startsWith('/api/registry/')) {
      res.setHeader('Content-Type', 'application/json');
      res.end(JSON.stringify({recipes: [], plugins: [], skills: []})); return;
    }
    let file;
    try { file = path.resolve(root, '.' + decodeURIComponent(url.pathname)); }
    catch { res.writeHead(400); res.end(); return; }
    if (!file.startsWith(root + path.sep)) { res.writeHead(403); res.end(); return; }
    fs.readFile(file, (err, body) => {
      if (err) { res.writeHead(404); res.end(); return; }
      res.setHeader('Content-Type', ({'.html': 'text/html', '.js': 'text/javascript',
        '.css': 'text/css', '.png': 'image/png', '.webp': 'image/webp',
        '.svg': 'image/svg+xml', '.json': 'application/json'})[path.extname(file)] ||
        'application/octet-stream');
      res.end(body);
    });
  });
  if (server) await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const base = live ? 'https://commandem.app' : 'http://127.0.0.1:' + server.address().port;
  const environment = {...process.env};
  for (const key of ['GEMINI_API_KEY', 'OPENAI_API_KEY', 'ANTHROPIC_API_KEY']) delete environment[key];
  const chrome = spawn('/Applications/Google Chrome.app/Contents/MacOS/Google Chrome', [
    '--headless=new', '--disable-gpu', '--no-first-run', '--no-default-browser-check',
    '--disable-background-networking', '--remote-debugging-pipe',
    '--user-data-dir=' + fs.mkdtempSync(path.join(output, 'chrome-'))
  ], {env: environment, stdio: ['ignore', 'ignore', 'ignore', 'pipe', 'pipe']});
  let seq = 0, buffer = '', session, protocolError, runtimeErrors = [];
  const pending = new Map();
  const rejectPending = error => {
    for (const item of pending.values()) { clearTimeout(item.timer); item.reject(error); }
    pending.clear();
  };
  chrome.on('error', err => { protocolError = err; rejectPending(err); });
  chrome.on('exit', () => { protocolError = Error('Chrome exited'); rejectPending(protocolError); });
  chrome.stdio[4].on('data', chunk => {
    buffer += chunk.toString(); let end;
    while ((end = buffer.indexOf('\0')) >= 0) {
      const msg = JSON.parse(buffer.slice(0, end)); buffer = buffer.slice(end + 1);
      if (msg.sessionId === session && (msg.method === 'Runtime.exceptionThrown' ||
          msg.method === 'Runtime.consoleAPICalled' && msg.params.type === 'error' ||
          msg.method === 'Log.entryAdded' && msg.params.entry.level === 'error'))
        runtimeErrors.push(msg.method);
      if (pending.has(msg.id)) {
        const item = pending.get(msg.id); pending.delete(msg.id); clearTimeout(item.timer);
        msg.error ? item.reject(Error(JSON.stringify(msg.error))) : item.resolve(msg.result);
      }
    }
  });
  const call = (method, params = {}, sid = session) => new Promise((resolve, reject) => {
    if (protocolError) { reject(protocolError); return; }
    const id = ++seq;
    const timer = setTimeout(() => { pending.delete(id); reject(Error('CDP timeout: ' + method)); }, 30000);
    pending.set(id, {resolve, reject, timer});
    chrome.stdio[3].write(JSON.stringify({id, method, params, ...(sid ? {sessionId: sid} : {})}) + '\0');
  });
  const evaluate = async expression => {
    const result = await call('Runtime.evaluate', {expression, returnByValue: true,
      awaitPromise: true, userGesture: true});
    if (result.exceptionDetails)
      throw Error(result.exceptionDetails.text + ' ' + JSON.stringify(result.exceptionDetails.exception));
    return result.result.value;
  };
  const navigate = async (page, palette = 'light', width = 1280) => {
    runtimeErrors = [];
    await call('Emulation.setDeviceMetricsOverride', {width, height: 1000, deviceScaleFactor: 1, mobile: false});
    await call('Emulation.setEmulatedMedia', {features: [
      {name: 'prefers-color-scheme', value: palette}, {name: 'prefers-reduced-motion', value: 'reduce'}]});
    const pathname = '/' + page + (live ? '' : '.html');
    await call('Page.navigate', {url: base + pathname});
    for (let i = 0; i < 100; i++) {
      if (await evaluate(`location.pathname === ${JSON.stringify(pathname)} && document.readyState === 'complete'`))
        return;
      await delay(100);
    }
    throw Error(page + ': page did not finish loading');
  };
  const screenshot = async name => {
    const png = await call('Page.captureScreenshot', {format: 'png'});
    fs.writeFileSync(path.join(output, name + '.png'), Buffer.from(png.data, 'base64'));
  };
  const keyboard = async key => {
    const definition = key === 'Tab' ? {key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9} :
      key === 'Enter' ? {key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13} :
        {key: ' ', code: 'Space', windowsVirtualKeyCode: 32};
    // A real Enter key sends a carriage-return character as well as key codes.
    // Without text Chromium delivers keydown/keyup but no keypress/click.
    const text = key === 'Enter' ? '\r' : key === 'Space' ? ' ' : undefined;
    await call('Input.dispatchKeyEvent', {type: 'keyDown', ...definition,
      ...(text ? {text, unmodifiedText: text} : {})});
    await call('Input.dispatchKeyEvent', {type: 'keyUp', ...definition});
  };
  const results = [];
  const inspectKeyboard = async () => {
    await navigate('guide-first-project');
    await evaluate(`window.__keyboardCopies = 0; window.__keyboardEvents = [];
      Object.defineProperty(navigator, 'clipboard', {configurable: true, value: {writeText: async () => {window.__keyboardCopies++;}}});
      for (const type of ['keydown', 'keypress', 'keyup', 'click']) {
        document.addEventListener(type, event => window.__keyboardEvents.push({type: event.type,
          key: event.key || null, code: event.code || null, trusted: event.isTrusted,
          target: event.target.className, focused: document.activeElement === document.querySelector('.code-copy-button'),
          copies: window.__keyboardCopies}), true);
      }
      document.querySelector('.code-copy-button').focus();`);
    await keyboard('Space'); await delay(10);
    const afterSpace = await evaluate(`({copies: window.__keyboardCopies,
      focused: document.activeElement === document.querySelector('.code-copy-button'),
      events: window.__keyboardEvents.slice()})`);
    await keyboard('Enter'); await delay(10);
    const afterEnter = await evaluate(`({copies: window.__keyboardCopies,
      focused: document.activeElement === document.querySelector('.code-copy-button'),
      events: window.__keyboardEvents.slice()})`);
    return {afterSpace, afterEnter};
  };
  try {
    const target = await call('Target.createTarget', {url: 'about:blank'}, null);
    session = (await call('Target.attachToTarget', {targetId: target.targetId, flatten: true}, null)).sessionId;
    await call('Page.enable'); await call('Runtime.enable'); await call('Log.enable');
    await call('Emulation.setFocusEmulationEnabled', {enabled: true});
    // Registered before page scripts, so this snapshot precedes automatic enhancement.
    await call('Page.addScriptToEvaluateOnNewDocument', {source: `
      document.addEventListener('DOMContentLoaded', () => {
        window.__rawCodeSamples = Array.from(document.querySelectorAll('main pre code'))
          .filter(code => code.textContent.trim()).map(code => code.textContent);
      });
    `});
    if (keyboardOnly) {
      const keyboardEvidence = await inspectKeyboard();
      fs.writeFileSync(path.join(output, 'code-copy-keyboard.json'), JSON.stringify(keyboardEvidence, null, 2) + '\n', {mode: 0o600});
      console.log(JSON.stringify(keyboardEvidence));
      assert.equal(keyboardEvidence.afterSpace.focused, true, 'Space activation dropped focus before subsequent Enter');
      assert.equal(keyboardEvidence.afterSpace.copies, 1, 'Space activation did not copy once');
      assert.equal(keyboardEvidence.afterEnter.copies, 2, 'Enter activation did not copy after Space');
      return;
    }
    for (const palette of ['light', 'dark']) for (const width of [1280, 390]) for (const page of pages) {
      await navigate(page, palette, width);
      const check = await evaluate(`(() => {
        const require = (ok, message) => {if (!ok) throw Error(message);};
        require(!!window.CommandemSite?.initCodeCopies, 'Missing shared initialization');
        const codes = Array.from(document.querySelectorAll('main pre code')).filter(code => code.textContent.trim());
        const raw = window.__rawCodeSamples;
        require(codes.length > 0, 'Fixture page has no sample code');
        require(JSON.stringify(codes.map(code => code.textContent)) === JSON.stringify(raw), 'Sample text changed');
        const count = document.querySelectorAll('.code-copy-button').length;
        require(count === codes.length, 'Missing or duplicated copy control');
        window.CommandemSite.initCodeCopies(document);
        require(document.querySelectorAll('.code-copy-button').length === count, 'Initialization is not idempotent');
        const bounds = [];
        for (const code of codes) {
          const wrapper = code.closest('.code-sample');
          require(!!wrapper, 'Missing code sample wrapper');
          const toolbar = wrapper.querySelector('.code-sample-toolbar');
          const button = wrapper.querySelector('.code-copy-button');
          require(!!toolbar && !!button && !code.closest('pre').contains(toolbar), 'Toolbar contaminates raw pre text');
          require(button.type === 'button' && button.textContent.trim() === 'Copy', 'Invalid initial action');
          require(/^Copy code sample \\d+$/.test(button.getAttribute('aria-label')), 'Missing stable sample identity');
          require(!button.hasAttribute('aria-pressed'), 'Momentary action incorrectly marked as toggle');
          require(!!wrapper.querySelector('[role="status"]'), 'Missing accessible clipboard status');
          const rect = button.getBoundingClientRect();
          require(rect.width >= 44 && rect.height >= 32, 'Copy control is too small');
          require(rect.x >= -1 && rect.right <= innerWidth + 1, 'Copy control extends outside viewport');
          bounds.push({width: rect.width, height: rect.height});
        }
        require(document.documentElement.scrollWidth <= innerWidth + 1, 'Document has horizontal overflow');
        const empty = document.createElement('pre');
        empty.innerHTML = '<code>   </code>'; document.querySelector('main').append(empty);
        window.CommandemSite.initCodeCopies(document);
        require(!empty.closest('.code-sample'), 'Empty code gained a useless copy control');
        empty.remove();
        document.querySelector('.code-copy-button').scrollIntoView({block: 'center', behavior: 'instant'});
        return {samples: count, bounds};
      })()`);
      // Real keyboard navigation must reach the copy control and render a focus cue.
      await evaluate(`document.querySelector('.code-copy-button').focus();`);
      await keyboard('Tab');
      await call('Input.dispatchKeyEvent', {type: 'keyDown', key: 'Shift', code: 'ShiftLeft', windowsVirtualKeyCode: 16, modifiers: 8});
      await call('Input.dispatchKeyEvent', {type: 'keyDown', key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9, modifiers: 8});
      await call('Input.dispatchKeyEvent', {type: 'keyUp', key: 'Tab', code: 'Tab', windowsVirtualKeyCode: 9, modifiers: 8});
      await call('Input.dispatchKeyEvent', {type: 'keyUp', key: 'Shift', code: 'ShiftLeft', windowsVirtualKeyCode: 16});
      const focused = await evaluate(`(() => {
        const button = document.querySelector('.code-copy-button'), style = getComputedStyle(button);
        return document.activeElement === button && button.matches(':focus-visible') &&
          style.outlineStyle !== 'none' && parseFloat(style.outlineWidth) >= 2;
      })()`);
      assert.equal(focused, true, page + ': missing keyboard focus indicator');
      await screenshot('copy-' + page + '-' + palette + '-' + width);
      assert.deepEqual(runtimeErrors, [], page + ': browser errors');
      results.push({page, palette, width, ...check, keyboardFocus: true});
    }

    await navigate('guide-first-project');
    const stateControls = await evaluate(`(async () => {
      const require = (ok, message) => {if (!ok) throw Error(message);};
      const button = document.querySelector('.code-copy-button'), wrapper = button.closest('.code-sample');
      const code = wrapper.querySelector('pre code'), status = wrapper.querySelector('[role="status"]');
      const originalText = code.textContent, label = button.getAttribute('aria-label');
      const originalSet = window.setTimeout, originalClear = window.clearTimeout;
      const flush = () => new Promise(resolve => originalSet(resolve, 0));
      let now = 0, next = 0, calls = [], complete, timers = new Map();
      const clipboard = value => Object.defineProperty(navigator, 'clipboard', {configurable: true, value});
      window.setTimeout = (fn, milliseconds) => {const id = ++next; timers.set(id, {fn, due: now + milliseconds}); return id;};
      window.clearTimeout = id => timers.delete(id);
      const advance = milliseconds => {
        now += milliseconds;
        for (const [id, timer] of Array.from(timers)) if (timer.due <= now) {timers.delete(id); timer.fn();}
      };
      const size = () => {const rect = button.getBoundingClientRect(); return [rect.width, rect.height];};
      const baseline = size();
      const idle = () => !button.hasAttribute('aria-disabled') && !button.hasAttribute('aria-busy');
      try {
        clipboard({writeText: text => {calls.push(text); return new Promise(resolve => {complete = resolve;});}});
        button.focus();
        button.click();
        require(button.getAttribute('aria-disabled') === 'true' && button.getAttribute('aria-busy') === 'true' &&
          !button.disabled && button.textContent.trim() === 'Copying…', 'Pending write is not visible or guarded');
        require(document.activeElement === button, 'Pending write dropped keyboard focus');
        require(!/Copied to/.test(status.textContent), 'Success announced before clipboard resolution');
        require(JSON.stringify(size()) === JSON.stringify(baseline), 'Pending state changes button geometry');
        button.click(); require(calls.length === 1, 'Pending write duplicated by repeated click');
        require(calls[0] === originalText, 'Copied UI text or altered source whitespace');
        complete(); await flush();
        require(idle() && button.textContent.trim() === 'Copied', 'Resolved write did not clear busy state and show success');
        require(document.activeElement === button, 'Resolved write dropped keyboard focus');
        require(/copied/i.test(status.textContent), 'Success is not announced');
        require(JSON.stringify(size()) === JSON.stringify(baseline), 'Success state changes button geometry');
        advance(900);
        clipboard({writeText: async text => {calls.push(text);}});
        button.click(); await flush(); advance(901);
        require(button.textContent.trim() === 'Copied', 'Older feedback timer reset a newer copy');
        advance(899); require(button.textContent.trim() === 'Copy', 'Success feedback did not reset');
        clipboard({writeText: async () => {throw Error('Synthetic clipboard denial');}});
        button.click(); await flush();
        require(button.textContent.trim() === 'Copy failed' && idle(), 'Denied write falsely succeeded or retained busy state');
        require(/manual|select/i.test(status.textContent), 'Failure has no manual-copy recovery');
        advance(10000); require(button.textContent.trim() === 'Copy failed', 'Clipboard error disappeared before recovery');
        require(JSON.stringify(size()) === JSON.stringify(baseline), 'Failure state changes button geometry');
        clipboard(undefined); button.click(); await flush();
        require(button.textContent.trim() === 'Copy failed' && idle(), 'Missing Clipboard API falsely succeeded or retained busy state');
        clipboard({writeText: async text => {calls.push(text);}});
        button.click(); await flush(); require(button.textContent.trim() === 'Copied' && idle(), 'Later success did not recover');
        advance(1800); require(button.textContent.trim() === 'Copy', 'Recovered success did not reset');
        require(code.textContent === originalText && button.getAttribute('aria-label') === label, 'Source or accessible identity changed');
        return {pending: true, pendingFocus: true, exactText: true, repeatedTimers: true,
          denied: true, missingAPI: true, recovery: true, stableGeometry: true};
      } finally {window.setTimeout = originalSet; window.clearTimeout = originalClear;}
    })()`);
    results.push({controls: stateControls});

    // Record delivered events as well as effects; a missing CDP keypress is not
    // evidence that a product button rejected a real keyboard interaction.
    const keyboardEvidence = await inspectKeyboard();
    assert.equal(keyboardEvidence.afterSpace.focused, true, 'Space activation dropped focus before subsequent Enter');
    assert.equal(keyboardEvidence.afterSpace.copies, 1, 'Space activation did not copy once');
    assert.equal(keyboardEvidence.afterEnter.copies, 2, 'Enter activation did not copy after Space');
    assert.equal(keyboardEvidence.afterEnter.events.filter(event => event.type === 'keypress').length,
      2, 'Keyboard verification did not deliver both characters');
    results.push({keyboardActivation: ['Space', 'Enter'], keyboardEvidence});

    // Use only a synthetic sample, never account values or private documentation.
    await navigate('guide-first-project');
    const fixture = 'sample --flag "quoted"\n  indented <text> & unicode ✓\n';
    await evaluate(`(() => {
      const pre = document.createElement('pre'), code = document.createElement('code');
      code.textContent = ${JSON.stringify(fixture)}; pre.append(code); document.querySelector('main').append(pre);
      window.CommandemSite.initCodeCopies(document);
      window.__roundtripButton = pre.closest('.code-sample').querySelector('.code-copy-button');
    })()`);
    let nativeClipboard;
    try {
      await call('Browser.grantPermissions', {origin: base, permissions: ['clipboardReadWrite', 'clipboardSanitizedWrite']}, null);
      const roundtrip = await evaluate(`(async () => {
        if (!navigator.clipboard?.readText || !navigator.clipboard?.writeText) return {available: false};
        window.__roundtripButton.click();
        for (let i = 0; i < 100 && window.__roundtripButton.getAttribute('aria-busy') === 'true'; i++)
          await new Promise(resolve => setTimeout(resolve, 20));
        return {available: true, label: window.__roundtripButton.textContent.trim(), text: await navigator.clipboard.readText()};
      })()`);
      if (!roundtrip.available) nativeClipboard = {status: 'unavailable', reason: 'Headless browser exposes no Clipboard API'};
      else {
        assert.equal(roundtrip.label, 'Copied', 'Native clipboard write failed');
        assert.equal(roundtrip.text, fixture, 'Native clipboard roundtrip changed sample bytes');
        nativeClipboard = {status: 'passed', exactText: true};
      }
    } catch (error) {
      if (/Permission|permission|NotAllowedError|not supported|unsupported/i.test(error.message))
        nativeClipboard = {status: 'unavailable', reason: 'Headless clipboard permission is unavailable'};
      else throw error;
    }
    results.push({nativeClipboard});

    await navigate('docs');
    const searchControl = await evaluate(`(async () => {
      const query = document.querySelector('#docs-query'), results = document.querySelector('#docs-search-results');
      if (!query || query.disabled || !results) throw Error('Docs search is unavailable');
      const search = () => {query.value = 'copied'; query.dispatchEvent(new Event('input', {bubbles: true}));};
      search();
      if (results.children.length !== 0) throw Error('Search control term occurs in baseline documentation');
      Object.defineProperty(navigator, 'clipboard', {configurable: true, value: {writeText: async () => {}}});
      const button = document.querySelector('.code-copy-button');
      button.click();
      await new Promise(resolve => setTimeout(resolve, 0));
      if (button.textContent.trim() !== 'Copied') throw Error('Docs search control never copied a sample');
      search();
      if (results.children.length !== 0) throw Error('Clipboard feedback polluted Docs search results');
      return {query: 'copied', before: 0, afterCopy: 0};
    })()`);
    results.push({searchControl});

    for (const palette of ['light', 'dark']) {
      await navigate('guide-first-project', palette, 390);
      await evaluate(`Object.defineProperty(navigator, 'clipboard', {configurable: true,
        value: {writeText: async () => {}}});
        document.querySelector('.code-copy-button').click();`);
      await delay(10);
      assert.equal(await evaluate(`document.querySelector('.code-copy-button').textContent.trim()`),
        'Copied', 'Success screenshot control never reached Copied');
      await evaluate(`document.querySelector('.code-copy-button').closest('.code-sample')
        .scrollIntoView({block: 'center', behavior: 'instant'});`);
      await screenshot('copy-feedback-copied-' + palette + '-390');
      await evaluate(`Object.defineProperty(navigator, 'clipboard', {configurable: true,
        value: {writeText: async () => {throw Error('Synthetic clipboard denial');}}});
        document.querySelector('.code-copy-button').click();`);
      await delay(10);
      assert.equal(await evaluate(`document.querySelector('.code-copy-button').textContent.trim()`),
        'Copy failed', 'Failure screenshot control never reached Copy failed');
      await screenshot('copy-feedback-failed-' + palette + '-390');
      results.push({page: 'guide-first-project', palette, width: 390, feedbackScreenshots: ['Copied', 'Copy failed']});
    }

    await call('Emulation.setScriptExecutionDisabled', {value: true});
    for (const page of ['docs', 'guide-first-project', 'reference-cli']) {
      await navigate(page, 'light', 390);
      const fallback = await evaluate(`(() => {
        const code = document.querySelector('main pre code');
        if (!code || !code.textContent.trim()) throw Error('No readable manual-copy source');
        if (document.querySelector('.code-copy-button')) throw Error('Broken action shown without JavaScript');
        const range = document.createRange(); range.selectNodeContents(code);
        const selection = getSelection(); selection.removeAllRanges(); selection.addRange(range);
        if (selection.toString() !== code.textContent) throw Error('Manual selection changed source');
        code.scrollIntoView({block: 'center', behavior: 'instant'});
        return {samples: document.querySelectorAll('main pre code').length, selectable: true};
      })()`);
      await screenshot('copy-no-js-' + page + '-390');
      results.push({page, noJavaScript: fallback});
    }
    await call('Emulation.setScriptExecutionDisabled', {value: false});
    fs.writeFileSync(path.join(output, 'code-copy-results.json'), JSON.stringify({schema: 1, live, results}, null, 2) + '\n', {mode: 0o600});
    console.log('Documentation code-copy browser checks passed: ' + results.length + ' observations; native clipboard ' + nativeClipboard.status + '.');
  } finally {
    try { await call('Browser.close', {}, null); } catch {}
    if (chrome.exitCode === null) {
      chrome.kill('SIGTERM');
      const stop = setTimeout(() => { if (chrome.exitCode === null) chrome.kill('SIGKILL'); }, 2000); stop.unref();
    }
    if (server) await new Promise(resolve => server.close(resolve));
  }
})().catch(error => { console.error(error.message); process.exitCode = 1; });
