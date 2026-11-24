# Commandem push relay

A Cloudflare Worker that wakes a paired phone. APNs directly for iOS, FCM HTTP
v1 for Android. It carries no content: a push says "wake up" plus an opaque
Mac id, and the phone then fetches the details from its paired Mac over the
owner's own transport.

Plain JavaScript, zero npm runtime dependencies (WebCrypto for the ES256 APNs
JWT, HMAC-SHA256 wake signatures and the RS256 Google OAuth assertion).

## Protocol (v1)

| Call | Auth | Purpose |
|---|---|---|
| `POST /v1/devices` `{platform, push_token, app_id}` | none (per-IP rate limit) | Phone registers; returns `{device_id, device_secret}` |
| `POST /v1/devices/{id}/macs` `{mac_id, wake_key}` | `Authorization: Bearer <device_secret>` | Phone registers a paired Mac and its wake key |
| `DELETE /v1/devices/{id}` | device secret | Unregister, removes its Macs |
| `DELETE /v1/devices/{id}/macs/{mac_id}` | device secret | Unpair one Mac |
| `POST /v1/wake` `{device_id, mac_id, ts, nonce}` | `X-Signature` | Mac wakes the phone |

- `wake_key` is derived by the phone: `HMAC-SHA256(device_secret, mac_id)`, hex.
- The signature is `hex(HMAC-SHA256(wake_key, canonical))` where `canonical` is
  `commandem-wake-v1`, `device_id`, `mac_id`, `ts`, `nonce` joined by LF.
  `testdata/signing-vectors.json` holds vectors read by both these tests and
  `internal/pushrelay`.
- Wake checks, in order: body shape (exactly four fields), signature, timestamp
  within 5 minutes, nonce never seen (10 minute memory), rate limits
  (30 per minute and 300 per day, per device and per Mac, counted separately).
- Auth failures return one identical response (`401 {"code":"denied"}`) for an
  unknown device, an unknown Mac, a malformed or wrong signature and a wrong
  device secret. The real cause is written to the Worker log only. Specific
  codes (`stale_timestamp`, `replayed_nonce`, `rate_limited`, `device_gone`)
  appear only after a valid signature.
- A dead push token (APNs 410 or BadDeviceToken, FCM 404) deletes the device.

## What it stores (Workers KV, binding `RELAY_KV`)

- `dev:{device_id}`: platform, push token, app id, SHA-256 of the device
  secret (never the secret), `created_at`, `last_seen`.
- `mac:{device_id}:{mac_id}`: the wake key and `created_at`. This is a symmetric
  key, so a KV leak would let someone forge wakes (content-free nudges, still
  rate limited) but not read anything.
- Short-lived nonce markers and rate counters (TTL minutes to a day).

## What it never sees

Agent output, prompts, project names, approval text, or anything beyond
`{device_id, mac_id, ts, nonce}`. Requests with any extra field are refused, and
the outbound APNs body is exactly `{"aps":{"content-available":1},"m":"<mac_id>"}`
(headers: topic `ai.commandem`, push type `background`, priority 5). The FCM
message is a data message `{wake:"1", m:"<mac_id>"}` and nothing else.

## Known limits

KV is not atomic, so two simultaneous wakes can slip past a nonce or counter
check, and the rate limits are best effort. If exact limits matter, move the
counters and nonce set into one Durable Object per device.

## Secrets and configuration

Set with `wrangler secret put` (never in files or the repo):

- `APNS_KEY`: the `.p8` PEM text
- `APNS_KEY_ID`, `APNS_TEAM_ID`
- `FCM_SERVICE_ACCOUNT`: service account JSON (Firebase Cloud Messaging scope)

Optional plain vars: `APNS_ORIGIN` (default `https://api.push.apple.com`; use
`https://api.sandbox.push.apple.com` for development builds), `APNS_TOPIC`
(default `ai.commandem`), `ALLOWED_APP_IDS` (default `ai.commandem`),
`RATE_PER_MIN`, `RATE_PER_DAY`, `REG_PER_HOUR`.

## Test

```bash
make push-relay-test        # node:test, no install, no network, throwaway keys
```

The tests use a fake `fetch` for APNs, FCM and Google OAuth. The Go end-to-end
test (`internal/pushrelay`) runs this same Worker module under Node on loopback
(`test/local-server.mjs`).

## Deploy to a test name

Only with the coordinator's go; production routes and DNS need the owner's go.

```bash
cd workers/push-relay
wrangler kv namespace create RELAY_KV --env test   # paste the id into [env.test]
wrangler secret put APNS_KEY --env test            # and the other secrets above
wrangler deploy --env test                         # commandem-push-relay-test.<account>.workers.dev
```
