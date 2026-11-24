// WebCrypto helpers for the push relay. Zero dependencies.
const enc = new TextEncoder();

export function utf8(s) {
  return enc.encode(s);
}

export function hex(bytes) {
  return [...new Uint8Array(bytes)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

export function unhex(s) {
  if (typeof s !== "string" || s.length % 2 !== 0 || !/^[0-9a-fA-F]*$/.test(s)) return null;
  const out = new Uint8Array(s.length / 2);
  for (let i = 0; i < out.length; i++) out[i] = parseInt(s.slice(i * 2, i * 2 + 2), 16);
  return out;
}

export function b64u(bytes) {
  let s = "";
  for (const b of new Uint8Array(bytes)) s += String.fromCharCode(b);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export async function sha256Hex(s) {
  return hex(await crypto.subtle.digest("SHA-256", utf8(s)));
}

// Constant-time HMAC check through WebCrypto verify.
export async function hmacVerify(keyBytes, sigBytes, message) {
  const key = await crypto.subtle.importKey("raw", keyBytes, { name: "HMAC", hash: "SHA-256" }, false, ["verify"]);
  return crypto.subtle.verify("HMAC", key, sigBytes, utf8(message));
}

// Equal-length constant-time string compare (lengths are not secret here).
export function safeEqual(a, b) {
  if (a.length !== b.length) return false;
  let d = 0;
  for (let i = 0; i < a.length; i++) d |= a.charCodeAt(i) ^ b.charCodeAt(i);
  return d === 0;
}

function pemToDer(pem) {
  const body = pem.replace(/-----[A-Z ]+-----/g, "").replace(/\s+/g, "");
  const bin = atob(body);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

// ES256 (APNs) and RS256 (Google OAuth) JWTs. WebCrypto ECDSA already emits
// the raw r||s form JWT wants.
export async function signJwt(alg, pkcs8Pem, header, claims) {
  const params =
    alg === "ES256"
      ? { import: { name: "ECDSA", namedCurve: "P-256" }, sign: { name: "ECDSA", hash: "SHA-256" } }
      : { import: { name: "RSASSA-PKCS1-v1_5", hash: "SHA-256" }, sign: { name: "RSASSA-PKCS1-v1_5" } };
  const key = await crypto.subtle.importKey("pkcs8", pemToDer(pkcs8Pem), params.import, false, ["sign"]);
  const input = `${b64u(utf8(JSON.stringify({ alg, typ: "JWT", ...header })))}.${b64u(utf8(JSON.stringify(claims)))}`;
  const sig = await crypto.subtle.sign(params.sign, key, utf8(input));
  return `${input}.${b64u(sig)}`;
}
