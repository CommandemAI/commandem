// Commandem push relay. A content-free wake service: a paired Mac asks it to
// nudge a phone, the phone then fetches details from the Mac itself. The relay
// never sees agent output, prompts, project names or approval text, and its
// outbound pushes carry nothing but "wake" plus an opaque Mac id.
//
// Storage (Workers KV, binding RELAY_KV):
//   dev:{device_id}          {platform, push_token, app_id, secret_hash, created_at, last_seen}
//   mac:{device_id}:{mac_id} {wake_key, created_at}   (the symmetric key the Mac signs with)
//   n:{device_id}:{mac_id}:{nonce}  presence marker, TTL 10 minutes
//   rl:...                   small counters with TTLs
//
// KV is not atomic: two simultaneous requests can both pass a counter or nonce
// check. Rate limits are therefore best effort; a Durable Object is the upgrade
// if exact limits are ever needed (see README).
import { b64u, hex, hmacVerify, safeEqual, sha256Hex, signJwt, unhex } from "./crypto.js";

const ID = /^[A-Za-z0-9_-]{8,64}$/;
const NONCE = /^[A-Za-z0-9_-]{16,64}$/;
const HEX64 = /^[0-9a-f]{64}$/;
const MAX_BODY = 4096;
const MAX_SKEW_S = 300;
const NONCE_TTL_S = 600;
const MAX_MACS = 16;
const DEFAULTS = { RATE_PER_MIN: 30, RATE_PER_DAY: 300, REG_PER_HOUR: 20 };

// Canonical text a Mac signs. Fixed field order, LF separated, versioned.
export function canonicalWake(deviceId, macId, ts, nonce) {
  return ["commandem-wake-v1", deviceId, macId, String(ts), nonce].join("\n");
}

class HttpError extends Error {
  constructor(status, code, extra) {
    super(code);
    this.status = status;
    this.code = code;
    this.extra = extra;
  }
}

const reply = (status, body, headers = {}) =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json", "cache-control": "no-store", ...headers } });

// The single response for every authentication failure. Identical bytes for an
// unknown device, an unknown Mac, a bad secret and a bad signature, so a caller
// without credentials learns nothing. The real cause goes to the log only.
const denied = () => reply(401, { error: "denied", code: "denied" });

const num = (env, k) => {
  const v = Number(env[k]);
  return Number.isFinite(v) && v > 0 ? v : DEFAULTS[k];
};

function exactKeys(obj, keys) {
  if (!obj || typeof obj !== "object" || Array.isArray(obj)) return false;
  const have = Object.keys(obj).sort();
  return have.length === keys.length && [...keys].sort().every((k, i) => k === have[i]);
}

async function readJson(request) {
  const text = await request.text();
  if (text.length > MAX_BODY) throw new HttpError(413, "too_large");
  try {
    return JSON.parse(text);
  } catch {
    throw new HttpError(400, "bad_json");
  }
}

export function createRelay({ fetch: doFetch = (...a) => globalThis.fetch(...a), now = () => Date.now(), log = (o) => console.log(JSON.stringify(o)) } = {}) {
  let apnsJwt = null; // {jwt, at}
  let fcmToken = null; // {token, exp}

  const kvGetJson = async (env, k) => {
    const v = await env.RELAY_KV.get(k);
    return v === null ? null : JSON.parse(v);
  };

  async function bump(env, key, ttl) {
    const n = Number(await env.RELAY_KV.get(key)) || 0;
    await env.RELAY_KV.put(key, String(n + 1), { expirationTtl: ttl });
  }
  const count = async (env, key) => Number(await env.RELAY_KV.get(key)) || 0;

  // ---- device auth (bearer secret) -------------------------------------
  async function authDevice(request, env, deviceId) {
    const m = /^Bearer (\S{1,128})$/.exec(request.headers.get("authorization") || "");
    const dev = ID.test(deviceId) ? await kvGetJson(env, `dev:${deviceId}`) : null;
    // Hash and compare even when the device is unknown, so timing is flat.
    const presented = await sha256Hex(m ? m[1] : "");
    const ok = safeEqual(presented, dev ? dev.secret_hash : "0".repeat(64));
    if (!m || !dev || !ok) {
      log({ event: "denied", cause: !m ? "no_bearer" : !dev ? "unknown_device" : "bad_secret" });
      return null;
    }
    return dev;
  }

  // ---- routes ------------------------------------------------------------
  async function register(request, env) {
    const ip = request.headers.get("cf-connecting-ip") || "unknown";
    const key = `rl:reg:${ip}:${Math.floor(now() / 3600000)}`;
    if ((await count(env, key)) >= num(env, "REG_PER_HOUR")) throw new HttpError(429, "rate_limited");
    const body = await readJson(request);
    if (!exactKeys(body, ["platform", "push_token", "app_id"])) throw new HttpError(400, "bad_request");
    const allowedApps = (env.ALLOWED_APP_IDS || "ai.commandem").split(",");
    if (!allowedApps.includes(body.app_id)) throw new HttpError(400, "bad_request");
    const tokenOk =
      body.platform === "ios"
        ? typeof body.push_token === "string" && /^[0-9a-fA-F]{64,200}$/.test(body.push_token)
        : body.platform === "android"
          ? typeof body.push_token === "string" && /^[A-Za-z0-9_:.-]{20,4096}$/.test(body.push_token)
          : false;
    if (!tokenOk) throw new HttpError(400, "bad_request");
    await bump(env, key, 7200);
    const deviceId = hex(crypto.getRandomValues(new Uint8Array(16)));
    const secret = b64u(crypto.getRandomValues(new Uint8Array(32)));
    const t = Math.floor(now() / 1000);
    await env.RELAY_KV.put(
      `dev:${deviceId}`,
      JSON.stringify({ platform: body.platform, push_token: body.push_token, app_id: body.app_id, secret_hash: await sha256Hex(secret), created_at: t, last_seen: t }),
    );
    return reply(201, { device_id: deviceId, device_secret: secret });
  }

  async function addMac(request, env, deviceId) {
    if (!(await authDevice(request, env, deviceId))) return denied();
    const body = await readJson(request);
    if (!exactKeys(body, ["mac_id", "wake_key"]) || !ID.test(body.mac_id) || !HEX64.test(body.wake_key)) throw new HttpError(400, "bad_request");
    const existing = (await env.RELAY_KV.list({ prefix: `mac:${deviceId}:` })).keys;
    if (existing.length >= MAX_MACS && !existing.some((k) => k.name === `mac:${deviceId}:${body.mac_id}`)) throw new HttpError(409, "too_many_macs");
    await env.RELAY_KV.put(`mac:${deviceId}:${body.mac_id}`, JSON.stringify({ wake_key: body.wake_key, created_at: Math.floor(now() / 1000) }));
    return reply(201, { ok: true });
  }

  async function deleteMac(request, env, deviceId, macId) {
    if (!(await authDevice(request, env, deviceId))) return denied();
    await env.RELAY_KV.delete(`mac:${deviceId}:${macId}`);
    return reply(200, { ok: true });
  }

  async function removeDevice(env, deviceId) {
    for (const k of (await env.RELAY_KV.list({ prefix: `mac:${deviceId}:` })).keys) await env.RELAY_KV.delete(k.name);
    await env.RELAY_KV.delete(`dev:${deviceId}`);
  }

  async function deleteDevice(request, env, deviceId) {
    if (!(await authDevice(request, env, deviceId))) return denied();
    await removeDevice(env, deviceId);
    return reply(200, { ok: true });
  }

  async function wake(request, env) {
    const body = await readJson(request);
    if (
      !exactKeys(body, ["device_id", "mac_id", "ts", "nonce"]) ||
      !ID.test(body.device_id) ||
      !ID.test(body.mac_id) ||
      !Number.isInteger(body.ts) ||
      typeof body.nonce !== "string" ||
      !NONCE.test(body.nonce)
    ) {
      throw new HttpError(400, "bad_request");
    }
    const dev = await kvGetJson(env, `dev:${body.device_id}`);
    const mac = dev ? await kvGetJson(env, `mac:${body.device_id}:${body.mac_id}`) : null;
    const sig = unhex(request.headers.get("x-signature") || "");
    // Always run one HMAC verify, against a dummy key when the device or Mac is
    // unknown, so both paths cost the same.
    const key = mac ? unhex(mac.wake_key) : new Uint8Array(32);
    const sigOk = sig && sig.length === 32 ? await hmacVerify(key, sig, canonicalWake(body.device_id, body.mac_id, body.ts, body.nonce)) : false;
    if (!dev || !mac || !sigOk) {
      log({ event: "denied", cause: !dev ? "unknown_device" : !mac ? "unknown_mac" : "bad_signature" });
      return denied();
    }
    // From here the caller holds a valid key, so specific errors are safe.
    if (Math.abs(Math.floor(now() / 1000) - body.ts) > MAX_SKEW_S) throw new HttpError(400, "stale_timestamp");
    const nonceKey = `n:${body.device_id}:${body.mac_id}:${body.nonce}`;
    if ((await env.RELAY_KV.get(nonceKey)) !== null) throw new HttpError(409, "replayed_nonce");
    await env.RELAY_KV.put(nonceKey, "1", { expirationTtl: NONCE_TTL_S });

    const t = now();
    const minute = Math.floor(t / 60000);
    const day = Math.floor(t / 86400000);
    const keys = [];
    for (const scope of [`d:${body.device_id}`, `m:${body.mac_id}`]) {
      keys.push([`rl:${scope}:min:${minute}`, num(env, "RATE_PER_MIN"), 120], [`rl:${scope}:day:${day}`, num(env, "RATE_PER_DAY"), 90000]);
    }
    for (const [k, limit] of keys) {
      if ((await count(env, k)) >= limit) throw new HttpError(429, "rate_limited", { "retry-after": "60" });
    }
    for (const [k, , ttl] of keys) await bump(env, k, ttl);

    const outcome = dev.platform === "ios" ? await sendApns(env, dev, body.mac_id) : await sendFcm(env, dev, body.mac_id);
    if (outcome === "gone") {
      await removeDevice(env, body.device_id);
      throw new HttpError(410, "device_gone");
    }
    if (outcome !== "ok") throw new HttpError(outcome === "unconfigured" ? 503 : 502, outcome === "unconfigured" ? "not_configured" : "upstream_error");
    dev.last_seen = Math.floor(t / 1000);
    await env.RELAY_KV.put(`dev:${body.device_id}`, JSON.stringify(dev));
    return reply(200, { ok: true });
  }

  // ---- delivery ----------------------------------------------------------
  async function sendApns(env, dev, macId) {
    if (!env.APNS_KEY || !env.APNS_KEY_ID || !env.APNS_TEAM_ID) return "unconfigured";
    const t = Math.floor(now() / 1000);
    // APNs wants a fresh token no more than every 20 minutes and under an hour old.
    if (!apnsJwt || t - apnsJwt.at > 2400) {
      apnsJwt = { at: t, jwt: await signJwt("ES256", env.APNS_KEY, { kid: env.APNS_KEY_ID }, { iss: env.APNS_TEAM_ID, iat: t }) };
    }
    const origin = env.APNS_ORIGIN || "https://api.push.apple.com";
    const res = await doFetch(`${origin}/3/device/${dev.push_token}`, {
      method: "POST",
      headers: {
        authorization: `bearer ${apnsJwt.jwt}`,
        "apns-topic": env.APNS_TOPIC || "ai.commandem",
        "apns-push-type": "background",
        "apns-priority": "5",
        "apns-collapse-id": "wake",
      },
      body: JSON.stringify({ aps: { "content-available": 1 }, m: macId }),
    });
    if (res.status === 200) return "ok";
    let reason = "";
    try {
      reason = (await res.json()).reason || "";
    } catch {}
    log({ event: "apns_error", status: res.status, reason });
    if (res.status === 410 || (res.status === 400 && (reason === "BadDeviceToken" || reason === "DeviceTokenNotForTopic"))) return "gone";
    if (res.status === 403) apnsJwt = null;
    return "error";
  }

  async function fcmAccessToken(env, sa) {
    const t = Math.floor(now() / 1000);
    if (fcmToken && fcmToken.exp - 60 > t) return fcmToken.token;
    const uri = env.FCM_TOKEN_URI || sa.token_uri || "https://oauth2.googleapis.com/token";
    const assertion = await signJwt("RS256", sa.private_key, {}, {
      iss: sa.client_email,
      scope: "https://www.googleapis.com/auth/firebase.messaging",
      aud: uri,
      iat: t,
      exp: t + 3600,
    });
    const res = await doFetch(uri, {
      method: "POST",
      headers: { "content-type": "application/x-www-form-urlencoded" },
      body: new URLSearchParams({ grant_type: "urn:ietf:params:oauth:grant-type:jwt-bearer", assertion }).toString(),
    });
    if (res.status !== 200) {
      log({ event: "fcm_oauth_error", status: res.status });
      return null;
    }
    const j = await res.json();
    fcmToken = { token: j.access_token, exp: t + (Number(j.expires_in) || 3000) };
    return fcmToken.token;
  }

  async function sendFcm(env, dev, macId) {
    let sa;
    try {
      sa = JSON.parse(env.FCM_SERVICE_ACCOUNT || "");
    } catch {
      return "unconfigured";
    }
    if (!sa.client_email || !sa.private_key || !sa.project_id) return "unconfigured";
    const access = await fcmAccessToken(env, sa);
    if (!access) return "error";
    const origin = env.FCM_ORIGIN || "https://fcm.googleapis.com";
    const res = await doFetch(`${origin}/v1/projects/${sa.project_id}/messages:send`, {
      method: "POST",
      headers: { authorization: `Bearer ${access}`, "content-type": "application/json" },
      body: JSON.stringify({ message: { token: dev.push_token, data: { wake: "1", m: macId }, android: { priority: "NORMAL", collapse_key: "wake" } } }),
    });
    if (res.status === 200) return "ok";
    log({ event: "fcm_error", status: res.status });
    if (res.status === 404) return "gone";
    if (res.status === 401) fcmToken = null;
    return "error";
  }

  // ---- dispatch ----------------------------------------------------------
  async function route(request, env) {
    const { pathname } = new URL(request.url);
    const parts = pathname.split("/").filter(Boolean); // v1 devices ...
    if (parts[0] !== "v1") throw new HttpError(404, "not_found");
    const method = request.method;
    const need = (m) => {
      if (method !== m) throw new HttpError(405, "method_not_allowed");
    };
    if (parts[1] === "wake" && parts.length === 2) {
      need("POST");
      return wake(request, env);
    }
    if (parts[1] === "devices") {
      if (parts.length === 2) {
        need("POST");
        return register(request, env);
      }
      const id = parts[2];
      if (parts.length === 3) {
        need("DELETE");
        return deleteDevice(request, env, id);
      }
      if (parts[3] === "macs" && parts.length === 4) {
        need("POST");
        return addMac(request, env, id);
      }
      if (parts[3] === "macs" && parts.length === 5) {
        need("DELETE");
        return deleteMac(request, env, id, parts[4]);
      }
    }
    throw new HttpError(404, "not_found");
  }

  return {
    async fetch(request, env) {
      try {
        return await route(request, env);
      } catch (e) {
        if (e instanceof HttpError) return reply(e.status, { error: e.code, code: e.code }, e.extra);
        log({ event: "internal_error", message: String(e && e.message) });
        return reply(500, { error: "internal", code: "internal" });
      }
    },
  };
}
