package main

// webDashboardHTML is the self-contained HTML/CSS/JS for the commandem
// web dashboard. Mobile-first responsive layout, dark theme, inline
// everything (no CDN, no framework, no build step). The browser
// prompts for the bearer token on first load and stores it in
// sessionStorage.

var webDashboardHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, user-scalable=no">
<meta name="apple-mobile-web-app-capable" content="yes">
<meta name="mobile-web-app-capable" content="yes">
<meta name="apple-mobile-web-app-status-bar-style" content="black-translucent">
<meta name="apple-mobile-web-app-title" content="Commandem">
<link rel="manifest" href="/manifest.json">
<link rel="apple-touch-icon" sizes="180x180" href="/apple-touch-icon.png">
<link rel="icon" type="image/png" sizes="192x192" href="/icon-192.png">
<meta name="theme-color" content="#1a1a2e">
<title>Commandem</title>
<style>
:root {
  --bg: #1a1a2e;
  --bg-card: #16213e;
  --bg-input: #0f3460;
  --border: #1f3a5f;
  --text: #e0e0e0;
  --text-dim: #8892a4;
  --accent-orange: #e2703a;
  --accent-blue: #3a86ff;
  --accent-gray: #6c757d;
  --accent-green: #06d6a0;
  --accent-red: #ef476f;
  --radius: 10px;
  --shadow: 0 2px 8px rgba(0,0,0,0.3);
}
*, *::before, *::after { box-sizing: border-box; margin: 0; padding: 0; }
html { font-size: 16px; }
body {
  font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "Segoe UI",
    Roboto, Helvetica, Arial, sans-serif;
  background: var(--bg);
  color: var(--text);
  min-height: 100vh;
  min-height: 100dvh;
  -webkit-font-smoothing: antialiased;
}

/* ---- Auth screen ---- */
#auth-screen {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  min-height: 100vh;
  min-height: 100dvh;
  padding: 24px;
}
#auth-screen h1 {
  font-size: 1.75rem;
  font-weight: 700;
  margin-bottom: 8px;
  letter-spacing: -0.02em;
}
#auth-screen p {
  color: var(--text-dim);
  margin-bottom: 24px;
  font-size: 0.9rem;
}
#auth-screen input {
  width: 100%;
  max-width: 360px;
  padding: 14px 16px;
  font-size: 1rem;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--bg-input);
  color: var(--text);
  outline: none;
  margin-bottom: 12px;
}
#auth-screen input:focus { border-color: var(--accent-blue); }
#auth-screen button {
  width: 100%;
  max-width: 360px;
  padding: 14px;
  font-size: 1rem;
  font-weight: 600;
  border: none;
  border-radius: var(--radius);
  background: var(--accent-blue);
  color: #fff;
  cursor: pointer;
  min-height: 48px;
}
#auth-screen button:active { opacity: 0.85; }
#auth-error {
  color: var(--accent-red);
  font-size: 0.85rem;
  margin-top: 8px;
  min-height: 1.2em;
}

/* ---- Dashboard ---- */
#dashboard { display: none; padding: 0 0 80px 0; }
header {
  position: sticky;
  top: 0;
  z-index: 100;
  background: var(--bg);
  border-bottom: 1px solid var(--border);
  padding: 14px 16px;
  display: flex;
  align-items: center;
  justify-content: space-between;
}
header h1 {
  font-size: 1.25rem;
  font-weight: 700;
  letter-spacing: -0.02em;
  display: flex;
  align-items: center;
  gap: 8px;
}
/* Brand wordmark links home (reloads the dashboard root). */
header h1 a#brand-home {
  color: inherit;
  text-decoration: none;
  cursor: pointer;
}
header h1 a#brand-home:hover { opacity: 0.75; }
/* Project-detail drill-down + agent-queue views (richer remote web). */
.card-name.clickable { cursor: pointer; }
.card-name.clickable:hover { text-decoration: underline; }
.card-detail.hidden { display: none; }
.card-detail { padding: 8px 12px; border-top: 1px solid var(--border); font-size: 0.82rem; }
.d-row { margin: 3px 0; line-height: 1.5; }
.d-row b { color: var(--accent-gray); font-weight: 700; margin-right: 5px; text-transform: uppercase; font-size: 0.68rem; letter-spacing: 0.03em; }
.muted { color: var(--accent-gray); }
.chk { display: inline-block; padding: 1px 6px; border-radius: 4px; font-size: 0.72rem; margin: 1px 2px 1px 0; }
.chk.ok { background: rgba(46,160,67,0.18); color: #3fb950; }
.chk.fail { background: rgba(226,112,58,0.20); color: var(--accent-orange); }
.section.queue .section-header { color: var(--accent-blue); border-bottom: 1px solid rgba(58,134,255,0.15); }
.qrun { padding: 6px 12px; border-bottom: 1px solid var(--border); font-size: 0.85rem; }
.qphase { display: inline-block; padding: 1px 6px; border-radius: 4px; font-size: 0.68rem; background: rgba(58,134,255,0.15); color: var(--accent-blue); text-transform: uppercase; margin-right: 4px; }
.qhead { padding: 9px 12px 3px; font-size: 0.68rem; text-transform: uppercase; letter-spacing: 0.04em; color: var(--accent-gray); }
.qrcpt { padding: 4px 12px; font-size: 0.82rem; }
/* Read-only roadmap board */
.rmboard { display: flex; gap: 6px; padding: 8px 10px; overflow-x: auto; }
.rmcol { flex: 1 0 42%; min-width: 130px; background: rgba(255,255,255,0.02); border-radius: 8px; padding: 6px; }
.rmcolhead { font-size: 0.66rem; text-transform: uppercase; letter-spacing: 0.04em; font-weight: 700; padding: 2px 4px 6px; color: var(--text-dim); }
.rmcolhead.now { color: var(--accent-orange); }
.rmcolhead.next { color: var(--accent-blue); }
.rmcolhead.done { color: var(--accent-green); }
.rmcard { background: var(--bg-card); border: 1px solid var(--border); border-radius: 6px; padding: 6px 8px; margin-bottom: 6px; }
.rmtitle { font-size: 0.8rem; font-weight: 600; }
.rmmeta { font-size: 0.68rem; margin-top: 2px; }
.status-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  display: inline-block;
  flex-shrink: 0;
}
.status-dot.connected { background: var(--accent-green); }
.status-dot.disconnected { background: var(--accent-red); }
#last-updated {
  font-size: 0.75rem;
  color: var(--text-dim);
}

/* ---- Filter bar ---- */
#filter-row {
  position: sticky;
  top: 53px;
  z-index: 90;
  background: var(--bg);
  padding: 8px 16px;
  border-bottom: 1px solid var(--border);
}
#filter-input {
  width: 100%;
  padding: 10px 12px;
  font-size: 0.9rem;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--bg-input);
  color: var(--text);
  outline: none;
}
#filter-input:focus { border-color: var(--accent-blue); }

/* ---- Sections ---- */
.section { margin: 0; }
.section-header {
  padding: 10px 16px;
  font-size: 0.8rem;
  font-weight: 700;
  text-transform: uppercase;
  letter-spacing: 0.06em;
  display: flex;
  align-items: center;
  justify-content: space-between;
  cursor: pointer;
  -webkit-tap-highlight-color: transparent;
  user-select: none;
  min-height: 44px;
}
.section-header .count {
  font-weight: 400;
  opacity: 0.7;
}
.section-header .chevron {
  font-size: 0.7rem;
  transition: transform 0.2s;
}
.section-header .chevron.collapsed { transform: rotate(-90deg); }
.section.attention .section-header { color: var(--accent-orange); border-bottom: 1px solid rgba(226,112,58,0.2); }
.section.active .section-header { color: var(--accent-blue); border-bottom: 1px solid rgba(58,134,255,0.15); }
.section.idle .section-header { color: var(--accent-gray); border-bottom: 1px solid rgba(108,117,125,0.15); }
.section-body { overflow: hidden; }
.section-body.hidden { display: none; }

/* ---- Project cards ---- */
.card {
  padding: 14px 16px;
  border-bottom: 1px solid var(--border);
  background: var(--bg-card);
}
.card-top {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}
.card-info { flex: 1; min-width: 0; }
.card-name {
  font-weight: 600;
  font-size: 0.95rem;
  word-break: break-word;
}
.card-summary {
  font-size: 0.82rem;
  color: var(--text-dim);
  margin-top: 3px;
  word-break: break-word;
}
.card-tags {
  font-size: 0.75rem;
  color: var(--accent-blue);
  margin-top: 3px;
  word-break: break-word;
}
.card-suggest {
  font-size: 0.78rem;
  color: var(--accent-orange);
  margin-top: 5px;
  font-style: italic;
}
.card-actions {
  display: flex;
  gap: 6px;
  flex-shrink: 0;
  align-items: flex-start;
}
.btn {
  min-width: 44px;
  min-height: 44px;
  display: flex;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: transparent;
  color: var(--text);
  font-size: 1.1rem;
  cursor: pointer;
  -webkit-tap-highlight-color: transparent;
  position: relative;
}
.btn:active { background: var(--bg-input); }
.btn[title]::after {
  content: attr(title);
  position: absolute;
  display: none;
}

/* ---- Open sub-menu ---- */
.open-menu {
  display: none;
  padding: 8px 16px 4px;
  gap: 8px;
}
.open-menu.visible { display: flex; }
.open-menu .btn {
  flex: 1;
  font-size: 0.8rem;
  padding: 10px 4px;
  min-height: 44px;
  gap: 6px;
}
.open-menu .btn-icon { font-size: 1rem; }

/* ---- Loading ---- */
#loading {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 80px 24px;
}
.spinner {
  width: 32px;
  height: 32px;
  border: 3px solid var(--border);
  border-top-color: var(--accent-blue);
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}
@keyframes spin { to { transform: rotate(360deg); } }
#loading p { margin-top: 12px; color: var(--text-dim); font-size: 0.9rem; }

/* ---- Toast ---- */
#toast {
  position: fixed;
  bottom: 24px;
  left: 50%;
  transform: translateX(-50%);
  background: var(--bg-card);
  color: var(--text);
  padding: 12px 20px;
  border-radius: var(--radius);
  box-shadow: var(--shadow);
  border: 1px solid var(--border);
  font-size: 0.85rem;
  opacity: 0;
  pointer-events: none;
  transition: opacity 0.3s;
  z-index: 200;
  max-width: 90vw;
  text-align: center;
}
#toast.show { opacity: 1; pointer-events: auto; }

/* ---- Empty state ---- */
.empty {
  padding: 20px 16px;
  color: var(--text-dim);
  font-size: 0.85rem;
  text-align: center;
}

/* ---- Responsive ---- */
@media (min-width: 600px) {
  #dashboard { max-width: 640px; margin: 0 auto; }
  header { border-radius: 0 0 var(--radius) var(--radius); }
}
</style>
</head>
<body>

<!-- Auth -->
<div id="auth-screen">
  <h1>Commandem</h1>
  <p>Enter your bearer token to continue.</p>
  <input type="password" id="token-input" placeholder="Bearer token" autocomplete="off">
  <button id="auth-btn" type="button">Connect</button>
  <div id="auth-error"></div>
</div>

<!-- Dashboard -->
<div id="dashboard">
  <header>
    <h1><span class="status-dot disconnected" id="conn-dot"></span> <a href="/" id="brand-home">Commandem</a></h1>
    <button id="push-btn" type="button" title="Enable attention alerts on this device"
            style="display:none;background:none;border:1px solid var(--border);color:var(--text-dim);border-radius:6px;padding:2px 9px;cursor:pointer;font-size:15px;line-height:1">🔕</button>
    <span id="last-updated"></span>
  </header>

  <div id="filter-row" style="display:none">
    <input type="text" id="filter-input" placeholder="Filter projects..." autocomplete="off" autocapitalize="off" spellcheck="false">
  </div>

  <div id="loading"><div class="spinner"></div><p>Loading projects...</p></div>
  <div id="sections" style="display:none">
    <div class="section attention">
      <div class="section-header" data-section="attention">
        <span>Needs Attention <span class="count" id="count-attention"></span></span>
        <span class="chevron">&#9660;</span>
      </div>
      <div class="section-body" id="body-attention"></div>
    </div>
    <div class="section active">
      <div class="section-header" data-section="active">
        <span>Active <span class="count" id="count-active"></span></span>
        <span class="chevron">&#9660;</span>
      </div>
      <div class="section-body" id="body-active"></div>
    </div>
    <div class="section idle">
      <div class="section-header" data-section="idle">
        <span>Idle <span class="count" id="count-idle"></span></span>
        <span class="chevron collapsed">&#9660;</span>
      </div>
      <div class="section-body hidden" id="body-idle"></div>
    </div>
    <div class="section queue">
      <div class="section-header" data-section="queue">
        <span>Agent Queue <span class="count" id="count-queue"></span></span>
        <span class="chevron collapsed">&#9660;</span>
      </div>
      <div class="section-body hidden" id="body-queue"></div>
    </div>
    <div class="section roadmap">
      <div class="section-header" data-section="roadmap">
        <span>Roadmaps <span class="count" id="count-roadmap"></span></span>
        <span class="chevron collapsed">&#9660;</span>
      </div>
      <div class="section-body hidden" id="body-roadmap"></div>
    </div>
  </div>
</div>

<div id="toast"></div>

<script>
(function() {
  var token = '';
  var refreshTimer = null;
  var intervalMs = 5000;   // default until the server reports its --interval
  var lastData = null;     // last /api/status payload, for re-filtering without a refetch
  var filterText = '';

  // ---- Auth ----
  // localStorage (not sessionStorage) so the token survives a tab close --
  // a phone dashboard shouldn't re-prompt on every visit.
  // Key renamed polaris_token -> commandem_token with the rename. Read the
  // OLD key as a fallback and migrate in place, so a browser paired before the
  // rename stays signed in instead of being silently logged out.
  var stored = localStorage.getItem('commandem_token');
  if (!stored) {
    var legacy = localStorage.getItem('polaris_token');
    if (legacy) { stored = legacy; localStorage.setItem('commandem_token', legacy); localStorage.removeItem('polaris_token'); }
  }
  if (stored) {
    token = stored;
    showDashboard();
  }

  document.getElementById('auth-btn').addEventListener('click', doAuth);
  document.getElementById('token-input').addEventListener('keydown', function(e) {
    if (e.key === 'Enter') doAuth();
  });

  function doAuth() {
    var val = document.getElementById('token-input').value.trim();
    if (!val) return;
    token = val;
    // Test token by hitting /api/status.
    apiFetch('/api/status').then(function(resp) {
      if (resp.ok) {
        localStorage.setItem('commandem_token', token);
        showDashboard();
      } else {
        document.getElementById('auth-error').textContent =
          resp.status === 401 ? 'Invalid token.' : 'Connection failed (' + resp.status + ').';
        token = '';
      }
    }).catch(function() {
      document.getElementById('auth-error').textContent = 'Could not reach server.';
      token = '';
    });
  }

  function showDashboard() {
    document.getElementById('auth-screen').style.display = 'none';
    document.getElementById('dashboard').style.display = 'block';
    document.getElementById('filter-row').style.display = 'block';
    refreshAll();
    // Roadmaps are visible by default, so load them up front. The agent
    // queue section now starts COLLAPSED (see the "queue" section-body's
    // "hidden" class): /api/queue can return hundreds of historical runs
    // on a long-lived registry, so first paint must depend only on the
    // (small, fast) /api/status call -- loadQueue() fires on first expand,
    // the same lazy path "roadmap" already documented for itself below.
    loadRoadmap();
    startTimer();
  }

  // startTimer (re)arms the poll at the current intervalMs.
  function startTimer() {
    if (refreshTimer) clearInterval(refreshTimer);
    refreshTimer = setInterval(refreshAll, intervalMs);
  }

  // refreshAll polls status every tick, plus the queue/roadmap sections when
  // they're expanded (so their at-a-glance state stays live). Each load*
  // function below guards its own in-flight request, so a slow response
  // (a big queue payload, a loaded node) makes refreshAll skip that one
  // endpoint for a tick rather than stacking a second request behind the
  // first -- unbounded pile-up of overlapping polls is what starved
  // /api/status for ~25s on a loaded registry (see queuetimeline/web perf
  // investigation): every 5s tick fired a fresh /api/queue whether or not
  // the previous one had returned, and the browser's small per-origin
  // connection pool let the backlog crowd out the cheap status poll.
  function refreshAll() {
    loadStatus();
    if (!document.getElementById('body-queue').classList.contains('hidden')) loadQueue();
    if (!document.getElementById('body-roadmap').classList.contains('hidden')) loadRoadmap();
  }

  // ---- API helpers ----
  function apiFetch(path, opts) {
    opts = opts || {};
    var headers = Object.assign({ 'Authorization': 'Bearer ' + token }, opts.headers || {});
    return fetch(path, Object.assign({}, opts, { headers: headers }));
  }

  // ---- Status loading ----
  var statusInFlight = false;
  function loadStatus() {
    if (statusInFlight) return; // in-flight guard: skip this tick, don't pile up
    statusInFlight = true;
    apiFetch('/api/status').then(function(resp) {
      setConnected(resp.ok);
      if (!resp.ok) return null;
      return resp.json();
    }).then(function(data) {
      if (!data) return;
      render(data);
    }).catch(function() {
      setConnected(false);
    }).then(function() { statusInFlight = false; });
  }

  function setConnected(ok) {
    var dot = document.getElementById('conn-dot');
    dot.className = 'status-dot ' + (ok ? 'connected' : 'disconnected');
  }

  // ---- Rendering ----
  function render(data) {
    lastData = data;
    document.getElementById('loading').style.display = 'none';
    document.getElementById('sections').style.display = 'block';

    // Honor the server's --interval: if it differs from our poll cadence,
    // adopt it and re-arm the timer.
    if (data.refresh_ms && data.refresh_ms !== intervalMs) {
      intervalMs = data.refresh_ms;
      startTimer();
    }

    var att = filterProjects(data.attention);
    var act = filterProjects(data.active);
    var idle = filterProjects(data.idle);

    setCount('count-attention', att.length, data.attention.length);
    setCount('count-active', act.length, data.active.length);
    setCount('count-idle', idle.length, data.idle.length);

    renderSection('body-attention', att, true);
    renderSection('body-active', act, false);
    renderSection('body-idle', idle, false);

    var ts = data.ts ? new Date(data.ts) : new Date();
    document.getElementById('last-updated').textContent =
      ts.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  }

  // filterProjects narrows a bucket by the current filter (name/summary/tags).
  function filterProjects(list) {
    if (!filterText) return list || [];
    var q = filterText.toLowerCase();
    return (list || []).filter(function(p) {
      return (p.name && p.name.toLowerCase().indexOf(q) !== -1) ||
             (p.summary && p.summary.toLowerCase().indexOf(q) !== -1) ||
             (p.tags && p.tags.toLowerCase().indexOf(q) !== -1);
    });
  }

  // setCount shows the visible count, plus "/total" when a filter hides some.
  function setCount(id, shown, total) {
    document.getElementById(id).textContent =
      (filterText && shown !== total) ? '(' + shown + '/' + total + ')' : '(' + shown + ')';
  }

  function renderSection(id, projects, showSuggest) {
    var container = document.getElementById(id);
    if (!projects || projects.length === 0) {
      container.innerHTML = '<div class="empty">' + (filterText ? '(no matches)' : '(none)') + '</div>';
      return;
    }
    var html = '';
    for (var i = 0; i < projects.length; i++) {
      var p = projects[i];
      var menuId = 'menu-' + id + '-' + i;
      var detailId = 'detail-' + id + '-' + i;
      html += '<div class="card">';
      html += '<div class="card-top">';
      html += '<div class="card-info">';
      html += '<div class="card-name clickable" onclick="P.toggleDetail(\'' + escAttr(p.name) + '\',\'' + detailId + '\')">' + esc(p.name) + '</div>';
      html += '<div class="card-summary">' + esc(p.summary) + '</div>';
      if (p.tags) html += '<div class="card-tags">' + esc(p.tags.trim()) + '</div>';
      if (showSuggest && p.suggest) html += '<div class="card-suggest">' + esc(p.suggest) + '</div>';
      html += '</div>'; // card-info
      html += '<div class="card-actions">';
      html += '<button class="btn" title="Ack" onclick="P.dispatch(\'ack\',\'' + escAttr(p.name) + '\')">&#128263;</button>';
      html += '<button class="btn" title="Snooze" onclick="P.dispatch(\'snooze\',\'' + escAttr(p.name) + '\')">&#128340;</button>';
      html += '<button class="btn" title="Open" onclick="P.toggleMenu(\'' + menuId + '\')">&#8599;</button>';
      html += '</div>'; // card-actions
      html += '</div>'; // card-top
      html += '<div class="card-detail hidden" id="' + detailId + '"></div>';
      html += '<div class="open-menu" id="' + menuId + '">';
      html += '<button class="btn" onclick="P.dispatch(\'open\',\'' + escAttr(p.name) + '\')"><span class="btn-icon">&#9654;</span> Claude</button>';
      html += '<button class="btn" onclick="P.dispatch(\'open\',\'' + escAttr(p.name) + '\',{code:\'true\'})"><span class="btn-icon">&#128187;</span> VS Code</button>';
      html += '<button class="btn" onclick="P.dispatch(\'open\',\'' + escAttr(p.name) + '\',{terminal:\'true\'})"><span class="btn-icon">&#62;&gt;_</span> Terminal</button>';
      html += '</div>'; // open-menu
      html += '</div>'; // card
    }
    container.innerHTML = html;
  }

  function esc(s) {
    if (!s) return '';
    var d = document.createElement('div');
    d.appendChild(document.createTextNode(s));
    return d.innerHTML;
  }

  function escAttr(s) {
    // Escape backslashes FIRST, else a literal backslash in the value
    // can escape the quote we add and break out of the JS string.
    return s.replace(/\\/g, '\\\\').replace(/'/g, "\\'").replace(/"/g, '&quot;');
  }

  // ---- Filter ----
  document.getElementById('filter-input').addEventListener('input', function(e) {
    filterText = e.target.value.trim();
    if (lastData) render(lastData); // re-render locally, no refetch
  });

  // ---- Section toggle ----
  document.querySelectorAll('.section-header').forEach(function(el) {
    el.addEventListener('click', function() {
      var name = el.getAttribute('data-section');
      var body = document.getElementById('body-' + name);
      var chevron = el.querySelector('.chevron');
      if (body.classList.contains('hidden')) {
        body.classList.remove('hidden');
        chevron.classList.remove('collapsed');
      } else {
        body.classList.add('hidden');
        chevron.classList.add('collapsed');
      }
      // Lazy-load the agent queue / roadmaps the first time (and refresh) on expand.
      if (name === 'queue' && !body.classList.contains('hidden')) loadQueue();
      if (name === 'roadmap' && !body.classList.contains('hidden')) loadRoadmap();
    });
  });

  // ---- Dispatch ----
  function dispatch(action, project, flags) {
    var body = { action: action, project: project };
    if (flags) body.flags = flags;
    apiFetch('/api/dispatch', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body)
    }).then(function(resp) { return resp.json(); })
    .then(function(data) {
      if (data.ok) {
        var label = action.charAt(0).toUpperCase() + action.slice(1);
        showToast(label + 'ed ' + project);
        loadStatus();
      } else {
        showToast('Error: ' + (data.error || 'unknown'));
      }
    }).catch(function() {
      showToast('Network error');
    });
  }

  function toggleMenu(id) {
    var el = document.getElementById(id);
    if (!el) return;
    el.classList.toggle('visible');
  }

  // ---- Toast ----
  var toastTimer = null;
  function showToast(msg) {
    var el = document.getElementById('toast');
    el.textContent = msg;
    el.classList.add('show');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function() { el.classList.remove('show'); }, 2500);
  }

  // ---- PWA install prompt ----
  var deferredPrompt = null;
  window.addEventListener('beforeinstallprompt', function(e) {
    e.preventDefault();
    deferredPrompt = e;
  });

  // Register service worker for PWA installability.
  if ('serviceWorker' in navigator) {
    navigator.serviceWorker.register('/sw.js').catch(function() {});
  }

  // ---- Web Push: attention alerts to THIS device (iOS 16.4+ needs the PWA
  // added to the home screen first). The Go watcher sends on attention-enter. ----
  var pushBtn = document.getElementById('push-btn');
  function pushSupported() {
    return ('serviceWorker' in navigator) && ('PushManager' in window) && ('Notification' in window);
  }
  function urlBase64ToUint8Array(b64) {
    var pad = '='.repeat((4 - b64.length % 4) % 4);
    var s = (b64 + pad).replace(/-/g, '+').replace(/_/g, '/');
    var raw = atob(s), arr = new Uint8Array(raw.length);
    for (var i = 0; i < raw.length; i++) arr[i] = raw.charCodeAt(i);
    return arr;
  }
  function setPushBtn(on) {
    if (!pushBtn) return;
    pushBtn.textContent = on ? '🔔' : '🔕';
    pushBtn.title = on ? 'Attention alerts ON (tap to turn off)' : 'Enable attention alerts on this device';
  }
  function refreshPush() {
    if (!pushSupported() || !pushBtn) { if (pushBtn) pushBtn.style.display = 'none'; return; }
    pushBtn.style.display = 'inline-block';
    navigator.serviceWorker.ready
      .then(function(reg) { return reg.pushManager.getSubscription(); })
      .then(function(sub) { setPushBtn(!!sub); })
      .catch(function() {});
  }
  function togglePush() {
    if (!pushSupported()) return;
    navigator.serviceWorker.ready.then(function(reg) {
      return reg.pushManager.getSubscription().then(function(existing) {
        if (existing) {
          var ep = existing.endpoint;
          return existing.unsubscribe().then(function() {
            apiFetch('/api/push/unsubscribe', { method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ endpoint: ep }) });
            setPushBtn(false); showToast('Alerts off');
          });
        }
        return Notification.requestPermission().then(function(perm) {
          if (perm !== 'granted') { showToast('Permission denied'); return; }
          return apiFetch('/api/push/key')
            .then(function(r) { return r.ok ? r.json() : null; })
            .then(function(j) {
              if (!j || !j.key) { showToast('Push unavailable'); return; }
              return reg.pushManager.subscribe({ userVisibleOnly: true,
                applicationServerKey: urlBase64ToUint8Array(j.key) });
            })
            .then(function(sub) {
              if (!sub) return;
              return apiFetch('/api/push/subscribe', { method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify(sub) })
                .then(function(r) {
                  if (r.ok) { setPushBtn(true); showToast('Alerts on'); }
                  else { showToast('Subscribe failed'); }
                });
            });
        });
      });
    }).catch(function() { showToast('Push not available (add to Home Screen first)'); });
  }
  if (pushBtn) pushBtn.addEventListener('click', togglePush);
  refreshPush();

  // ---- Project detail drill-down (/api/project) ----
  function toggleDetail(name, detailId) {
    var el = document.getElementById(detailId);
    if (!el) return;
    if (!el.classList.contains('hidden')) { el.classList.add('hidden'); return; }
    el.classList.remove('hidden');
    el.innerHTML = '<span class="muted">Loading...</span>';
    apiFetch('/api/project?name=' + encodeURIComponent(name))
      .then(function(r) { return r.json(); })
      .then(function(d) {
        var h = '';
        if (d.git_branch) {
          h += '<div class="d-row"><b>branch</b> ' + esc(d.git_branch);
          if (d.git_dirty) h += ' &bull; dirty';
          if (d.git_ahead) h += ' &bull; &uarr;' + d.git_ahead;
          if (d.git_behind) h += ' &bull; &darr;' + d.git_behind;
          h += '</div>';
        }
        if (d.checks && d.checks.length) {
          h += '<div class="d-row"><b>checks</b> ';
          for (var i = 0; i < d.checks.length; i++) {
            h += '<span class="chk ' + (d.checks[i].ok ? 'ok' : 'fail') + '">' + esc(d.checks[i].name) + '</span> ';
          }
          h += '</div>';
        }
        if (d.suggest) h += '<div class="d-row"><b>next</b> ' + esc(d.suggest) + '</div>';
        if (d.working_dir) h += '<div class="d-row muted">' + esc(d.working_dir) + '</div>';
        el.innerHTML = h || '<span class="muted">no detail</span>';
      })
      .catch(function() { el.innerHTML = '<span class="muted">failed to load</span>'; });
  }

  // ---- Agent queue (/api/queue) ----
  var queueInFlight = false;
  function loadQueue() {
    if (queueInFlight) return; // in-flight guard: skip this tick, don't pile up
    queueInFlight = true;
    apiFetch('/api/queue').then(function(r) { return r.json(); }).then(renderQueue).catch(function() {})
      .then(function() { queueInFlight = false; });
  }
  function renderQueue(d) {
    var el = document.getElementById('body-queue');
    var runs = d.runs || [];
    // The server caps historical (done/failed/killed) runs by default and
    // reports the true uncapped total separately, so the header count
    // reads "227" even when only the most recent ~50 are actually sent.
    document.getElementById('count-queue').textContent = '(' + (d.total || runs.length) + ')';
    var h = '';
    if (runs.length) {
      for (var i = 0; i < runs.length; i++) {
        var r = runs[i];
        h += '<div class="qrun"><span class="qphase">' + esc(r.phase) + '</span> <b>' + esc(r.project) + '</b> ' + esc(r.task) + '</div>';
      }
      if (d.total && d.total > runs.length) {
        h += '<div class="qhead muted">+' + (d.total - runs.length) + ' older run' + (d.total - runs.length === 1 ? '' : 's') + ' not shown</div>';
      }
    } else {
      h += '<div class="empty">(no agent runs)</div>';
    }
    if (d.receipts && d.receipts.length) {
      h += '<div class="qhead">Recent receipts</div>';
      for (var j = 0; j < d.receipts.length; j++) {
        var rc = d.receipts[j];
        var bits = [];
        if (rc.turns) bits.push(rc.turns + 't');
        if (rc.cost_usd) bits.push('$' + rc.cost_usd.toFixed(2));
        if (rc.duration_s) bits.push(rc.duration_s + 's');
        if (rc.branch) bits.push(esc(rc.branch));
        h += '<div class="qrcpt"><b>' + esc(rc.project) + '</b> ' + esc(rc.reason);
        if (bits.length) h += ' <span class="muted">' + bits.join(' &middot; ') + '</span>';
        h += '</div>';
      }
    }
    el.innerHTML = h;
  }

  // ---- Roadmap rollup (/api/roadmap) ----
  var roadmapInFlight = false;
  function loadRoadmap() {
    if (roadmapInFlight) return; // in-flight guard: skip this tick, don't pile up
    roadmapInFlight = true;
    apiFetch('/api/roadmap').then(function(r) { return r.json(); }).then(renderRoadmap).catch(function() {})
      .then(function() { roadmapInFlight = false; });
  }
  function renderRoadmap(d) {
    var el = document.getElementById('body-roadmap');
    var projs = d.projects || [];
    document.getElementById('count-roadmap').textContent = '(' + projs.length + ')';
    var h = '';
    if (projs.length) {
      for (var i = 0; i < projs.length; i++) {
        var p = projs[i];
        var pct = p.missions_total ? Math.round(100 * p.missions_done / p.missions_total) : 0;
        h += '<div class="qrun"><b>' + esc(p.project) + '</b> <span class="muted">' + p.missions_done + '/' + p.missions_total + ' (' + pct + '%)</span>';
        if (p.now) h += ' <span class="qphase">' + esc(p.now) + '</span>';
        else if (p.missions_done === p.missions_total) h += ' <span class="muted">complete</span>';
        h += '</div>';
      }
      h += '<div class="qhead">' + d.active + ' active &middot; ' + d.missions_done + '/' + d.missions_total + ' Missions overall</div>';
      // Read-only kanban board of every mission, grouped by status.
      var cards = d.missions || [];
      if (cards.length) {
        var cols = ['later', 'next', 'now', 'done'];
        var labels = { later: 'Later', next: 'Next', now: 'Now', done: 'Done' };
        h += '<div class="rmboard">';
        for (var c = 0; c < cols.length; c++) {
          var st = cols[c];
          var inCol = cards.filter(function(k) { return k.status === st; });
          h += '<div class="rmcol"><div class="rmcolhead ' + st + '">' + labels[st] + ' <span class="muted">' + inCol.length + '</span></div>';
          for (var j = 0; j < inCol.length; j++) {
            var k = inCol[j];
            h += '<div class="rmcard"><div class="rmtitle">' + esc(k.title) + '</div><div class="rmmeta muted">' + esc(k.project);
            if (k.tasks_total) h += ' &middot; ' + (k.tasks_done || 0) + '/' + k.tasks_total;
            if (k.issue) h += ' &middot; #' + k.issue;
            if (k.due) h += ' &middot; ' + esc(k.due);
            h += '</div></div>';
          }
          h += '</div>';
        }
        h += '</div>';
      }
    } else {
      h += '<div class="empty">(no project roadmaps)</div>';
    }
    el.innerHTML = h;
  }

  // Export to global for inline onclick handlers.
  window.P = { dispatch: dispatch, toggleMenu: toggleMenu, toggleDetail: toggleDetail };
})();
</script>
</body>
</html>
`
