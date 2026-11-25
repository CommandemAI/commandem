const prefix = "/account-notify/";
const day = 86_400_000;
const maxBody = 4096;
const maxSubscribers = 1000;
const encoder = new TextEncoder();
const decoder = new TextDecoder();
const accepted = "If this address can be added, you'll receive an email with a link to confirm.";

function page(status, title, content) {
  return new Response(
    `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>${title} · Commandem</title><main><h1>${title}</h1>${content}<p><a href="/">Back to Commandem</a></p></main></html>`,
    { status, headers: {
      "content-type": "text/html; charset=utf-8",
      "cache-control": "no-store",
      "referrer-policy": "strict-origin",
      "x-robots-tag": "noindex, nofollow",
      "x-content-type-options": "nosniff",
      "content-security-policy": "default-src 'none'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'",
    } },
  );
}

const message = (status, title, text) => page(status, title, `<p>${text}</p>`);

async function readForm(request) {
  if (request.headers.get("content-type")?.split(";")[0] !== "application/x-www-form-urlencoded" || !request.body) {
    return { error: 400 };
  }
  const reader = request.body.getReader();
  const data = new Uint8Array(maxBody);
  let length = 0;
  for (;;) {
    const { value, done } = await reader.read();
    if (done) return { form: new URLSearchParams(decoder.decode(data.subarray(0, length))) };
    if (length + value.length > data.length) {
      await reader.cancel();
      return { error: 413 };
    }
    data.set(value, length);
    length += value.length;
  }
}

function normalizeEmail(value) {
  const email = value?.trim().toLowerCase();
  if (!email || email.length > 254) return null;
  const match = /^([a-z0-9_+!#$%&'*\/=?^`{|}~-]+(?:\.[a-z0-9_+!#$%&'*\/=?^`{|}~-]+)*)@([a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+)$/.exec(email);
  return match && match[1].length <= 64 ? email : null;
}

function linkKey(value) {
  const bytes = Uint8Array.from(atob(value), char => char.charCodeAt(0));
  if (bytes.length !== 32) throw new Error("Invalid notification link key");
  return crypto.subtle.importKey("raw", bytes, "AES-GCM", false, ["encrypt", "decrypt"]);
}

async function seal(key, action, email, consentAt, expires) {
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const ciphertext = await crypto.subtle.encrypt({ name: "AES-GCM", iv, additionalData: encoder.encode(action) },
    key, encoder.encode(JSON.stringify([email, consentAt, expires])));
  const bytes = new Uint8Array(iv.length + ciphertext.byteLength);
  bytes.set(iv);
  bytes.set(new Uint8Array(ciphertext), iv.length);
  return btoa(String.fromCharCode(...bytes)).replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/, "");
}

async function openToken(key, action, token, now) {
  if (!token || !/^[A-Za-z0-9_-]{38,640}$/.test(token)) return null;
  try {
    const bytes = Uint8Array.from(atob(token.replaceAll("-", "+").replaceAll("_", "/")), char => char.charCodeAt(0));
    const plain = await crypto.subtle.decrypt({
      name: "AES-GCM", iv: bytes.subarray(0, 12), additionalData: encoder.encode(action),
    }, key, bytes.subarray(12));
    const [email, consentAt, expires] = JSON.parse(decoder.decode(plain));
    return now < expires ? { email, consentAt } : null;
  } catch {
    return null;
  }
}

async function subscribe(request, form, env, now, send) {
  const ip = request.headers.get("CF-Connecting-IP");
  if (!ip) return message(403, "Request refused", "Submit from the Commandem website.");
  const limit = await env.SIGNUP_LIMIT.limit({ key: ip });
  if (!limit.success) return message(429, "Try again shortly", "Too many notification requests. Wait a minute and try again.");
  if (form.get("website")) return message(202, "Check your inbox", accepted);
  const email = normalizeEmail(form.get("email"));
  if (!email || form.get("consent") !== "yes") {
    return message(400, "Email and consent required", "Enter a valid email address and check the consent box.");
  }
  if (!env.MAIL_FROM || !env.MAIL_API_KEY) throw new Error("Notification mail is unavailable");
  const key = await linkKey(env.LINK_KEY);
  const confirm = await seal(key, "confirm", email, now, now + day);
  const remove = await seal(key, "remove", email, now, now + 30 * day);
  // One atomic statement prevents duplicate mail and enforces the list cap.
  const inserted = await env.DB.prepare(`INSERT OR IGNORE INTO subscribers (email, consent_at)
    SELECT ?, ? WHERE (SELECT count(*) FROM subscribers) < ?`).bind(email, now, maxSubscribers).run();
  if (!inserted.meta.changes) return message(202, "Check your inbox", accepted);

  try {
    const response = await send("https://api.resend.com/emails", {
      method: "POST",
      headers: { authorization: `Bearer ${env.MAIL_API_KEY}`, "content-type": "application/json" },
      body: JSON.stringify({
        from: env.MAIL_FROM, to: [email], subject: "Confirm your Commandem account notification",
        text: `Confirm within 24 hours to get one email when Commandem accounts open.\n\n${env.PUBLIC_ORIGIN}${prefix}confirm?token=${confirm}\n\nTo remove your email from this list:\n${env.PUBLIC_ORIGIN}${prefix}remove?token=${remove}\n`,
      }),
      signal: AbortSignal.timeout(5000),
      redirect: "error",
    });
    if (!response.ok) throw new Error("Confirmation mail failed");
  } catch {
    await env.DB.prepare("DELETE FROM subscribers WHERE email = ? AND consent_at = ? AND confirmed = 0").bind(email, now).run();
    return message(503, "Confirmation email unavailable", "Try again later.");
  }
  return message(202, "Check your inbox", accepted);
}

async function manage(action, token, method, env, now) {
  const claims = await openToken(await linkKey(env.LINK_KEY), action, token, now);
  if (!claims) return message(400, "Link expired or invalid", "You can return to the website or contact privacy@commandem.ai.");
  const confirm = action === "confirm";
  const title = confirm ? "Confirm your notification" : "Remove your email";
  if (method === "GET") {
    // Opening a link, including a mail scanner's visit, never changes state.
    return page(200, title, `<form method="post" action="${prefix}${action}">
      <input type="hidden" name="token" value="${token}"><button type="submit">${title}</button></form>`);
  }
  const query = confirm
    ? "UPDATE subscribers SET confirmed = 1 WHERE email = ? AND consent_at = ?"
    : "DELETE FROM subscribers WHERE email = ? AND consent_at = ?";
  const result = await env.DB.prepare(query).bind(claims.email, claims.consentAt).run();
  if (confirm && !result.meta.changes) {
    return message(400, "Link expired or invalid", "This request is no longer on the list.");
  }
  return confirm
    ? message(200, "Notification confirmed", "We'll email you once when Commandem accounts open.")
    : message(200, "Email removed", "This request is no longer on the notification list.");
}

export function createWorker({ now = Date.now, fetch: send = fetch } = {}) {
  return {
    async fetch(request, env) {
      const url = new URL(request.url);
      const action = url.pathname.slice(prefix.length);
      if (env.ENABLED !== "1" || url.origin !== env.PUBLIC_ORIGIN || !url.pathname.startsWith(prefix) ||
          !["subscribe", "confirm", "remove"].includes(action)) {
        return message(404, "Page not found", "This page is unavailable.");
      }
      if (action === "subscribe" && env.SIGNUPS_OPEN !== "1") {
        return message(404, "Sign-ups closed", "The account notification list is closed to new requests.");
      }
      try {
        if (request.method === "GET" && action !== "subscribe") {
          return await manage(action, url.searchParams.get("token"), "GET", env, now());
        }
        if (request.method !== "POST") return message(405, "Method not allowed", "Submit the form on the website.");
        if (request.headers.get("origin") !== env.PUBLIC_ORIGIN) {
          return message(403, "Request refused", "Submit from the Commandem website.");
        }
        const { form, error } = await readForm(request);
        if (error) return message(error, "Invalid request", "Submit the form on the website.");
        return action === "subscribe"
          ? await subscribe(request, form, env, now(), send)
          : await manage(action, form.get("token"), "POST", env, now());
      } catch {
        return message(503, "Notification list unavailable", "Try again later.");
      }
    },
    async scheduled(_event, env) {
      if (env.ENABLED !== "1") return;
      const at = now();
      await env.DB.prepare("DELETE FROM subscribers WHERE consent_at <= ? OR (confirmed = 0 AND consent_at <= ?)")
        .bind(at - 30 * day, at - day).run();
    },
  };
}

export default createWorker();
