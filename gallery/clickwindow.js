/* Clickable window: full window captures of the Commandem app, with
 * transparent buttons over the app's own toolbar items. Progressive enhancement
 * of [data-clickwindow]; without JS the static first image stays.
 * Reads window.COMMANDEM_CLICKWINDOW (clickwindow-manifest.js). No network. */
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
  var byId = {};
  cfg.screens.forEach(function (s) { byId[s.id] = s; });

  function picture(s, first) {
    /* s is a screen or one of its sidebar variants: both carry src, webp, alt, width, height. */
    var p = el("picture");
    if (s.dark) {
      var dm = "(prefers-color-scheme: dark)";
      if (s.dark.webp) p.appendChild(el("source", null, { srcset: s.dark.webp, type: "image/webp", media: dm }));
      p.appendChild(el("source", null, { srcset: s.dark.src, media: dm }));
    }
    if (s.webp) p.appendChild(el("source", null, { srcset: s.webp, type: "image/webp" }));
    var img = el("img", "cw-img", { src: s.src, alt: s.alt, width: s.width, height: s.height, decoding: "async" });
    if (!first) img.setAttribute("loading", "lazy");
    p.appendChild(img);
    return p;
  }

  var stage = el("div", "cw-stage", { id: "cw-stage" });
  if (cfg.stage) stage.style.aspectRatio = cfg.stage.width + " / " + cfg.stage.height;
  var picker = el("div", "cw-picker", { role: "group", "aria-label": "Choose a screen to show" });
  var status = el("p", "cw-sr", { role: "status", "aria-live": "polite" });
  var panes = {}, hot = {}, pick = [];

  /* Sidebar view: a screen may carry {expanded, collapsed} variants. The toggle is a hotspot
   * on the capture's own sidebar button (target "@sidebar") plus a real button beside the tab
   * chips (keyboard and touch). The state survives tab changes. */
  var VARIANTS = ["expanded", "collapsed"];
  var sidebar = cfg.defaultSidebar === "collapsed" ? "collapsed" : "expanded";
  var sbBtn = null;

  cfg.screens.forEach(function (s, i) {
    var pane = el("div", "cw-pane", { id: "cw-pane-" + s.id });
    pane.hidden = true;
    panes[s.id] = {};
    hot[s.id] = {};
    var vs = s.variants ? VARIANTS : ["expanded"];
    vs.forEach(function (name) {
      var v = s.variants ? s.variants[name] : s;
      var wrap = el("div", "cw-shot");
      wrap.hidden = name !== sidebar;
      wrap.setAttribute("data-variant", name);
      wrap.appendChild(picture(v, i === 0));
      hot[s.id][name] = [];
      (v.hotspots || []).forEach(function (h) {
        var toggle = h.target === "@sidebar";
        if (!toggle && !byId[h.target]) return;
        var b = el("button", toggle ? "cw-hot cw-hot-sidebar" : "cw-hot", { type: "button", "aria-controls": "cw-stage", "aria-label": toggle ? "Icon-only sidebar" : h.label, "data-target": h.target });
        b.style.cssText = "left:" + h.x + "%;top:" + h.y + "%;width:" + h.w + "%;height:" + h.h + "%";
        b.addEventListener("click", function () { if (toggle) setSidebar(sidebar === "expanded" ? "collapsed" : "expanded", true); else show(h.target, true); });
        wrap.appendChild(b);
        hot[s.id][name].push(b);
      });
      pane.appendChild(wrap);
      panes[s.id][name] = wrap;
    });
    stage.appendChild(pane);
    panes[s.id].pane = pane;
    var pb = el("button", "cw-pick", { type: "button", "aria-controls": "cw-stage", "data-target": s.id });
    pb.textContent = s.label;
    pb.addEventListener("click", function () { show(s.id, false); });
    picker.appendChild(pb);
    pick.push(pb);
  });
  if (cfg.screens.some(function (s) { return s.variants; })) {
    sbBtn = el("button", "cw-pick cw-sidebar", { type: "button", "aria-controls": "cw-stage", "aria-pressed": "false" });
    sbBtn.textContent = "Icon sidebar";
    sbBtn.addEventListener("click", function () { setSidebar(sidebar === "expanded" ? "collapsed" : "expanded", false); });
    picker.appendChild(sbBtn);
  }

  var current = "";
  var narrow = window.matchMedia ? window.matchMedia("(max-width: 780px)") : { matches: false };
  /* The tab chips above the window always carry state. The active capture's
   * hotspots carry it too on wide screens, where they are shown. */
  function sync() {
    pick.forEach(function (b) {
      b.setAttribute("aria-pressed", b.getAttribute("data-target") === current ? "true" : "false");
    });
    if (sbBtn) sbBtn.setAttribute("aria-pressed", sidebar === "collapsed" ? "true" : "false");
    Object.keys(hot).forEach(function (k) {
      VARIANTS.forEach(function (name) {
        (hot[k][name] || []).forEach(function (b) {
          var t = b.getAttribute("data-target");
          if (t === "@sidebar") { b.setAttribute("aria-pressed", sidebar === "collapsed" ? "true" : "false"); return; }
          if (!narrow.matches && k === current && name === sidebar) b.setAttribute("aria-pressed", t === current ? "true" : "false");
          else b.removeAttribute("aria-pressed");
        });
      });
    });
  }

  function setSidebar(name, fromHotspot) {
    if (name === sidebar) return;
    var hadFocus = stage.contains(document.activeElement);
    sidebar = name;
    for (var k in panes) VARIANTS.forEach(function (n) {
      if (!panes[k][n]) return;
      panes[k][n].hidden = n !== sidebar;
      /* A lazy image in a pane that was hidden would load late and flash blank. */
      if (n === sidebar) [].forEach.call(panes[k][n].querySelectorAll("img"), function (im) { im.loading = "eager"; });
    });
    sync();
    if (fromHotspot && hadFocus) {
      var t = (hot[current][sidebar] || []).filter(function (b) { return b.getAttribute("data-target") === "@sidebar"; })[0];
      if (t) t.focus();
    }
    status.textContent = (sidebar === "collapsed" ? "Icon-only sidebar" : "Full sidebar") + ", showing " + byId[current].label;
  }
  if (narrow.addEventListener) narrow.addEventListener("change", sync);

  function show(id, keepFocus) {
    var s = byId[id];
    if (!s) return;
    var hadFocus = stage.contains(document.activeElement);
    for (var k in panes) panes[k].pane.hidden = k !== id;
    /* A screen captured at a different size keeps its own shape. */
    stage.style.aspectRatio = s.width + " / " + s.height;
    current = id;
    sync();
    if (hadFocus && keepFocus) {
      var t = (hot[id][sidebar] || []).filter(function (b) { return b.getAttribute("data-target") === id; })[0];
      if (t) t.focus();
    }
    if (status.initialized) status.textContent = "Showing " + s.label + (s.placeholder ? " (placeholder capture, the real screen is coming)" : "");
    status.initialized = true;
  }

  stage.addEventListener("keydown", function (e) {
    var cur = document.activeElement;
    if (!cur || cur.className !== "cw-hot") return;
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
