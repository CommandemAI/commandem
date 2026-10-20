#!/usr/bin/env node
// Reference acceptance checks through a private Chrome CDP pipe. No dependencies,
// provider calls, shared browser profile, app installation or public deployment.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const http = require('node:http');
const {spawn} = require('node:child_process');
const {pathToFileURL} = require('node:url');
const {StringDecoder} = require('node:string_decoder');
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));

const pages = ['reference', 'reference-navigation', 'reference-project',
  'reference-workspaces', 'reference-planning', 'reference-profiles',
  'reference-context', 'reference-collaboration', 'reference-settings',
  'reference-preferences', 'reference-cli'];

// This function also drives deliberately broken controls through the real DOM.
function inspectReference(page, enhanced) {
  const require = (ok, message) => { if (!ok) throw Error(message); };
  const article = document.querySelector('main article.prose');
  require(!!article, 'Missing reference article');
  const headings = Array.from(article.querySelectorAll('h2[id], h3[id]'));
  require(headings.length > 0, 'Missing named reference headings');
  const titles = headings.map(heading => Array.from(heading.childNodes)
    .filter(node => !node.classList?.contains('heading-permalink'))
    .map(node => node.textContent).join('').trim());
  require(titles.every(title => title.length > 0), 'Empty reference title');
  if (enhanced) {
    require(JSON.stringify(titles) === JSON.stringify(window.__referenceTitles),
      'Heading enhancement altered original title text');
    for (let i = 0; i < headings.length; i++) {
      const heading = headings[i];
      const links = heading.querySelectorAll('a.heading-permalink');
      require(links.length === 1, 'Missing or duplicated heading permalink: ' + heading.id);
      const link = links[0], style = getComputedStyle(link);
      require(link.getAttribute('href') === '#' + heading.id, 'Permalink target differs from heading');
      require(link.getAttribute('aria-label') === 'Link to ' + titles[i], 'Permalink has incorrect accessible name');
      require(link.tabIndex >= 0 && !link.hidden && style.display !== 'none' &&
        style.visibility !== 'hidden' && parseFloat(style.opacity) > 0,
      'Permalink is hidden or not keyboard reachable');
      require(link.textContent.trim() === '#', 'Unexpected permalink affordance');
      const rect = link.getBoundingClientRect();
      require(rect.width > 0 && rect.height > 0 && rect.x >= -1 && rect.right <= innerWidth + 1,
        'Permalink extends outside viewport');
    }
    if (typeof initHeadingLinks === 'function') {
      initHeadingLinks();
      require(article.querySelectorAll('.heading-permalink').length === headings.length,
        'Heading enhancement is not idempotent');
    }
  } else {
    require(article.querySelectorAll('.heading-permalink').length === 0,
      'Broken dynamic permalink shown without JavaScript');
  }
  const examples = Array.from(article.querySelectorAll('pre code')).filter(code =>
    code.closest('[data-reference-example]') && code.textContent.trim().length >= 20);
  const comparisons = Array.from(article.querySelectorAll('table[data-reference-example], [data-reference-example] table'))
    .filter(table => table.querySelectorAll('tr').length >= 3 && table.querySelector('th'));
  require(page === 'reference' || examples.length > 0 ||
    page === 'reference-preferences' && comparisons.length > 0,
  'Authored reference chapter lacks a meaningful example');
  const figures = Array.from(article.querySelectorAll('figure'));
  require(figures.length > 0, 'Reference page has no explanatory figure');
  for (const figure of figures) {
    const caption = figure.querySelector('figcaption');
    require(caption && caption.textContent.trim().length >= 20, 'Figure lacks a meaningful caption');
    const image = Array.from(figure.querySelectorAll('img')).some(img =>
      (img.getAttribute('alt') || '').trim().length >= 8 && img.complete && img.naturalWidth > 0);
    const list = Array.from(figure.querySelectorAll('ol, ul')).some(node =>
      node.querySelectorAll('li').length >= 2 && node.textContent.trim().length >= 30);
    const table = Array.from(figure.querySelectorAll('table')).some(node =>
      node.querySelectorAll('tr').length >= 3 && node.querySelector('th'));
    const vector = Array.from(figure.querySelectorAll('svg')).some(node =>
      (node.querySelector('title')?.textContent || node.getAttribute('aria-label') || '').trim().length >= 8);
    require(image || list || table || vector, 'Figure is decorative rather than explanatory');
  }
  const codes = Array.from(article.querySelectorAll('pre code')).filter(code => code.textContent.trim());
  if (enhanced) {
    require(JSON.stringify(codes.map(code => code.textContent)) === JSON.stringify(window.__referenceCode),
      'Code-copy toolbar changed snippet text');
    require(article.querySelectorAll('.code-copy-button').length === codes.length,
      'Missing or duplicated shared code-copy control');
    for (const code of codes) {
      const sample = code.closest('.code-sample');
      require(sample && sample.querySelector('.code-copy-button') && sample.querySelector('[role="status"]'),
        'Code example lacks shared copy status');
      require(!code.closest('pre').querySelector('.code-sample-toolbar'), 'Copy toolbar contaminates source text');
    }
  } else require(!article.querySelector('.code-copy-button'), 'Broken copy button shown without JavaScript');
  require(document.documentElement.scrollWidth <= innerWidth + 1, 'Document has horizontal overflow');
  return {headings: headings.length, examples: examples.length, comparisons: comparisons.length,
    figures: figures.length, codeSamples: codes.length, titles,
    contentReviewed: document.querySelector('meta[name="commandem-content-reviewed"]')?.content,
    contentSource: document.querySelector('meta[name="commandem-content-source"]')?.content};
}

(async () => {
  const output = process.argv[2], live = process.argv.includes('--live');
  if (!output || !path.isAbsolute(output) || !path.resolve(output).startsWith('/tmp/'))
    throw Error('Provide an explicit /tmp/ evidence directory');
  if (fs.existsSync(path.join(output, 'reference-richness-results.json')))
    throw Error('Use a fresh evidence directory so previous results are preserved');
  const root = path.resolve(__dirname, '../dist');
  for (const page of pages) if (!fs.existsSync(path.join(root, page + '.html')))
    throw Error('Build the reviewed reference before browser verification: ' + page);
  fs.mkdirSync(output, {recursive: true, mode: 0o700});
  const results = [], failures = [], externalAttempts = [];
  let current = 'startup', chrome, session, protocolError, server, runtimeErrors = [];
  const report = () => fs.writeFileSync(path.join(output, 'reference-richness-results.json'),
    JSON.stringify({schema: 1, live, pages, results, failures, externalAttempts}, null, 2) + '\n', {mode: 0o600});
  const environment = {...process.env};
  for (const key of ['GEMINI_API_KEY', 'OPENAI_API_KEY', 'ANTHROPIC_API_KEY']) delete environment[key];
  server = live ? null : http.createServer((req, res) => {
    let url, file;
    try {
      url = new URL(req.url, 'http://localhost');
      file = path.resolve(root, '.' + decodeURIComponent(url.pathname));
    } catch { res.writeHead(400); res.end(); return; }
    if (!file.startsWith(root + path.sep)) { res.writeHead(403); res.end(); return; }
    fs.readFile(file, (error, body) => {
      if (error) { res.writeHead(404); res.end(); return; }
      res.setHeader('Content-Type', ({'.html': 'text/html', '.js': 'text/javascript',
        '.css': 'text/css', '.svg': 'image/svg+xml', '.png': 'image/png',
        '.webp': 'image/webp', '.json': 'application/json'})[path.extname(file)] || 'application/octet-stream');
      res.end(body);
    });
  });
  if (server) await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const base = live ? 'https://commandem.app' : 'http://127.0.0.1:' + server.address().port;
  chrome = spawn('/Applications/Google Chrome.app/Contents/MacOS/Google Chrome', [
    '--headless=new', '--disable-gpu', '--no-first-run', '--no-default-browser-check',
    '--disable-background-networking', '--remote-debugging-pipe',
    // Use noninteractive OSCrypt test storage for this ephemeral QA profile.
    ...(process.platform === 'darwin' ? ['--use-mock-keychain'] : []),
    '--user-data-dir=' + fs.mkdtempSync(path.join(output, 'chrome-'))
  ], {env: environment, stdio: ['ignore', 'ignore', 'ignore', 'pipe', 'pipe']});
  let seq = 0, buffer = '';
  const decoder = new StringDecoder('utf8');
  const pending = new Map();
  const rejectPending = error => {
    for (const item of pending.values()) { clearTimeout(item.timer); item.reject(error); }
    pending.clear();
  };
  chrome.on('error', error => { protocolError = error; rejectPending(error); });
  chrome.on('exit', () => { protocolError = Error('Chrome exited'); rejectPending(protocolError); });
  chrome.stdio[4].on('data', chunk => {
    buffer += decoder.write(chunk); let end;
    while ((end = buffer.indexOf('\0')) >= 0) {
      const message = JSON.parse(buffer.slice(0, end)); buffer = buffer.slice(end + 1);
      if (message.sessionId === session && (message.method === 'Runtime.exceptionThrown' ||
          message.method === 'Runtime.consoleAPICalled' && message.params.type === 'error' ||
          message.method === 'Log.entryAdded' && message.params.entry.level === 'error'))
        runtimeErrors.push(message.method);
      if (message.sessionId === session && message.method === 'Network.requestWillBeSent' &&
          /^https?:/.test(message.params.request.url) && !message.params.request.url.startsWith(base + '/'))
        externalAttempts.push({case: current, origin: new URL(message.params.request.url).origin});
      if (pending.has(message.id)) {
        const item = pending.get(message.id); pending.delete(message.id); clearTimeout(item.timer);
        message.error ? item.reject(Error(JSON.stringify(message.error))) : item.resolve(message.result);
      }
    }
  });
  const call = (method, params = {}, sid = session) => new Promise((resolve, reject) => {
    if (protocolError) { reject(protocolError); return; }
    const id = ++seq, timer = setTimeout(() => { pending.delete(id); reject(Error('CDP timeout: ' + method)); }, 30000);
    pending.set(id, {resolve, reject, timer});
    chrome.stdio[3].write(JSON.stringify({id, method, params, ...(sid ? {sessionId: sid} : {})}) + '\0');
  });
  const evaluate = async expression => {
    const result = await call('Runtime.evaluate', {expression, returnByValue: true,
      awaitPromise: true, userGesture: true});
    if (result.exceptionDetails) throw Error(result.exceptionDetails.text + ' ' + JSON.stringify(result.exceptionDetails.exception));
    return result.result.value;
  };
  const inspect = (page, enhanced = true) => evaluate('(' + inspectReference + ')(' + JSON.stringify(page) + ',' + enhanced + ')');
  const loadFigures = async () => {
    // Native lazy images do not load merely because the document is complete.
    // Exercise scrolling, not a synthetic eager-loading attribute override.
    const count = await evaluate(`document.querySelectorAll('main article.prose figure').length`);
    for (let i = 0; i < count; i++) {
      await evaluate(`document.querySelectorAll('main article.prose figure')[${i}]
        .scrollIntoView({block: 'center', behavior: 'instant'})`);
      let loaded = false;
      for (let retry = 0; retry < 100; retry++) {
        if (await evaluate(`Array.from(document.querySelectorAll('main article.prose figure')[${i}]
          .querySelectorAll('img')).every(image => image.complete && image.naturalWidth > 0)`)) {
          loaded = true; break;
        }
        await delay(50);
      }
      assert(loaded, 'Figure image did not load after scrolling into view');
    }
  };
  const screenshot = async name => {
    const png = await call('Page.captureScreenshot', {format: 'png'});
    fs.writeFileSync(path.join(output, name + '.png'), Buffer.from(png.data, 'base64'), {mode: 0o600});
  };
  const key = async (name, shift = false) => {
    const definition = name === 'Tab' ? {key: name, code: name, windowsVirtualKeyCode: 9} :
      {key: name, code: name, windowsVirtualKeyCode: 13, text: '\r', unmodifiedText: '\r'};
    await call('Input.dispatchKeyEvent', {type: 'keyDown', ...definition, modifiers: shift ? 8 : 0});
    await call('Input.dispatchKeyEvent', {type: 'keyUp', ...definition, modifiers: shift ? 8 : 0});
  };
  const navigate = async (page, palette = 'light', width = 1280, offline = false) => {
    current = page + '-' + palette + '-' + width + (offline ? '-offline' : ''); runtimeErrors = [];
    await call('Emulation.setDeviceMetricsOverride', {width, height: 1000, deviceScaleFactor: 1, mobile: false});
    await call('Emulation.setEmulatedMedia', {features: [{name: 'prefers-color-scheme', value: palette},
      {name: 'prefers-reduced-motion', value: 'reduce'}]});
    const url = offline ? pathToFileURL(path.join(root, page + '.html')).href :
      base + '/' + page + (live ? '' : '.html');
    await call('Page.navigate', {url});
    for (let i = 0; i < 100; i++) {
      if (await evaluate(`location.href.split('#')[0] === ${JSON.stringify(url)} && document.readyState === 'complete'`)) return;
      await delay(100);
    }
    throw Error('Reference page did not finish loading: ' + page);
  };
  const clickLink = async selector => {
    const location = await evaluate(`(() => {
      const link = document.querySelector(${JSON.stringify(selector)}); if (!link) throw Error('Missing native link');
      link.scrollIntoView({block: 'center', behavior: 'instant'});
      const rect = link.getBoundingClientRect(); return {x: rect.x + rect.width / 2, y: rect.y + rect.height / 2};
    })()`);
    await call('Input.dispatchMouseEvent', {type: 'mousePressed', button: 'left', clickCount: 1, ...location});
    await call('Input.dispatchMouseEvent', {type: 'mouseReleased', button: 'left', clickCount: 1, ...location});
    await delay(50);
  };
  const checkAnchor = async selector => {
    const expected = await evaluate(`new URL(document.querySelector(${JSON.stringify(selector)}).href).hash`);
    await clickLink(selector);
    let arrived = false;
    for (let i = 0; i < 100; i++) {
      if (await evaluate(`location.hash === ${JSON.stringify(expected)} && document.readyState === 'complete' &&
          !!document.getElementById(decodeURIComponent(location.hash.slice(1)))`)) { arrived = true; break; }
      await delay(50);
    }
    assert(arrived, 'Native anchor navigation did not reach its target');
    const landing = await evaluate(`(() => {
      const id = decodeURIComponent(location.hash.slice(1)), heading = document.getElementById(id);
      if (!heading) throw Error('Native anchor has no target');
      const rect = heading.getBoundingClientRect();
      return {hash: location.hash, id, top: rect.top, bottom: rect.bottom, height: innerHeight};
    })()`);
    assert.equal(landing.hash, expected, 'Native anchor did not navigate');
    assert(landing.top >= -1 && landing.top < landing.height && landing.bottom > 0,
      'Anchor target is outside the visible viewport');
    return landing;
  };
  try {
    const target = await call('Target.createTarget', {url: 'about:blank'}, null);
    session = (await call('Target.attachToTarget', {targetId: target.targetId, flatten: true}, null)).sessionId;
    await call('Page.enable'); await call('Runtime.enable'); await call('Log.enable'); await call('Network.enable');
    await call('Emulation.setFocusEmulationEnabled', {enabled: true});
    await call('Page.addScriptToEvaluateOnNewDocument', {source: `
      document.addEventListener('DOMContentLoaded', () => {
        const article = document.querySelector('main article.prose');
        window.__referenceTitles = Array.from(article?.querySelectorAll('h2[id], h3[id]') || [])
          .map(heading => heading.textContent.trim());
        window.__referenceCode = Array.from(article?.querySelectorAll('pre code') || [])
          .filter(code => code.textContent.trim()).map(code => code.textContent);
      });`});
    for (const palette of ['light', 'dark']) for (const width of [1280, 390]) for (const page of pages) {
      await navigate(page, palette, width);
      await loadFigures();
      const richness = await inspect(page);
      const landing = await checkAnchor('main article.prose .heading-permalink');
      const boundsBeforeFocus = await evaluate(`(() => {
        const rect = document.querySelector('main article.prose .heading-permalink').getBoundingClientRect();
        return [rect.x + scrollX, rect.y + scrollY, rect.width, rect.height];
      })()`);
      await evaluate(`document.querySelector('main article.prose .heading-permalink').focus()`);
      await key('Tab'); await key('Tab', true);
      const focused = await evaluate(`(() => {
        const link = document.querySelector('main article.prose .heading-permalink'), style = getComputedStyle(link);
        return document.activeElement === link && link.matches(':focus-visible') &&
          style.outlineStyle !== 'none' && parseFloat(style.outlineWidth) >= 2;
      })()`);
      assert(focused, page + ': heading permalink lacks keyboard focus cue');
      const boundsAfterFocus = await evaluate(`(() => {
        const rect = document.querySelector('main article.prose .heading-permalink').getBoundingClientRect();
        return [rect.x + scrollX, rect.y + scrollY, rect.width, rect.height];
      })()`);
      assert(boundsBeforeFocus.every((value, i) => Math.abs(value - boundsAfterFocus[i]) < 0.2),
        page + ': keyboard focus changes permalink geometry');
      const document = await call('DOM.getDocument');
      const heading = await call('DOM.querySelector', {nodeId: document.root.nodeId, selector: 'main article.prose h2[id], main article.prose h3[id]'});
      const ax = await call('Accessibility.getPartialAXTree', {nodeId: heading.nodeId, fetchRelatives: false});
      const namedHeading = ax.nodes.find(node => node.role?.value === 'heading');
      assert.equal(namedHeading?.name?.value, richness.titles[0], page + ': accessible heading title changed');
      await screenshot('anchor-' + current);
      if (richness.codeSamples) {
        const copy = await evaluate(`(async () => {
          const button = document.querySelector('main article.prose .code-copy-button');
          const code = button.closest('.code-sample').querySelector('pre code'), source = code.textContent;
          let received;
          Object.defineProperty(navigator, 'clipboard', {configurable: true, value: {
            writeText: async value => { received = value; }
          }});
          button.click(); await new Promise(resolve => setTimeout(resolve, 0));
          if (received !== source || code.textContent !== source || button.textContent.trim() !== 'Copied')
            throw Error('Shared copy action did not preserve the snippet');
          button.closest('.code-sample').scrollIntoView({block: 'center', behavior: 'instant'});
          return {exactText: true, status: button.textContent.trim()};
        })()`);
        richness.copy = copy;
        await screenshot('example-' + current);
      }
      await evaluate(`document.querySelector('main article.prose figure').scrollIntoView({block: 'center', behavior: 'instant'})`);
      await screenshot('figure-' + current);
      assert.deepEqual(runtimeErrors, [], page + ': unexpected browser error');
      results.push({page, palette, width, ...richness, landing, keyboardFocus: true, accessibleHeading: true});
      report();
    }

    await navigate('reference-cli');
    const seeAlso = await evaluate(`(() => {
      const paragraphs = Array.from(document.querySelectorAll('main article.prose p'))
        .filter(paragraph => /See also:/i.test(paragraph.textContent));
      if (!paragraphs.length) throw Error('CLI see-also contract has no examples');
      return paragraphs.map(paragraph => {
        const suffix = paragraph.textContent.split(/See also:/i)[1];
        const names = suffix.replace(/[.\\s]+$/, '').split(',').map(value => value.trim());
        const linked = Array.from(paragraph.querySelectorAll('a[href]'))
          .filter(link => /#command-/.test(link.getAttribute('href')));
        if (linked.length < names.length) throw Error('CLI see-also command is plain text rather than linked');
        return {commands: names, targets: linked.map(link => link.getAttribute('href'))};
      });
    })()`);
    await checkAnchor('main article.prose p a[href*="#command-"]');
    results.push({cliSeeAlso: seeAlso, nativeNavigation: true});
    await navigate('reference-settings');
    const settingsLink = await evaluate(`Array.from(document.querySelectorAll('main article.prose a[href]'))
      .find(link => /shortcut/i.test(link.textContent))?.getAttribute('href')`);
    assert(settingsLink && /reference-navigation\.html#shortcuts$/.test(settingsLink), 'Settings shortcut reference lacks a precise deep link');
    await checkAnchor('main article.prose a[href*="reference-navigation.html#shortcuts"]');
    results.push({settingsShortcut: settingsLink, nativeNavigation: true});
    await navigate('reference-context');
    const capabilities = await evaluate(`Array.from(document.querySelectorAll('main article.prose a[href]'))
      .filter(link => /capabilities\\.html#/.test(link.getAttribute('href'))).map(link => link.getAttribute('href'))`);
    assert(capabilities.length > 0, 'Context provider boundary lacks precise capability target');
    await checkAnchor('main article.prose a[href*="capabilities.html#"]');
    results.push({contextCapabilities: capabilities, nativeNavigation: true});

    // The audit must actually reject absent content and broken geometry.
    for (const [name, mutation, message] of [
      ['missing-example', `document.querySelectorAll('main article.prose [data-reference-example]').forEach(node => node.remove())`, 'meaningful example'],
      ['missing-figure', `document.querySelectorAll('main article.prose figure').forEach(node => node.remove())`, 'explanatory figure'],
      ['missing-permalink', `document.querySelector('main article.prose .heading-permalink').remove()`, 'permalink'],
      ['overflow', `document.querySelector('main article.prose').style.minWidth = '1800px'`, 'viewport|overflow']
    ]) {
      await navigate('reference-project', 'light', 390); await loadFigures(); await evaluate(mutation);
      let rejected;
      try { await inspect('reference-project'); } catch (error) { rejected = error.message; }
      assert(rejected && new RegExp(message).test(rejected), 'Broken ' + name + ' control was not rejected');
      results.push({control: name, rejected: true, cause: rejected});
    }

    // file:// with scripts disabled proves direct-disk preview independently of
    // the web server's route resolution. All HTTP(S) requests are blocked here.
    await call('Network.setBlockedURLs', {urls: ['http://*', 'https://*']});
    await call('Emulation.setScriptExecutionDisabled', {value: true});
    for (const page of pages) {
      await navigate(page, 'light', 390, true);
      await loadFigures();
      const fallback = await inspect(page, false);
      if (fallback.codeSamples) {
        assert(await evaluate(`(() => {
          const code = document.querySelector('main article.prose pre code'), range = document.createRange();
          range.selectNodeContents(code); getSelection().removeAllRanges(); getSelection().addRange(range);
          return getSelection().toString() === code.textContent;
        })()`), 'Offline code is not selectable');
      }
      const staticSelector = await evaluate(`document.querySelector('.toc a[href^="#"]') ?
        '.toc a[href^="#"]' : 'main a[href*=".html#"]'`);
      const landing = await checkAnchor(staticSelector);
      await screenshot('offline-' + page + '-390');
      results.push({page, offlineFile: true, noJavaScript: true, externalRequestsBlocked: true, ...fallback, landing});
      report();
    }
    await call('Emulation.setScriptExecutionDisabled', {value: false});
    report();
    console.log('Reference browser checks passed: ' + results.length + ' observations across ' + pages.length + ' pages.');
  } catch (error) {
    failures.push({case: current, message: error.message}); report();
    try { await screenshot('failed-' + current); } catch {}
    throw error;
  } finally {
    try { await call('Browser.close', {}, null); } catch {}
    if (chrome.exitCode === null) {
      chrome.kill('SIGTERM');
      const stop = setTimeout(() => { if (chrome.exitCode === null) chrome.kill('SIGKILL'); }, 2000); stop.unref();
    }
    if (server) await new Promise(resolve => server.close(resolve));
  }
})().catch(error => { console.error(error.message); process.exitCode = 1; });
