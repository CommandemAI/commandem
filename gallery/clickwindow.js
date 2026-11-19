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

  cfg.screens.forEach(function (s, i) {
    var pane = el("div", "cw-pane", { id: "cw-pane-" + s.id });
    pane.hidden = true;
    var wrap = el("div", "cw-shot");
    wrap.appendChild(picture(s, i === 0));
    hot[s.id] = [];
    (s.hotspots || []).forEach(function (h) {
      if (!byId[h.target]) return;
      var b = el("button", "cw-hot", { type: "button", "aria-controls": "cw-stage", "aria-label": h.label, "data-target": h.target });
      b.style.cssText = "left:" + h.x + "%;top:" + h.y + "%;width:" + h.w + "%;height:" + h.h + "%";
      b.addEventListener("click", function () { show(h.target, true); });
      wrap.appendChild(b);
      hot[s.id].push(b);
    });
    pane.appendChild(wrap);
    stage.appendChild(pane);
    panes[s.id] = pane;
    var pb = el("button", "cw-pick", { type: "button", "aria-controls": "cw-stage", "data-target": s.id });
    pb.textContent = s.label;
    pb.addEventListener("click", function () { show(s.id, false); });
    picker.appendChild(pb);
    pick.push(pb);
  });

  var current = "";
  var narrow = window.matchMedia ? window.matchMedia("(max-width: 780px)") : { matches: false };
  /* The tab chips above the window always carry state. The active capture's
   * hotspots carry it too on wide screens, where they are shown. */
  function sync() {
    pick.forEach(function (b) {
      b.setAttribute("aria-pressed", b.getAttribute("data-target") === current ? "true" : "false");
    });
    Object.keys(hot).forEach(function (k) {
      hot[k].forEach(function (b) {
        if (!narrow.matches && k === current) b.setAttribute("aria-pressed", b.getAttribute("data-target") === current ? "true" : "false");
        else b.removeAttribute("aria-pressed");
      });
    });
  }
  if (narrow.addEventListener) narrow.addEventListener("change", sync);

  function show(id, keepFocus) {
    var s = byId[id];
    if (!s) return;
    var hadFocus = stage.contains(document.activeElement);
    for (var k in panes) panes[k].hidden = k !== id;
    /* A screen captured at a different size keeps its own shape. */
    stage.style.aspectRatio = s.width + " / " + s.height;
    current = id;
    sync();
    if (hadFocus && keepFocus) {
      var t = hot[id].filter(function (b) { return b.getAttribute("data-target") === id; })[0];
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
