/* Clickable window: switches between captures of the Commandem app.
 * Progressive enhancement of [data-clickwindow]: without JS the mount keeps its
 * static first image. Reads window.COMMANDEM_CLICKWINDOW (clickwindow-manifest.js).
 * No network, no inline handlers, no dependencies. */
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

  var win = el("div", "cw-window");
  var bar = el("div", "cw-titlebar", { "aria-hidden": "true" });
  bar.appendChild(el("span", "cw-dots")).innerHTML = "<i></i><i></i><i></i>";
  bar.appendChild(el("span", "cw-title")).textContent = "Commandem";
  var body = el("div", "cw-body");
  var side = el("div", "cw-side", { role: "group", "aria-label": "Commandem sidebar" });
  var main = el("div", "cw-main");
  var tools = el("div", "cw-tools", { role: "group", "aria-label": "Commandem toolbar" });
  var stage = el("div", "cw-stage", { id: "cw-stage", role: "region", "aria-label": "Screen preview" });
  var status = el("p", "cw-sr", { role: "status", "aria-live": "polite" });
  var now = el("p", "cw-now");
  if (cfg.stage) stage.style.aspectRatio = cfg.stage.width + " / " + cfg.stage.height;

  var buttons = [], panes = {}, groups = { toolbar: [], sidebar: [] };
  cfg.screens.forEach(function (s, i) {
    var g = s.group === "sidebar" ? "sidebar" : "toolbar";
    var b = el("button", "cw-btn cw-" + g, { type: "button", "aria-pressed": "false", "aria-controls": "cw-stage", "data-screen": s.id });
    b.textContent = s.label;
    (g === "sidebar" ? side : tools).appendChild(b);
    groups[g].push(b);
    buttons.push(b);
    var pane = el("div", "cw-pane", { id: "cw-pane-" + s.id });
    pane.hidden = true;
    pane.appendChild(picture(s, i === 0));
    stage.appendChild(pane);
    panes[s.id] = pane;
    b.addEventListener("click", function () { show(s.id, false); });
  });

  function show(id, silent) {
    var s = cfg.screens.filter(function (x) { return x.id === id; })[0];
    if (!s) return;
    buttons.forEach(function (b) { b.setAttribute("aria-pressed", b.getAttribute("data-screen") === id ? "true" : "false"); });
    for (var k in panes) panes[k].hidden = k !== id;
    var text = s.label + (s.placeholder ? " (placeholder capture, the real screen is coming)" : "");
    now.textContent = text;
    if (!silent) status.textContent = "Showing " + text;
  }

  function move(list, b, dir) {
    var i = list.indexOf(b), n = list.length;
    var j = dir === "home" ? 0 : dir === "end" ? n - 1 : (i + dir + n) % n;
    list[j].focus();
    show(list[j].getAttribute("data-screen"), false);
  }
  [[groups.toolbar, "ArrowRight", "ArrowLeft"], [groups.sidebar, "ArrowDown", "ArrowUp"]].forEach(function (g) {
    g[0].forEach(function (b) {
      b.addEventListener("keydown", function (e) {
        var k = e.key;
        if (k === g[1]) move(g[0], b, 1);
        else if (k === g[2]) move(g[0], b, -1);
        else if (k === "Home") move(g[0], b, "home");
        else if (k === "End") move(g[0], b, "end");
        else return;
        e.preventDefault();
      });
    });
  });

  main.appendChild(tools);
  main.appendChild(stage);
  body.appendChild(side);
  body.appendChild(main);
  win.appendChild(bar);
  win.appendChild(body);
  var cap = el("p", "caption cw-caption");
  cap.textContent = cfg.caption || "";
  var head = mount.querySelector(".sec-head");
  mount.textContent = "";
  if (head) mount.appendChild(head);
  mount.appendChild(win);
  mount.appendChild(now);
  mount.appendChild(status);
  mount.appendChild(cap);
  if (!groups.sidebar.length) side.hidden = true;
  mount.classList.add("cw-ready");
  show(cfg.screens[0].id, true);
})();
