// Test harness shared by relay.test.mjs and local-server.mjs: an in-memory KV,
// throwaway keys generated here, and a fake fetch standing in for APNs, FCM
// and Google OAuth. No real credential is read anywhere.
import { createHmac, randomBytes } from "node:crypto";
import { readFileSync } from "node:fs";
import { createRelay } from "../src/relay.js";

export const VECTORS = JSON.parse(
  readFileSync(new URL("../testdata/signing-vectors.json", import.meta.url), "utf8"),
);

export class FakeKV {
  constructor(clock) {
    this.m = new Map();
    this.clock = clock;
  }
  async get(k) {
    const e = this.m.get(k);
    if (!e) return null;
    if (e.exp && e.exp <= this.clock()) {
      this.m.delete(k);
      return null;
    }
    return e.v;
  }
  async put(k, v, opts = {}) {
    this.m.set(k, { v, exp: opts.expirationTtl ? this.clock() + opts.expirationTtl * 1000 : 0 });
  }
  async delete(k) {
    this.m.delete(k);
  }
  async list({ prefix = "" } = {}) {
    const keys = [];
    for (const k of [...this.m.keys()].sort()) if (k.startsWith(prefix) && (await this.get(k)) !== null) keys.push({ name: k });
    return { keys, list_complete: true };
  }
}

function toPem(label, der) {
  const b64 = Buffer.from(der).toString("base64").match(/.{1,64}/g).join("\n");
  return `-----BEGIN ${label}-----\n${b64}\n-----END ${label}-----\n`;
}

export async function makeKeys() {
  const ec = await crypto.subtle.generateKey({ name: "ECDSA", namedCurve: "P-256" }, true, ["sign", "verify"]);
  const rsa = await crypto.subtle.generateKey(
    { name: "RSASSA-PKCS1-v1_5", modulusLength: 2048, publicExponent: new Uint8Array([1, 0, 1]), hash: "SHA-256" },
    true,
    ["sign", "verify"],
  );
  return {
    apnsPem: toPem("PRIVATE KEY", await crypto.subtle.exportKey("pkcs8", ec.privateKey)),
    apnsPub: ec.publicKey,
    rsaPem: toPem("PRIVATE KEY", await crypto.subtle.exportKey("pkcs8", rsa.privateKey)),
    rsaPub: rsa.publicKey,
  };
}

export const APNS = "https://apns.fake.test";
export const FCM = "https://fcm.fake.test";
export const OAUTH = "https://oauth.fake.test/token";

// Fake network. Records every outbound request; apnsStatus/apnsBody let a
// test make APNs answer with an error.
export function makeFakeNet() {
  const net = {
    requests: [],
    apnsStatus: 200,
    apnsBody: "",
    fcmStatus: 200,
    fetch: async (url, init = {}) => {
      const u = new URL(url);
      const headers = Object.fromEntries(Object.entries(init.headers || {}).map(([k, v]) => [k.toLowerCase(), v]));
      const rec = { url: String(url), host: u.origin, path: u.pathname, method: init.method || "GET", headers, body: init.body ?? "" };
      net.requests.push(rec);
      if (u.origin === APNS) return new Response(net.apnsBody, { status: net.apnsStatus });
      if (String(url) === OAUTH) return new Response(JSON.stringify({ access_token: "fake-access", expires_in: 3600 }), { status: 200 });
      if (u.origin === FCM) return new Response(net.fcmStatus === 200 ? "{}" : JSON.stringify({ error: { status: "NOT_FOUND" } }), { status: net.fcmStatus });
      return new Response("unexpected host", { status: 599 });
    },
    to(origin) {
      return net.requests.filter((r) => r.host === origin);
    },
  };
  return net;
}

export async function makeWorld(extraEnv = {}, keys = null) {
  keys ??= await makeKeys();
  const state = { now: 1790000000000 };
  const clock = () => state.now;
  const kv = new FakeKV(clock);
  const net = makeFakeNet();
  const env = {
    RELAY_KV: kv,
    APNS_KEY: keys.apnsPem,
    APNS_KEY_ID: "KEYID12345",
    APNS_TEAM_ID: "TEAMID1234",
    APNS_ORIGIN: APNS,
    FCM_SERVICE_ACCOUNT: JSON.stringify({ client_email: "relay@test.iam.example", private_key: keys.rsaPem, project_id: "proj-test" }),
    FCM_ORIGIN: FCM,
    FCM_TOKEN_URI: OAUTH,
    ...extraEnv,
  };
  const relay = createRelay({ fetch: net.fetch, now: clock, log: () => {} });
  const call = async (method, path, { body, headers = {}, ip = "198.51.100.7" } = {}) => {
    const req = new Request(`https://relay.test${path}`, {
      method,
      headers: { "cf-connecting-ip": ip, ...(body !== undefined ? { "content-type": "application/json" } : {}), ...headers },
      body: body === undefined ? undefined : typeof body === "string" ? body : JSON.stringify(body),
    });
    const res = await relay.fetch(req, env);
    const text = await res.text();
    let json = null;
    try {
      json = JSON.parse(text);
    } catch {}
    return { status: res.status, text, json, headers: res.headers };
  };
  return { keys, state, kv, net, env, relay, call };
}

// Independent signer (node:crypto, not the Worker's WebCrypto).
export function canonical(deviceId, macId, ts, nonce) {
  return ["commandem-wake-v1", deviceId, macId, String(ts), nonce].join("\n");
}
export function sign(wakeKeyHex, deviceId, macId, ts, nonce) {
  return createHmac("sha256", Buffer.from(wakeKeyHex, "hex")).update(canonical(deviceId, macId, ts, nonce)).digest("hex");
}
export function deriveWakeKey(secretBytes, macId) {
  return createHmac("sha256", secretBytes).update(macId).digest("hex");
}
export const newNonce = () => randomBytes(16).toString("hex");

// Register a phone and pair one Mac, as the phone would. Returns the pieces a
// Mac needs.
export async function pair(world, { platform = "ios", macId = "mac-test-0001", token } = {}) {
  token ??= platform === "ios" ? "ab".repeat(32) : "fcm-token-" + randomBytes(12).toString("hex");
  const reg = await world.call("POST", "/v1/devices", { body: { platform, push_token: token, app_id: "ai.commandem" } });
  if (reg.status !== 201) throw new Error("register failed " + reg.text);
  const { device_id, device_secret } = reg.json;
  const secretBytes = Buffer.from(device_secret.replace(/-/g, "+").replace(/_/g, "/"), "base64");
  const wake_key = deriveWakeKey(secretBytes, macId);
  const add = await world.call("POST", `/v1/devices/${device_id}/macs`, {
    body: { mac_id: macId, wake_key },
    headers: { authorization: `Bearer ${device_secret}` },
  });
  if (add.status !== 201) throw new Error("add mac failed " + add.text);
  return { device_id, device_secret, wake_key, macId, token };
}

export function wakeBody(p, over = {}) {
  const ts = over.ts ?? Math.floor(Date.now() / 1000);
  return { device_id: p.device_id, mac_id: p.macId, ts, nonce: over.nonce ?? newNonce(), ...over.extra };
}

export async function wake(world, p, { ts, nonce, sigKey, extra, rawSig } = {}) {
  ts ??= Math.floor(world.state.now / 1000);
  nonce ??= newNonce();
  const body = { device_id: p.device_id, mac_id: p.macId, ts, nonce, ...extra };
  const signature = rawSig ?? sign(sigKey ?? p.wake_key, p.device_id, p.macId, ts, nonce);
  return world.call("POST", "/v1/wake", { body, headers: { "x-signature": signature } });
}
