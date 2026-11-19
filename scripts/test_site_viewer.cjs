/* Screenshot viewer: pure helpers plus open/close/arrow/Esc/Tab behavior on a minimal fake DOM. */
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const source = fs.readFileSync(process.env.SITE_JS || path.join(__dirname, '../gallery/site.js'), 'utf8');

class El {
  constructor(tag) {
    this.tagName = tag.toUpperCase(); this.children = []; this.attrs = {}; this.listeners = {};
    this.style = {}; this.hidden = false; this.textContent = ''; this.parent = null;
  }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return k in this.attrs ? this.attrs[k] : null; }
  appendChild(c) { c.parent = this; this.children.push(c); return c; }
  addEventListener(t, f) { (this.listeners[t] = this.listeners[t] || []).push(f); }
  focus() { this.doc.activeElement = this; }
  closest(sel) {
    for (let n = this; n; n = n.parent) if (n.matches && n.matches(sel)) return n;
    return null;
  }
  matches(sel) {
    if (sel === 'a[data-shot-viewer]') return this.tagName === 'A' && 'data-shot-viewer' in this.attrs;
    if (sel === 'figure') return this.tagName === 'FIGURE';
    return false;
  }
  querySelector(sel) { return this.walk().find(n => sel === 'img' && n.tagName === 'IMG') || null; }
  walk() { return this.children.flatMap(c => [c, ...c.walk()]); }
}
function setup(links) {
  const doc = {listeners: {}, activeElement: null, readyState: 'complete'};
  const make = tag => { const e = new El(tag); e.doc = doc; return e; };
  doc.createElement = make;
  doc.body = make('body'); doc.head = make('head');
  doc.getElementById = id => doc.head.children.find(c => c.id === id) || null;
  doc.addEventListener = (t, f) => { (doc.listeners[t] = doc.listeners[t] || []).push(f); };
  doc.removeEventListener = (t, f) => { doc.listeners[t] = (doc.listeners[t] || []).filter(x => x !== f); };
  doc.fire = (t, ev) => (doc.listeners[t] || []).slice().forEach(f => f(ev));
  const anchors = links.map(([href, alt]) => {
    const a = make('a'); a.setAttribute('href', href); a.setAttribute('data-shot-viewer', '');
    const img = make('img'); img.setAttribute('alt', alt); a.appendChild(img);
    doc.body.appendChild(a); return a;
  });
  doc.querySelector = sel => (sel === 'a[data-shot-viewer]' ? anchors[0] || null : null);
  doc.querySelectorAll = sel => sel === 'a[data-shot-viewer]' ? anchors : [];
  return {doc, anchors};
}
function load(links) {
  const env = setup(links);
  const win = {};
  vm.runInNewContext(source, {window: win, document: env.doc});
  env.api = win.CommandemSite;
  return env;
}

// Pure helpers.
const {api: helpers} = load([]);
assert.equal(helpers.viewerStep(0, 3, 'ArrowRight'), 1);
assert.equal(helpers.viewerStep(2, 3, 'ArrowRight'), 0);
assert.equal(helpers.viewerStep(0, 3, 'ArrowLeft'), 2);
assert.equal(helpers.viewerStep(1, 3, 'x'), 1);
assert.equal(helpers.viewerTrap(3, 2, false), 0);
assert.equal(helpers.viewerTrap(3, 0, true), 2);
assert.equal(helpers.viewerTrap(3, -1, false), 0);

// Behavior.
const env = load([['./shots/a.png', 'Alpha'], ['./shots/b.png', 'Beta'], ['./shots/a.png', 'Alpha again'], ['./shots/c.png', 'Gamma']]);
const {doc, anchors, api} = env;
const viewer = api.createViewer(doc);
const key = k => { const ev = {key: k, prevented: false, preventDefault() { this.prevented = true; }}; doc.fire('keydown', ev); return ev; };
assert.equal(viewer.isOpen(), false);
anchors[1].focus();
const click = {target: anchors[1], preventDefault() { this.prevented = true; }};
viewer.onClick(click);
assert.equal(click.prevented, true, 'click must not navigate');
assert.equal(viewer.isOpen(), true);
const overlay = doc.body.children.find(c => c.className === 'shot-viewer');
assert.equal(overlay.getAttribute('role'), 'dialog');
assert.equal(overlay.getAttribute('aria-modal'), 'true');
assert.equal(overlay.hidden, false);
assert.equal(doc.body.style.overflow, 'hidden');
const img = overlay.walk().find(n => n.tagName === 'IMG');
const cap = overlay.walk().find(n => n.tagName === 'FIGCAPTION');
assert.equal(img.getAttribute('src'), './shots/b.png');
assert.equal(cap.textContent, 'Beta');
assert.equal(doc.activeElement.className, 'shot-viewer-close', 'focus moves into the overlay');
assert.equal(key('ArrowRight').prevented, true);
assert.equal(img.getAttribute('src'), './shots/c.png', 'duplicate hrefs are one stop');
key('ArrowRight');
assert.equal(img.getAttribute('src'), './shots/a.png', 'wraps');
key('ArrowLeft');
assert.equal(img.getAttribute('src'), './shots/c.png');
// Tab stays inside the overlay.
const buttons = overlay.walk().filter(n => n.tagName === 'BUTTON');
for (let i = 0; i < 7; i++) { key('Tab'); assert.ok(buttons.includes(doc.activeElement), 'Tab escaped the overlay'); }
// Esc closes, restores scroll and focus.
key('Escape');
assert.equal(viewer.isOpen(), false);
assert.equal(overlay.hidden, true);
assert.equal(doc.body.style.overflow, undefined, 'scroll lock released');
assert.equal(doc.activeElement, anchors[1], 'focus returns to the link');
assert.equal(key('ArrowRight').prevented, false, 'keys are released after close');
// Backdrop and close button close; modified clicks pass through.
viewer.onClick({target: anchors[0], preventDefault() {}});
overlay.listeners.click[0]({target: overlay});
assert.equal(viewer.isOpen(), false);
viewer.onClick({target: anchors[0], preventDefault() {}});
overlay.listeners.click[0]({target: img});
assert.equal(viewer.isOpen(), true, 'a click on the image does not close');
buttons[0].listeners.click[0]();
assert.equal(viewer.isOpen(), false);
const modified = {target: anchors[0], metaKey: true, preventDefault() { throw Error('must not intercept'); }};
viewer.onClick(modified);
assert.equal(viewer.isOpen(), false);
assert.match(source, /prefers-reduced-motion/);
console.log('site viewer tests passed: helpers; open, arrows, Tab trap, Esc, backdrop, close button, focus return, scroll lock');
