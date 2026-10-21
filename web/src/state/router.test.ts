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
