/* Shared, dependency-free website controls. No storage or telemetry. */
(function (root) {
  'use strict';
  const copyStates = new WeakMap();
  async function copy(text, button) {
    let state = copyStates.get(button);
    if (!state) {
      state = {label: button.textContent, timer: null, pending: false};
      copyStates.set(button, state);
    }
    if (state.pending) return;
    root.clearTimeout(state.timer);
    state.pending = true;
    button.setAttribute('aria-disabled', 'true');
    button.setAttribute('aria-busy', 'true');
    button.textContent = 'Copying…';
    const container = button.closest('.dlg-body') || button.parentElement;
    let status = container.querySelector('.copy-status');
    if (!status) {
      status = document.createElement('span');
      status.className = 'copy-status';
      status.setAttribute('role', 'status');
      status.setAttribute('aria-live', 'polite');
      status.setAttribute('aria-atomic', 'true');
      container.appendChild(status);
    }
    status.textContent = 'Copying to your clipboard.';
    button.dataset.copyState = 'pending';
    try {
      if (!root.navigator.clipboard) throw new Error('Clipboard unavailable');
      await root.navigator.clipboard.writeText(text);
      button.textContent = 'Copied';
      button.dataset.copyState = 'success';
      status.textContent = 'Copied to your clipboard.';
      state.timer = root.setTimeout(function () {
        button.textContent = state.label;
        delete button.dataset.copyState;
        status.textContent = '';
      }, 1800);
    } catch (_) {
      button.textContent = 'Copy failed';
      button.dataset.copyState = 'error';
      status.textContent = 'Copy failed. Select the command or source text and copy it manually.';
    } finally {
      state.pending = false;
      button.removeAttribute('aria-disabled');
      button.removeAttribute('aria-busy');
    }
  }

  function initCodeCopies(scope) {
    const samples = (scope || document).querySelectorAll('main pre code');
    samples.forEach(function (code, index) {
      const pre = code.parentElement;
      if (pre.tagName !== 'PRE' || pre.closest('.code-sample') || !code.textContent.trim()) return;
      const wrapper = document.createElement('div');
      wrapper.className = 'code-sample';
      const toolbar = document.createElement('div');
      toolbar.className = 'code-sample-toolbar';
      const button = document.createElement('button');
      button.className = 'code-copy-button';
      button.type = 'button';
      button.textContent = 'Copy';
      button.setAttribute('aria-label', 'Copy code sample ' + (index + 1));
      button.addEventListener('click', function () { copy(code.textContent, button); });
      const status = document.createElement('span');
      status.className = 'copy-status';
      status.setAttribute('role', 'status');
      status.setAttribute('aria-live', 'polite');
      status.setAttribute('aria-atomic', 'true');
      toolbar.appendChild(status);
      toolbar.appendChild(button);
      pre.parentElement.insertBefore(wrapper, pre);
      wrapper.appendChild(toolbar);
      wrapper.appendChild(pre);
    });
  }

  async function registry(base, paths, deadline) {
    const status = document.getElementById('catalog-status');
    const report = function (message) { if (status) status.textContent = message; };
    if (root.location.protocol === 'file:') {
      report('Offline preview. Showing the bundled catalog; community freshness is unknown.');
      return [];
    }
    if (base !== '/api/registry') {
      report('Community catalog unavailable: invalid registry configuration. Showing the bundled catalog.');
      return [];
    }
    report('Showing the bundled catalog. Checking community updates...');
    let failures = 0;
    const rows = await Promise.all(paths.map(async function (path) {
      const controller = new AbortController();
      let timer;
      try {
        const timeout = new Promise(function (_, reject) {
          timer = root.setTimeout(function () { controller.abort(); reject(new Error('Timed out')); }, deadline || 4000);
        });
        const request = root.fetch(base + path, {signal: controller.signal, credentials: 'omit'})
          .then(function (response) {
            if (!response.ok) throw new Error('Registry unavailable');
            return response.json();
          }).then(function (data) {
            const key = path.split('/').pop();
            if (!data || !Array.isArray(data[key]) || data[key].length > 1000)
              throw new Error('Invalid registry response');
            return data;
          });
        return await Promise.race([request, timeout]);
      } catch (_) {
        failures += 1;
        return {};
      } finally { root.clearTimeout(timer); }
    }));
    report(failures ? 'Community updates incomplete (' + failures + ' source(s) unavailable). Bundled items remain available.' :
      'Community catalog checked for this visit. Bundled and community items are shown separately.');
    return rows;
  }

  /* Screenshot viewer: progressive enhancement over <a data-shot-viewer href="./shots/x.png">.
     Without this script the link opens the image itself. */
  const VIEWER_SELECTOR = 'a[data-shot-viewer]';
  const VIEWER_CSS = [
    '.shot-viewer{position:fixed;inset:0;z-index:2000;display:flex;align-items:center;justify-content:center;padding:56px 16px 16px;background:rgba(5,7,10,.88)}',
    '.shot-viewer[hidden]{display:none}',
    '.shot-viewer-figure{margin:0;display:flex;flex-direction:column;align-items:center;gap:12px;max-width:100%;max-height:100%}',
    '.shot-viewer-figure img{display:block;max-width:100%;max-height:calc(100vh - 150px);max-height:calc(100dvh - 150px);width:auto;height:auto;object-fit:contain;border-radius:8px;background:var(--card,#161b21)}',
    '.shot-viewer-caption{margin:0;max-width:80ch;color:#e8ebf0;font:14px/1.5 var(--sans,system-ui,sans-serif);text-align:center}',
    '.shot-viewer button{min-height:44px;min-width:44px;padding:8px 14px;border:1px solid rgba(255,255,255,.35);border-radius:8px;background:rgba(20,24,30,.9);color:#fff;font:600 14px/1.2 var(--sans,system-ui,sans-serif);cursor:pointer}',
    '.shot-viewer button:hover{background:rgba(60,70,84,.95)}',
    '.shot-viewer button:focus-visible{outline:2px solid #9bb6ff;outline-offset:2px}',
    '.shot-viewer-close{position:absolute;top:8px;right:8px}',
    '.shot-viewer-nav{display:flex;align-items:center;justify-content:center;gap:12px;color:#e8ebf0;font:14px/1 var(--sans,system-ui,sans-serif)}',
    '@media(prefers-reduced-motion:no-preference){.shot-viewer{animation:shot-viewer-in .16s ease-out}@keyframes shot-viewer-in{from{opacity:0}to{opacity:1}}}',
    '@media(prefers-reduced-motion:reduce){.shot-viewer,.shot-viewer *{animation:none!important;transition:none!important}}'
  ].join('\n');

  /* Pure helpers (unit-tested without a DOM). */
  function viewerStep(index, count, key) {
    if (!count) return -1;
    if (key === 'ArrowRight') return (index + 1) % count;
    if (key === 'ArrowLeft') return (index - 1 + count) % count;
    return index;
  }
  function viewerTrap(count, activeIndex, shift) {
    // Index to focus when Tab is pressed among `count` controls; activeIndex -1 means focus is outside.
    if (!count) return -1;
    if (activeIndex < 0) return shift ? count - 1 : 0;
    return shift ? (activeIndex - 1 + count) % count : (activeIndex + 1) % count;
  }
  function viewerItems(links) {
    const items = [];
    const seen = new Map();
    Array.prototype.forEach.call(links, function (link) {
      const href = link.getAttribute('href');
      if (!href) return;
      if (!seen.has(href)) {
        seen.set(href, items.length);
        items.push({href: href, caption: viewerCaption(link), link: link});
      }
    });
    return {items: items, indexOf: function (link) { return seen.get(link.getAttribute('href')); }};
  }
  function viewerCaption(link) {
    const image = link.querySelector && link.querySelector('img');
    if (image && image.getAttribute('alt')) return image.getAttribute('alt');
    const scope = link.closest && (link.closest('figure') || link.closest('.showcase') || link.parentElement);
    const near = scope && scope.querySelector && scope.querySelector('img');
    if (near && near.getAttribute('alt')) return near.getAttribute('alt');
    return (link.getAttribute('aria-label') || link.textContent || '').replace(/^Open full-size (image: )?/i, '').trim();
  }

  function createViewer(doc) {
    let overlay, image, caption, counter, controls, state = null;
    function build() {
      if (!doc.getElementById('shot-viewer-style')) {
        const style = doc.createElement('style');
        style.id = 'shot-viewer-style';
        style.textContent = VIEWER_CSS;
        doc.head.appendChild(style);
      }
      overlay = doc.createElement('div');
      overlay.className = 'shot-viewer';
      overlay.setAttribute('role', 'dialog');
      overlay.setAttribute('aria-modal', 'true');
      overlay.setAttribute('aria-label', 'Screenshot viewer');
      overlay.hidden = true;
      const close = doc.createElement('button');
      close.type = 'button'; close.className = 'shot-viewer-close';
      close.setAttribute('aria-label', 'Close screenshot viewer');
      close.textContent = 'Close';
      const figure = doc.createElement('figure');
      figure.className = 'shot-viewer-figure';
      image = doc.createElement('img');
      caption = doc.createElement('figcaption');
      caption.className = 'shot-viewer-caption';
      const nav = doc.createElement('div');
      nav.className = 'shot-viewer-nav';
      const prev = doc.createElement('button');
      prev.type = 'button'; prev.textContent = 'Previous';
      prev.setAttribute('aria-label', 'Previous screenshot');
      const next = doc.createElement('button');
      next.type = 'button'; next.textContent = 'Next';
      next.setAttribute('aria-label', 'Next screenshot');
      counter = doc.createElement('span');
      counter.setAttribute('aria-live', 'polite');
      nav.appendChild(prev); nav.appendChild(counter); nav.appendChild(next);
      figure.appendChild(image); figure.appendChild(caption); figure.appendChild(nav);
      overlay.appendChild(close); overlay.appendChild(figure);
      doc.body.appendChild(overlay);
      controls = [close, prev, next];
      close.addEventListener('click', hide);
      prev.addEventListener('click', function () { go('ArrowLeft'); });
      next.addEventListener('click', function () { go('ArrowRight'); });
      overlay.addEventListener('click', function (event) { if (event.target === overlay) hide(); });
    }
    function show(index) {
      const item = state.items[index];
      state.index = index;
      image.setAttribute('src', item.href);
      image.setAttribute('alt', item.caption);
      caption.textContent = item.caption;
      counter.textContent = (index + 1) + ' / ' + state.items.length;
      const single = state.items.length < 2;
      controls[1].hidden = single; controls[2].hidden = single;
    }
    function go(key) {
      if (state) show(viewerStep(state.index, state.items.length, key));
    }
    function hide() {
      if (!state) return;
      const trigger = state.trigger;
      overlay.hidden = true;
      doc.body.style.overflow = state.bodyOverflow;
      doc.removeEventListener('keydown', onKey, true);
      state = null;
      if (trigger && trigger.focus) trigger.focus();
    }
    function onKey(event) {
      if (!state) return;
      if (event.key === 'Escape') { event.preventDefault(); hide(); }
      else if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') { event.preventDefault(); go(event.key); }
      else if (event.key === 'Tab') {
        event.preventDefault();
        const visible = controls.filter(function (c) { return !c.hidden; });
        const target = viewerTrap(visible.length, visible.indexOf(doc.activeElement), event.shiftKey);
        if (target >= 0) visible[target].focus();
      }
    }
    function open(link) {
      if (!overlay) build();
      const found = viewerItems(doc.querySelectorAll(VIEWER_SELECTOR));
      const index = found.indexOf(link);
      if (index === undefined) return false;
      if (state) hide();
      state = {items: found.items, index: index, trigger: link, bodyOverflow: doc.body.style.overflow};
      doc.body.style.overflow = 'hidden';
      overlay.hidden = false;
      show(index);
      doc.addEventListener('keydown', onKey, true);
      controls[0].focus();
      return true;
    }
    function onClick(event) {
      if (event.defaultPrevented || event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
      const target = event.target;
      const link = target && target.closest && target.closest(VIEWER_SELECTOR);
      if (link && open(link)) event.preventDefault();
    }
    return {open: open, close: hide, onClick: onClick, isOpen: function () { return !!state; }};
  }

  function initViewer() {
    if (!document.querySelector(VIEWER_SELECTOR)) return;
    const viewer = createViewer(document);
    document.addEventListener('click', viewer.onClick);
  }
  root.CommandemSite = Object.freeze({copy: copy, registry: registry, initCodeCopies: initCodeCopies,
    viewerStep: viewerStep, viewerTrap: viewerTrap, viewerItems: viewerItems, viewerCaption: viewerCaption,
    createViewer: createViewer});
  function init() { initCodeCopies(); initViewer(); }
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', init);
  } else {
    init();
  }
}(window));
