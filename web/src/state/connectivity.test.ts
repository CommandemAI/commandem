import assert from "node:assert/strict";
import { test } from "node:test";
import { classifyHostProbe, classifyPushSupport, classifyScope, classifyTokenProbe } from "./connectivity";

// ---- classifyHostProbe: the four simulated failure classes Mission
// m-c85bb551's acceptance note names (connection refused, DNS NXDOMAIN, TLS
// failure, timeout) -- see connectivity.ts's module doc comment for why
// "connection refused"/"DNS NXDOMAIN"/"TLS failure" collapse to the SAME
// distinguishable bucket here (a real browser's fetch() cannot tell them
// apart either; this is a verified Fetch Standard limitation, not an
// unfinished classifier). What IS and must stay distinct: offline, timeout,
// and the generic unreachable bucket all get their own message, and a
// genuine success is never misclassified as a failure.

test("classifyHostProbe: offline is reported before anything else, even if other fields are also set", () => {
  const r = classifyHostProbe({ online: false, timedOut: true, threw: true, httpStatus: null, looksLikeCommandem: null });
  assert.equal(r.status, "fail");
  assert.match(r.detail, /no network connection/);
});

test("classifyHostProbe: a timeout gets a distinct message from a generic network error", () => {
  const timeout = classifyHostProbe({ online: true, timedOut: true, threw: false, httpStatus: null, looksLikeCommandem: null });
  const unreachable = classifyHostProbe({ online: true, timedOut: false, threw: true, httpStatus: null, looksLikeCommandem: null });
  assert.equal(timeout.status, "fail");
  assert.equal(unreachable.status, "fail");
  assert.notEqual(timeout.detail, unreachable.detail);
  assert.match(timeout.detail, /timed out/);
});

test("classifyHostProbe: connection-refused, DNS-NXDOMAIN, and TLS-failure simulations all classify identically (the honest platform-limit bucket)", () => {
  // All three real-world causes present to fetch() as the exact same
  // input shape: online, not timed out, threw before any HTTP status was
  // ever assigned. A classifier that fabricated three different messages
  // from this one input shape would be lying about information it does
  // not have.
  const connectionRefused = classifyHostProbe({ online: true, timedOut: false, threw: true, httpStatus: null, looksLikeCommandem: null });
  const dnsNXDOMAIN = classifyHostProbe({ online: true, timedOut: false, threw: true, httpStatus: null, looksLikeCommandem: null });
  const tlsFailure = classifyHostProbe({ online: true, timedOut: false, threw: true, httpStatus: null, looksLikeCommandem: null });
  assert.deepEqual(connectionRefused, dnsNXDOMAIN);
  assert.deepEqual(dnsNXDOMAIN, tlsFailure);
  assert.equal(connectionRefused.status, "fail");
  assert.ok(connectionRefused.fix && connectionRefused.fix.length > 0, "the unreachable bucket must include an actionable fix");
});

test("classifyHostProbe: a 2xx response that doesn't look like Commandem warns about a wrong host, not a hard failure", () => {
  const r = classifyHostProbe({ online: true, timedOut: false, threw: false, httpStatus: 200, looksLikeCommandem: false });
  assert.equal(r.status, "warn");
  assert.match(r.detail, /doesn't look like Commandem/);
});

test("classifyHostProbe: a real success passes cleanly", () => {
  const r = classifyHostProbe({ online: true, timedOut: false, threw: false, httpStatus: 200, looksLikeCommandem: true });
  assert.equal(r.status, "pass");
});

test("classifyHostProbe: an unexpected status warns rather than silently passing or hard-failing", () => {
  const r = classifyHostProbe({ online: true, timedOut: false, threw: false, httpStatus: 503, looksLikeCommandem: null });
  assert.equal(r.status, "warn");
  assert.match(r.detail, /503/);
});

// ---- classifyTokenProbe ---------------------------------------------------

test("classifyTokenProbe: no stored token skips rather than failing (not every visitor has paired yet)", () => {
  const r = classifyTokenProbe({ hasToken: false, hostReachable: true, httpStatus: null });
  assert.equal(r.status, "skip");
});

test("classifyTokenProbe: an unreachable host skips the token check instead of reporting a redundant second failure", () => {
  const r = classifyTokenProbe({ hasToken: true, hostReachable: false, httpStatus: null });
  assert.equal(r.status, "skip");
});

test("classifyTokenProbe: 200 passes, 401 fails with a re-pair fix, anything else warns", () => {
  assert.equal(classifyTokenProbe({ hasToken: true, hostReachable: true, httpStatus: 200 }).status, "pass");
  const unauthorized = classifyTokenProbe({ hasToken: true, hostReachable: true, httpStatus: 401 });
  assert.equal(unauthorized.status, "fail");
  assert.match(unauthorized.fix ?? "", /pair/i);
  assert.equal(classifyTokenProbe({ hasToken: true, hostReachable: true, httpStatus: 418 }).status, "warn");
});

// ---- classifyScope: informational, never a hard failure ------------------

test("classifyScope: unreachable or unknown scope skips", () => {
  assert.equal(classifyScope({ hostReachable: false, deviceScope: null }).status, "skip");
  assert.equal(classifyScope({ hostReachable: true, deviceScope: null }).status, "skip");
});

test("classifyScope: dispatch and read-only both PASS -- read-only is a valid posture, not a problem", () => {
  const dispatch = classifyScope({ hostReachable: true, deviceScope: "dispatch" });
  const readOnly = classifyScope({ hostReachable: true, deviceScope: "read" });
  assert.equal(dispatch.status, "pass");
  assert.equal(readOnly.status, "pass");
  assert.notEqual(dispatch.detail, readOnly.detail);
  assert.ok(readOnly.fix, "read-only should still offer the re-pair-for-dispatch fix for a user who expected more");
});

// ---- classifyPushSupport --------------------------------------------------

test("classifyPushSupport: an insecure context fails with the TLS/HTTPS fix, before even checking browser support", () => {
  const r = classifyPushSupport({ isSecureContext: false, hasServiceWorker: true, hasPushManager: true, permission: "granted" });
  assert.equal(r.status, "fail");
  assert.match(r.fix ?? "", /HTTPS|TLS/);
});

test("classifyPushSupport: missing service worker or PushManager fails as unsupported", () => {
  const r = classifyPushSupport({ isSecureContext: true, hasServiceWorker: false, hasPushManager: true, permission: "unsupported" });
  assert.equal(r.status, "fail");
  assert.match(r.detail, /doesn't support/);
});

test("classifyPushSupport: denied permission fails, default permission warns, granted passes", () => {
  assert.equal(
    classifyPushSupport({ isSecureContext: true, hasServiceWorker: true, hasPushManager: true, permission: "denied" }).status,
    "fail",
  );
  assert.equal(
    classifyPushSupport({ isSecureContext: true, hasServiceWorker: true, hasPushManager: true, permission: "default" }).status,
    "warn",
  );
  assert.equal(
    classifyPushSupport({ isSecureContext: true, hasServiceWorker: true, hasPushManager: true, permission: "granted" }).status,
    "pass",
  );
});
