import { test } from "node:test";
import assert from "node:assert/strict";
import { createVerify } from "node:crypto";
import { VECTORS, makeWorld, makeKeys, pair, wake, sign, canonical, deriveWakeKey, APNS, FCM, OAUTH } from "./helpers.mjs";
import { canonicalWake } from "../src/relay.js";

const keys = await makeKeys(); // RSA generation is slow; share it.
const world = (env) => makeWorld(env, keys);

function b64uToBuf(s) {
  return Buffer.from(s.replace(/-/g, "+").replace(/_/g, "/"), "base64");
}
function jwtParts(jwt) {
  const [h, c, s] = jwt.split(".");
  return { header: JSON.parse(b64uToBuf(h)), claims: JSON.parse(b64uToBuf(c)), signed: `${h}.${c}`, sig: b64uToBuf(s) };
}

// ---- shared vectors ----------------------------------------------------

test("shared vectors: canonical form, wake key derivation and signature", () => {
  for (const v of VECTORS.vectors) {
    assert.equal(canonicalWake(v.device_id, v.mac_id, v.ts, v.nonce), v.canonical, v.note);
    assert.equal(canonical(v.device_id, v.mac_id, v.ts, v.nonce), v.canonical, v.note);
    assert.equal(deriveWakeKey(Buffer.from(v.device_secret_hex, "hex"), v.mac_id), v.wake_key, v.note);
    assert.equal(sign(v.wake_key, v.device_id, v.mac_id, v.ts, v.nonce), v.signature, v.note);
  }
});

test("the worker accepts a wake signed with a shared vector key", async () => {
  const w = await world();
  const p = await pair(w);
  // Re-register the Mac under a vector wake key so the Worker verifies a vector signature.
  const v = VECTORS.vectors[0];
  await w.call("POST", `/v1/devices/${p.device_id}/macs`, {
    body: { mac_id: v.mac_id, wake_key: v.wake_key },
    headers: { authorization: `Bearer ${p.device_secret}` },
  });
  const ts = Math.floor(w.state.now / 1000);
  const sig = sign(v.wake_key, p.device_id, v.mac_id, ts, v.nonce);
  const r = await w.call("POST", "/v1/wake", {
    body: { device_id: p.device_id, mac_id: v.mac_id, ts, nonce: v.nonce },
    headers: { "x-signature": sig },
  });
  assert.equal(r.status, 200, r.text);
});

// ---- the rules ---------------------------------------------------------

test("a bad signature is refused and nothing is pushed", async () => {
  const w = await world();
  const p = await pair(w);
  const r = await wake(w, p, { sigKey: "11".repeat(32) });
  assert.equal(r.status, 401);
  assert.equal(r.json.code, "denied");
  assert.equal(w.net.requests.length, 0);
});

test("a stale or future timestamp is refused (valid signature)", async () => {
  const w = await world();
  const p = await pair(w);
  const now = Math.floor(w.state.now / 1000);
  for (const ts of [now - 301, now + 301]) {
    const r = await wake(w, p, { ts });
    assert.equal(r.status, 400, `ts ${ts - now}`);
    assert.equal(r.json.code, "stale_timestamp");
  }
  assert.equal(w.net.requests.length, 0);
  assert.equal((await wake(w, p, { ts: now - 299 })).status, 200); // inside the window
});

test("a replayed nonce is refused and pushes once", async () => {
  const w = await world();
  const p = await pair(w);
  const nonce = "replay-nonce-0123456789";
  assert.equal((await wake(w, p, { nonce })).status, 200);
  const again = await wake(w, p, { nonce });
  assert.equal(again.status, 409);
  assert.equal(again.json.code, "replayed_nonce");
  assert.equal(w.net.to(APNS).length, 1);
});

test("the rate limit is hit per minute, per day, and shared per Mac", async () => {
  const w = await world({ RATE_PER_MIN: "3", RATE_PER_DAY: "5" });
  const p = await pair(w);
  for (let i = 0; i < 3; i++) assert.equal((await wake(w, p)).status, 200, `wake ${i}`);
  const limited = await wake(w, p);
  assert.equal(limited.status, 429);
  assert.equal(limited.json.code, "rate_limited");
  assert.equal(w.net.to(APNS).length, 3);
  // Next minute: minute counters reset, the day counter does not.
  w.state.now += 61_000;
  assert.equal((await wake(w, p)).status, 200);
  assert.equal((await wake(w, p)).status, 200);
  const day = await wake(w, p);
  assert.equal(day.status, 429, "6th wake in the day");
  // A second phone paired to the same Mac id shares the per-Mac budget.
  const w2 = await world({ RATE_PER_MIN: "3", RATE_PER_DAY: "100" });
  const a = await pair(w2, { macId: "mac-shared-01" });
  const b = await pair(w2, { macId: "mac-shared-01" });
  assert.equal((await wake(w2, a)).status, 200);
  assert.equal((await wake(w2, a)).status, 200);
  assert.equal((await wake(w2, b)).status, 200);
  assert.equal((await wake(w2, b)).status, 429, "per-Mac budget spans devices");
});

test("an unknown device is indistinguishable from a bad signature", async () => {
  const w = await world();
  const p = await pair(w);
  const bad = await wake(w, p, { sigKey: "22".repeat(32) });
  const ghost = { ...p, device_id: "ffeeddccbbaa99887766554433221100" };
  const unknownDevice = await wake(w, ghost);
  const unknownMac = await wake(w, { ...p, macId: "mac-never-registered" });
  const garbageSig = await wake(w, p, { rawSig: "not-hex" });
  const noSig = await w.call("POST", "/v1/wake", {
    body: { device_id: p.device_id, mac_id: p.macId, ts: Math.floor(w.state.now / 1000), nonce: "x".repeat(20) },
  });
  for (const r of [unknownDevice, unknownMac, garbageSig, noSig]) {
    assert.equal(r.status, bad.status);
    assert.equal(r.text, bad.text);
  }
  assert.equal(w.net.requests.length, 0);
});

test("a stale timestamp or reused nonce on an unknown device reveals nothing", async () => {
  const w = await world();
  const p = await pair(w);
  const ghost = { ...p, device_id: "ffeeddccbbaa99887766554433221100" };
  const bad = await wake(w, p, { sigKey: "33".repeat(32) });
  const r = await wake(w, ghost, { ts: 5 });
  assert.equal(r.text, bad.text);
});

test("a valid iOS wake makes exactly one APNs request with the right topic and push type", async () => {
  const w = await world();
  const p = await pair(w);
  const r = await wake(w, p);
  assert.equal(r.status, 200, r.text);
  assert.equal(w.net.requests.length, 1, "no other outbound request");
  const req = w.net.to(APNS)[0];
  assert.equal(req.method, "POST");
  assert.equal(req.path, `/3/device/${p.token}`);
  assert.equal(req.headers["apns-topic"], "ai.commandem");
  assert.equal(req.headers["apns-push-type"], "background");
  assert.equal(req.headers["apns-priority"], "5");
  assert.deepEqual(JSON.parse(req.body), { aps: { "content-available": 1 }, m: p.macId });
  // The bearer is an ES256 JWT that verifies against the throwaway public key.
  const jwt = req.headers.authorization.replace(/^bearer /i, "");
  const { header, claims, signed, sig } = jwtParts(jwt);
  assert.equal(header.alg, "ES256");
  assert.equal(header.kid, "KEYID12345");
  assert.equal(claims.iss, "TEAMID1234");
  assert.ok(Math.abs(claims.iat - w.state.now / 1000) < 5);
  const pub = await crypto.subtle.exportKey("spki", keys.apnsPub);
  const v = createVerify("SHA256").update(signed);
  assert.ok(v.verify({ key: Buffer.from(pub), format: "der", type: "spki", dsaEncoding: "ieee-p1363" }, sig), "JWT signature");
});

test("a valid Android wake makes exactly one FCM send request", async () => {
  const w = await world();
  const p = await pair(w, { platform: "android" });
  const r = await wake(w, p);
  assert.equal(r.status, 200, r.text);
  assert.equal(w.net.to(APNS).length, 0);
  const sends = w.net.to(FCM);
  assert.equal(sends.length, 1);
  assert.equal(sends[0].path, "/v1/projects/proj-test/messages:send");
  assert.equal(sends[0].headers.authorization, "Bearer fake-access");
  assert.deepEqual(JSON.parse(sends[0].body), {
    message: { token: p.token, data: { wake: "1", m: p.macId }, android: { priority: "NORMAL", collapse_key: "wake" } },
  });
  // The one other request is the OAuth exchange, with a verifiable RS256 assertion.
  const oauth = w.net.requests.filter((q) => q.url === OAUTH);
  assert.equal(oauth.length, 1);
  assert.equal(w.net.requests.length, 2);
  const form = new URLSearchParams(oauth[0].body);
  assert.equal(form.get("grant_type"), "urn:ietf:params:oauth:grant-type:jwt-bearer");
  const { header, claims, signed, sig } = jwtParts(form.get("assertion"));
  assert.equal(header.alg, "RS256");
  assert.equal(claims.iss, "relay@test.iam.example");
  assert.equal(claims.scope, "https://www.googleapis.com/auth/firebase.messaging");
  assert.equal(claims.aud, OAUTH);
  const pub = await crypto.subtle.exportKey("spki", keys.rsaPub);
  assert.ok(createVerify("RSA-SHA256").update(signed).verify({ key: Buffer.from(pub), format: "der", type: "spki" }, sig));
  // A second wake reuses the cached access token.
  assert.equal((await wake(w, p)).status, 200);
  assert.equal(w.net.requests.filter((q) => q.url === OAUTH).length, 1);
});

test("no request carries payload fields beyond the wake", async () => {
  const w = await world();
  const ios = await pair(w, { macId: "mac-ios-0001" });
  const and = await pair(w, { platform: "android", macId: "mac-and-0001" });
  // Extra fields in a correctly signed wake are refused, not forwarded.
  for (const extra of [{ text: "approve rm -rf?" }, { payload: { a: 1 } }, { alert: "hi" }]) {
    const r = await wake(w, ios, { extra });
    assert.equal(r.status, 400, JSON.stringify(extra));
    assert.equal(r.json.code, "bad_request");
  }
  assert.equal(w.net.requests.length, 0);
  assert.equal((await wake(w, ios)).status, 200);
  assert.equal((await wake(w, and)).status, 200);
  const allowed = new Set(["aps", "content-available", "m", "message", "token", "data", "wake", "android", "priority", "collapse_key"]);
  const walk = (o) => {
    for (const [k, v] of Object.entries(o)) {
      assert.ok(allowed.has(k), `unexpected outbound field ${k}`);
      if (v && typeof v === "object") walk(v);
    }
  };
  for (const q of [...w.net.to(APNS), ...w.net.to(FCM)]) walk(JSON.parse(q.body));
});

// ---- registration, auth and cleanup -----------------------------------

test("registration validates input and stores only the minimal record", async () => {
  const w = await world();
  const bad = [
    { platform: "windows", push_token: "ab".repeat(32), app_id: "ai.commandem" },
    { platform: "ios", push_token: "nothex!", app_id: "ai.commandem" },
    { platform: "ios", push_token: "ab".repeat(32), app_id: "evil.app" },
    { platform: "ios", push_token: "ab".repeat(32), app_id: "ai.commandem", extra: 1 },
  ];
  for (const body of bad) assert.equal((await w.call("POST", "/v1/devices", { body })).status, 400, JSON.stringify(body));
  const p = await pair(w);
  const rec = JSON.parse(await w.kv.get(`dev:${p.device_id}`));
  assert.deepEqual(Object.keys(rec).sort(), ["app_id", "created_at", "last_seen", "platform", "push_token", "secret_hash"]);
  assert.ok(!JSON.stringify(rec).includes(p.device_secret), "the secret itself is never stored");
});

test("registration is rate limited per source address", async () => {
  const w = await world({ REG_PER_HOUR: "2" });
  const body = { platform: "ios", push_token: "ab".repeat(32), app_id: "ai.commandem" };
  assert.equal((await w.call("POST", "/v1/devices", { body })).status, 201);
  assert.equal((await w.call("POST", "/v1/devices", { body })).status, 201);
  assert.equal((await w.call("POST", "/v1/devices", { body })).status, 429);
  assert.equal((await w.call("POST", "/v1/devices", { body, ip: "203.0.113.9" })).status, 201);
});

test("device-authenticated routes refuse a wrong secret like an unknown device", async () => {
  const w = await world();
  const p = await pair(w);
  const wrong = await w.call("DELETE", `/v1/devices/${p.device_id}`, { headers: { authorization: "Bearer nope" } });
  const ghost = await w.call("DELETE", `/v1/devices/ffeeddccbbaa99887766554433221100`, { headers: { authorization: `Bearer ${p.device_secret}` } });
  const none = await w.call("DELETE", `/v1/devices/${p.device_id}`);
  assert.equal(wrong.status, 401);
  assert.equal(wrong.text, ghost.text);
  assert.equal(wrong.text, none.text);
  assert.ok(await w.kv.get(`dev:${p.device_id}`), "still registered");
});

test("unregistering a Mac or a device stops wakes", async () => {
  const w = await world();
  const p = await pair(w);
  const auth = { authorization: `Bearer ${p.device_secret}` };
  assert.equal((await wake(w, p)).status, 200);
  assert.equal((await w.call("DELETE", `/v1/devices/${p.device_id}/macs/${p.macId}`, { headers: auth })).status, 200);
  assert.equal((await wake(w, p)).status, 401);
  await w.call("POST", `/v1/devices/${p.device_id}/macs`, { body: { mac_id: p.macId, wake_key: p.wake_key }, headers: auth });
  assert.equal((await wake(w, p)).status, 200);
  assert.equal((await w.call("DELETE", `/v1/devices/${p.device_id}`, { headers: auth })).status, 200);
  assert.equal((await wake(w, p)).status, 401);
  assert.equal([...w.kv.m.keys()].filter((k) => k.startsWith("dev:") || k.startsWith("mac:")).length, 0);
});

test("APNs saying the token is dead removes the device", async () => {
  const w = await world();
  const p = await pair(w);
  w.net.apnsStatus = 410;
  w.net.apnsBody = JSON.stringify({ reason: "Unregistered" });
  const r = await wake(w, p);
  assert.equal(r.status, 410);
  assert.equal(r.json.code, "device_gone");
  assert.equal(await w.kv.get(`dev:${p.device_id}`), null);
});

test("other APNs failures surface as a generic upstream error", async () => {
  const w = await world();
  const p = await pair(w);
  w.net.apnsStatus = 403;
  w.net.apnsBody = JSON.stringify({ reason: "InvalidProviderToken" });
  const r = await wake(w, p);
  assert.equal(r.status, 502);
  assert.equal(r.json.code, "upstream_error");
  assert.ok(await w.kv.get(`dev:${p.device_id}`));
});

test("unknown routes and methods are generic 404/405", async () => {
  const w = await world();
  assert.equal((await w.call("GET", "/v1/wake")).status, 405);
  assert.equal((await w.call("GET", "/nope")).status, 404);
  assert.equal((await w.call("POST", "/v1/wake", { body: "{not json" })).status, 400);
});
