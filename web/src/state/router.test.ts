import assert from "node:assert/strict";
import { test } from "node:test";
import { routeToHash } from "./router";

// router.ts has no existing test file; this adds minimal coverage for the
// new "diff" route (a per-project screen, parsed the same way "project"/
// "chat" already are -- see parseHash's private implementation, exercised
// here only through the public routeToHash + the hash format it must
// round-trip through, since parseHash itself is not exported).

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
