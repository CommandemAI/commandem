import assert from "node:assert/strict";
import { test } from "node:test";
import { legacyRedirect, parseHash, routeToHash } from "./router";

// router.ts has no existing test file; this adds minimal coverage for the
// new "diff" route (a per-project screen, parsed the same way "project"/
// "chat" already are -- see parseHash's implementation, exercised here
// mostly through the public routeToHash + the hash format it must
// round-trip through) plus the "share" route (Mission m-0dc26132's Web
// Share Target), which needs parseHash exported directly since its
// query-string DECODE direction is not exercisable via routeToHash alone.

test("routeToHash: a diff route encodes as #/diff/<project>, URL-encoding the project name", () => {
  assert.equal(routeToHash({ screen: "diff", project: "Commandem" }), "#/diff/Commandem");
  assert.equal(routeToHash({ screen: "diff", project: "my project" }), "#/diff/my%20project");
});

test("bots route round-trips through the hash", () => {
  assert.equal(routeToHash({ screen: "bots" }), "#/bots");
  assert.deepEqual(parseHash("#/bots"), { screen: "bots" });
});

test("routeToHash: squadrons list and squadron detail routes", () => {
  assert.equal(routeToHash({ screen: "squadrons" }), "#/squadrons");
  assert.equal(routeToHash({ screen: "squadron", id: "sw-1234567890-abcdef" }), "#/squadron/sw-1234567890-abcdef");
  // A squadron NAME (not just an id) can legitimately contain a space, so
  // the hash must URL-encode it.
  assert.equal(routeToHash({ screen: "squadron", id: "nightly build" }), "#/squadron/nightly%20build");
});

// Mission m-c47aba14 stage 1: the Swarms screen is now Squadrons. Old
// bookmarks (#/swarms, #/swarm/<id>) must land on the new screen and the
// address bar must be rewritten to the new canonical hash.
test("parseHash: the legacy #/swarms and #/swarm/<id> hashes resolve to the squadron screens", () => {
  assert.deepEqual(parseHash("#/swarms"), { screen: "squadrons" });
  assert.deepEqual(parseHash("#/squadrons"), { screen: "squadrons" });
  assert.deepEqual(parseHash("#/swarm/nightly%20build"), { screen: "squadron", id: "nightly build" });
  assert.deepEqual(parseHash("#/squadron/nightly%20build"), { screen: "squadron", id: "nightly build" });
});

test("legacyRedirect: old swarm hashes map to the squadron hashes, current hashes do not redirect", () => {
  assert.equal(legacyRedirect("#/swarms"), "#/squadrons");
  assert.equal(legacyRedirect("#/swarm/nightly%20build"), "#/squadron/nightly%20build");
  assert.equal(legacyRedirect("#/squadrons"), null);
  assert.equal(legacyRedirect("#/squadron/abc"), null);
  assert.equal(legacyRedirect("#/bridge"), null);
  assert.equal(legacyRedirect(""), null);
});

test("routeToHash: a share route with all three fields encodes as a query string", () => {
  assert.equal(
    routeToHash({ screen: "share", title: "Cool repo", text: "check this out", url: "https://example.com" }),
    "#/share?title=Cool+repo&text=check+this+out&url=https%3A%2F%2Fexample.com",
  );
});

test("routeToHash: a share route with only one field omits the others, and an empty share omits the query entirely", () => {
  assert.equal(routeToHash({ screen: "share", title: "", text: "", url: "https://example.com" }), "#/share?url=https%3A%2F%2Fexample.com");
  assert.equal(routeToHash({ screen: "share", title: "", text: "", url: "" }), "#/share");
});

test("parseHash: a share hash with no query at all decodes to three empty fields, not a crash", () => {
  assert.deepEqual(parseHash("#/share"), { screen: "share", title: "", text: "", url: "" });
});

test("parseHash: a share hash round-trips through routeToHash byte-for-byte", () => {
  const route = { screen: "share" as const, title: "Cool repo", text: "check this out", url: "https://example.com/a/b?x=1" };
  assert.deepEqual(parseHash(routeToHash(route)), route);
});

test("parseHash: a shared URL containing a literal '/' is never misparsed as extra path segments", () => {
  const route = parseHash("#/share?url=https%3A%2F%2Fexample.com%2Fa%2Fb%2Fc");
  assert.deepEqual(route, { screen: "share", title: "", text: "", url: "https://example.com/a/b/c" });
});

test("parseHash: an unrecognized screen falls back to status, matching the pre-existing default", () => {
  assert.deepEqual(parseHash("#/nonsense"), { screen: "status" });
  assert.deepEqual(parseHash(""), { screen: "status" });
});

// Mission m-92ecc379: the tabs read Plan, Bridge, Review. The address bar
// follows, and every older hash (bookmarks, the installed app's manifest
// shortcuts "/#/status" and "/#/queue") still lands on the same screen.
test("routeToHash: the three renamed tabs use their new names", () => {
  assert.equal(routeToHash({ screen: "status" }), "#/bridge");
  assert.equal(routeToHash({ screen: "roadmap" }), "#/plan");
  assert.equal(routeToHash({ screen: "queue" }), "#/review");
});

test("parseHash: new and old hashes both resolve, and Bridge is the default", () => {
  assert.deepEqual(parseHash("#/bridge"), { screen: "status" });
  assert.deepEqual(parseHash("#/status"), { screen: "status" });
  assert.deepEqual(parseHash("#/plan"), { screen: "roadmap" });
  assert.deepEqual(parseHash("#/roadmap"), { screen: "roadmap" });
  assert.deepEqual(parseHash("#/review"), { screen: "queue" });
  assert.deepEqual(parseHash("#/queue"), { screen: "queue" });
  for (const route of [{ screen: "status" }, { screen: "roadmap" }, { screen: "queue" }] as const) {
    assert.deepEqual(parseHash(routeToHash(route)), route);
  }
});

// Mission m-c47aba14 stage 4: the Fleet tab is a route of its own.
test("the fleet route round-trips as #/fleet", () => {
  assert.equal(routeToHash({ screen: "fleet" }), "#/fleet");
  assert.deepEqual(parseHash("#/fleet"), { screen: "fleet" });
});

// Mission m-10ee9e67: untrusted hash segments must never throw before the
// shell renders. A bad escape falls back to home and shows a quiet notice.
import { toastSignal } from "./toast";

for (const hash of ["#/chat/%", "#/project/%E0%A4%A", "#/diff/%zz", "#/squadron/%", "#/chat/a/%"]) {
  test(`parseHash: a bad escape in ${hash} falls back to home with a notice, no throw`, () => {
    toastSignal.set(null);
    assert.deepEqual(parseHash(hash), { screen: "status" });
    assert.equal(toastSignal.get(), "That link could not be read, so you are on the home screen.");
  });
}

test("parseHash: a valid encoded id still routes (control) and shows no notice", () => {
  toastSignal.set(null);
  assert.deepEqual(parseHash("#/chat/a%20b"), { screen: "chat", project: "a b" });
  assert.deepEqual(parseHash("#/chat/a%20b/s%2F1"), { screen: "chat", project: "a b", session: "s/1" });
  assert.deepEqual(parseHash("#/project/my%20project"), { screen: "project", name: "my project" });
  assert.equal(toastSignal.get(), null);
});
