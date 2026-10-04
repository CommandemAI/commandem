/* Shared, dependency-free website controls. No storage or telemetry. */
(function (root) {
  'use strict';
  async function copy(text, button) {
    const prior = button.textContent;
    const container = button.closest('.dlg-body') || button.parentElement;
    let status = container.querySelector('.copy-status');
    if (!status) {
      status = document.createElement('p');
      status.className = 'copy-status';
      status.setAttribute('role', 'status');
      container.appendChild(status);
    }
    try {
      if (!root.navigator.clipboard) throw new Error('Clipboard unavailable');
      await root.navigator.clipboard.writeText(text);
      button.textContent = 'Copied';
      status.textContent = 'Copied to your clipboard.';
    } catch (_) {
      button.textContent = 'Copy failed';
      status.textContent = 'Copy failed. Select the command or source text and copy it manually.';
    }
    root.setTimeout(function () { button.textContent = prior; }, 1800);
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
  root.CommandemSite = Object.freeze({copy: copy, registry: registry});
}(window));
