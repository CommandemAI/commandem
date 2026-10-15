// Pure helper for Web Push subscription (docs/design-web-client.md P3:
// "Web Push opt-in toggle in Settings, reusing the fully-shipped webpush.go
// flow verbatim"). The browser's PushManager.subscribe() wants the VAPID
// public key as a raw Uint8Array, but the server (and every push library)
// hands it out as a URL-safe base64 string -- this is the standard
// conversion every Web Push tutorial implements by hand; extracted here so
// it's unit-tested rather than inlined and unverifiable in SettingsScreen.

/** Converts a URL-safe base64 string (no padding required) to a
 * Uint8Array, per the Web Push VAPID key convention. */
export function urlBase64ToUint8Array(base64: string): Uint8Array {
  const padding = "=".repeat((4 - (base64.length % 4)) % 4);
  const normalized = (base64 + padding).replace(/-/g, "+").replace(/_/g, "/");
  const raw = atob(normalized);
  const output = new Uint8Array(raw.length);
  for (let i = 0; i < raw.length; i++) output[i] = raw.charCodeAt(i);
  return output;
}
