import assert from "node:assert/strict";
import { test } from "node:test";
import { createInstallPrompt } from "./installPrompt";

// Mission m-10ee9e67 (screen audit, ranked finding 3): the browser fires
// beforeinstallprompt once, early. The listener used to mount with Settings,
// so an event delivered while the user sat on Bridge was lost.
function fakeEvent(type: string): Event & { prompt?: () => Promise<void> } {
  const e = new Event(type, { cancelable: true }) as Event & { prompt?: () => Promise<void> };
  e.prompt = async () => {};
  return e;
}

test("an install prompt delivered before Settings mounts is still offered", () => {
  const target = new EventTarget();
  const store = createInstallPrompt(target);
  const ev = fakeEvent("beforeinstallprompt");
  target.dispatchEvent(ev);
  assert.equal(ev.defaultPrevented, true, "the browser mini-infobar is deferred");
  assert.ok(store.deferred.get(), "the event is kept for a later Settings visit");
});

test("appinstalled clears the deferred prompt and marks installed", () => {
  const target = new EventTarget();
  const store = createInstallPrompt(target);
  target.dispatchEvent(fakeEvent("beforeinstallprompt"));
  target.dispatchEvent(new Event("appinstalled"));
  assert.equal(store.installed.get(), true);
  assert.equal(store.deferred.get(), null);
});

test("control: with no event the store offers nothing", () => {
  const store = createInstallPrompt(new EventTarget());
  assert.equal(store.deferred.get(), null);
  assert.equal(store.installed.get(), false);
});
