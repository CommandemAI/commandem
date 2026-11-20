/* Clickable window: full window captures of the Commandem app, with
 * transparent buttons over the app's own controls. Progressive enhancement
 * of [data-clickwindow]; without JS the static first image stays.
 * Reads window.COMMANDEM_CLICKWINDOW (clickwindow-manifest.js). No network.
 *
 * Model: screen x variant, where a variant is "<panes>-<sidebar>" (dual or single pane,
 * expanded or collapsed sidebar). Two toggles pick the variant and survive tab changes.
 * A state is a capture of an open menu, popover, sheet or filtered list over one screen
 * variant; it opens from a hotspot on the real control and closes on any click or Esc. */
(function () {
  "use strict";
  var mount = document.querySelector("[data-clickwindow]");
  var cfg = window.COMMANDEM_CLICKWINDOW;
  if (!mount || !cfg || !cfg.screens || !cfg.screens.length) return;

  function el(tag, cls, attrs) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    for (var k in (attrs || {})) n.setAttribute(k, attrs[k]);
    return n;
  }
  var byId = {}, stateById = {};
  cfg.screens.forEach(function (s) { byId[s.id] = s; });
  (cfg.states || []).forEach(function (s) { stateById[s.id] = s; });

  function picture(v, first) {
    /* v is a screen variant or a state: both carry src, webp, alt, width, height. */
    var p = el("picture");
    if (v.webp) p.appendChild(el("source", null, { srcset: v.webp, type: "image/webp" }));
    var img = el("img", "cw-img", { src: v.src, alt: v.alt, width: v.width, height: v.height, decoding: "async" });
    if (!first) img.setAttribute("loading", "lazy");
    p.appendChild(img);
    return p;
  }

  var stage = el("div", "cw-stage", { id: "cw-stage" });
  if (cfg.stage) stage.style.aspectRatio = cfg.stage.width + " / " + cfg.stage.height;
  var picker = el("div", "cw-picker", { role: "group", "aria-label": "Choose a screen to show" });
  var status = el("p", "cw-sr", { role: "status", "aria-live": "polite" });
  var panes = {}, hot = {}, pick = [], stateEls = {};

  var panesMode = cfg.defaultPanes === "single" ? "single" : "dual";
  var sidebar = cfg.defaultSidebar === "collapsed" ? "collapsed" : "expanded";
  var current = "", openState = "";
  var sbBtn = null, panesBtn = null, lastOpener = null;

  function variantKey() { return panesMode + "-" + sidebar; }

  cfg.screens.forEach(function (s, i) {
    var pane = el("div", "cw-pane", { id: "cw-pane-" + s.id });
    pane.hidden = true;
    panes[s.id] = { pane: pane, shots: {} };
    hot[s.id] = {};
    Object.keys(s.variants).forEach(function (key) {
      var v = s.variants[key];
      var wrap = el("div", "cw-shot");
      wrap.hidden = key !== variantKey();
      wrap.setAttribute("data-variant", key);
      wrap.appendChild(picture(v, i === 0));
      hot[s.id][key] = [];
      (v.hotspots || []).forEach(function (h) {
        var kind = h.target === "@sidebar" ? "sidebar" : h.target === "@panes" ? "panes" : h.state ? "state" : "screen";
        if (kind === "screen" && !byId[h.target]) return;
        if (kind === "state" && !stateById[h.state]) return;
        var label = kind === "sidebar" ? "Icon-only sidebar" : kind === "panes" ? "Single pane" : h.label;
        var b = el("button", "cw-hot" + (kind === "sidebar" || kind === "panes" ? " cw-hot-" + kind : ""),
          { type: "button", "aria-controls": "cw-stage", "aria-label": label, "data-target": h.state ? "state:" + h.state : h.target });
        b.style.cssText = "left:" + h.x + "%;top:" + h.y + "%;width:" + h.w + "%;height:" + h.h + "%";
        b.addEventListener("click", function () {
          if (kind === "sidebar") setSidebar(sidebar === "expanded" ? "collapsed" : "expanded", true);
          else if (kind === "panes") setPanes(panesMode === "dual" ? "single" : "dual", true);
          else if (kind === "state") showState(h.state, b);
          else show(h.target, true);
        });
        wrap.appendChild(b);
        hot[s.id][key].push(b);
      });
      pane.appendChild(wrap);
      panes[s.id].shots[key] = wrap;
    });
    stage.appendChild(pane);
    var pb = el("button", "cw-pick", { type: "button", "aria-controls": "cw-stage", "data-target": s.id });
    pb.textContent = s.label;
    pb.addEventListener("click", function () { show(s.id, false); });
    picker.appendChild(pb);
    pick.push(pb);
  });

  /* States: one full-size capture each; the whole image is the close button. */
  (cfg.states || []).forEach(function (st) {
    var box = el("div", "cw-state");
    box.hidden = true;
    box.id = "cw-state-" + st.id;
    box.appendChild(picture(st, false));
    var close = el("button", "cw-state-close", { type: "button", "aria-label": "Close " + st.label + " and return to the window" });
    close.addEventListener("click", function () { hideState(true); });
    box.appendChild(close);
    stage.appendChild(box);
    stateEls[st.id] = box;
  });

  var VIEW_TOGGLES = [
    ["sidebar", "Icon sidebar", function () { setSidebar(sidebar === "expanded" ? "collapsed" : "expanded", false); }, "cw-sidebar"],
    ["panes", "Single pane", function () { setPanes(panesMode === "dual" ? "single" : "dual", false); }, "cw-panes"]
  ];
  VIEW_TOGGLES.forEach(function (t) {
    var b = el("button", "cw-pick " + t[3], { type: "button", "aria-controls": "cw-stage", "aria-pressed": "false" });
    b.textContent = t[1];
    b.addEventListener("click", t[2]);
    picker.appendChild(b);
    if (t[0] === "sidebar") sbBtn = b; else panesBtn = b;
  });

  var narrow = window.matchMedia ? window.matchMedia("(max-width: 780px)") : { matches: false };

  function sync() {
    pick.forEach(function (b) {
      b.setAttribute("aria-pressed", b.getAttribute("data-target") === current ? "true" : "false");
    });
    sbBtn.setAttribute("aria-pressed", sidebar === "collapsed" ? "true" : "false");
    panesBtn.setAttribute("aria-pressed", panesMode === "single" ? "true" : "false");
    Object.keys(hot).forEach(function (k) {
      Object.keys(hot[k]).forEach(function (key) {
        hot[k][key].forEach(function (b) {
          var t = b.getAttribute("data-target");
          if (b.className.indexOf("cw-hot-sidebar") >= 0) { b.setAttribute("aria-pressed", sidebar === "collapsed" ? "true" : "false"); return; }
          if (b.className.indexOf("cw-hot-panes") >= 0) { b.setAttribute("aria-pressed", panesMode === "single" ? "true" : "false"); return; }
          if (!narrow.matches && k === current && key === variantKey() && t.indexOf("state:") !== 0) b.setAttribute("aria-pressed", t === current ? "true" : "false");
          else b.removeAttribute("aria-pressed");
        });
      });
    });
  }
  if (narrow.addEventListener) narrow.addEventListener("change", sync);

  function applyVariant() {
    var key = variantKey();
    for (var k in panes) {
      Object.keys(panes[k].shots).forEach(function (name) {
        var on = name === key;
        panes[k].shots[name].hidden = !on;
        /* A lazy image in a pane that was hidden would load late and flash blank. */
        if (on) [].forEach.call(panes[k].shots[name].querySelectorAll("img"), function (im) { im.loading = "eager"; });
      });
    }
  }

  function describe() {
    return (panesMode === "dual" ? "Dual pane" : "Single pane") + ", " + (sidebar === "collapsed" ? "icon-only sidebar" : "full sidebar");
  }

  function setSidebar(name, fromHotspot) {
    if (name === sidebar) return;
    var hadFocus = stage.contains(document.activeElement);
    hideState(false);
    sidebar = name;
    applyVariant();
    sync();
    refocus(fromHotspot && hadFocus, "cw-hot-sidebar");
    status.textContent = describe() + ", showing " + byId[current].label;
  }

  function setPanes(name, fromHotspot) {
    if (name === panesMode) return;
    var hadFocus = stage.contains(document.activeElement);
    hideState(false);
    panesMode = name;
    applyVariant();
    sync();
    refocus(fromHotspot && hadFocus, "cw-hot-panes");
    status.textContent = describe() + ", showing " + byId[current].label;
  }

  function refocus(yes, cls) {
    if (!yes) return;
    var t = (hot[current][variantKey()] || []).filter(function (b) { return b.className.indexOf(cls) >= 0; })[0];
    if (t) t.focus();
  }

  function show(id, keepFocus) {
    var s = byId[id];
    if (!s) return;
    var hadFocus = stage.contains(document.activeElement);
    hideState(false);
    for (var k in panes) panes[k].pane.hidden = k !== id;
    /* A screen captured at a different size keeps its own shape. */
    stage.style.aspectRatio = s.width + " / " + s.height;
    current = id;
    applyVariant();
    sync();
    if (hadFocus && keepFocus) {
      var t = (hot[id][variantKey()] || []).filter(function (b) { return b.getAttribute("data-target") === id; })[0];
      if (t) t.focus();
    }
    if (status.initialized) status.textContent = "Showing " + s.label + (s.placeholder ? " (placeholder capture, the real screen is coming)" : "");
    status.initialized = true;
  }

  function showState(id, opener) {
    var st = stateById[id];
    if (!st) return;
    hideState(false);
    openState = id;
    lastOpener = opener || null;
    stateEls[id].hidden = false;
    [].forEach.call(stateEls[id].querySelectorAll("img"), function (im) { im.loading = "eager"; });
    stateEls[id].querySelector(".cw-state-close").focus();
    status.textContent = st.label + " is open. Click anywhere or press Escape to close it.";
  }

  function hideState(restoreFocus) {
    if (!openState) return;
    stateEls[openState].hidden = true;
    openState = "";
    status.textContent = "Closed. " + describe() + ", showing " + byId[current].label;
    if (restoreFocus && lastOpener) lastOpener.focus();
  }

  document.addEventListener("keydown", function (e) {
    if (e.key === "Escape" && openState) { e.preventDefault(); hideState(true); }
  });

  stage.addEventListener("keydown", function (e) {
    var cur = document.activeElement;
    if (!cur || cur.className.indexOf("cw-hot") !== 0) return;
    var list = [].slice.call(cur.parentNode.querySelectorAll(".cw-hot"));
    var i = list.indexOf(cur), n = list.length, j;
    if (e.key === "ArrowRight" || e.key === "ArrowDown") j = (i + 1) % n;
    else if (e.key === "ArrowLeft" || e.key === "ArrowUp") j = (i + n - 1) % n;
    else if (e.key === "Home") j = 0;
    else if (e.key === "End") j = n - 1;
    else return;
    e.preventDefault();
    list[j].focus();
  });

  var cap = el("p", "caption cw-caption");
  cap.textContent = cfg.caption || "";
  var head = mount.querySelector(".sec-head");
  mount.textContent = "";
  if (head) mount.appendChild(head);
  mount.appendChild(picker);
  mount.appendChild(stage);
  mount.appendChild(status);
  mount.appendChild(cap);
  mount.classList.add("cw-ready");
  show(cfg.screens[0].id, false);
})();
