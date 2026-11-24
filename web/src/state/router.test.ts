import assert from "node:assert/strict";
import { test } from "node:test";
import { parseHash, routeToHash } from "./router";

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

test("routeToHash: swarms list and swarm detail routes", () => {
  assert.equal(routeToHash({ screen: "swarms" }), "#/swarms");
  assert.equal(routeToHash({ screen: "swarm", id: "sw-1234567890-abcdef" }), "#/swarm/sw-1234567890-abcdef");
  // A swarm NAME (not just an id) can legitimately contain a space --
  // swarm.Store.Resolve accepts either -- so the hash must URL-encode it.
  assert.equal(routeToHash({ screen: "swarm", id: "nightly build" }), "#/swarm/nightly%20build");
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
