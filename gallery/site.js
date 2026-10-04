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
  root.CommandemSite = Object.freeze({copy: copy, registry: registry, initCodeCopies: initCodeCopies});
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', function () { initCodeCopies(); });
  } else {
    initCodeCopies();
  }
}(window));
