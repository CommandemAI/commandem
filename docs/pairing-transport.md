# Pairing and transport: HTTPS with a pinned key

Mission `m-92ecc379`. Owner decision, 2026-11-24: phone and web clients use
HTTPS by default; plain HTTP is accepted only over Tailscale.

## Why

- **Trigger.** The iOS, Android and web audits (2026-11-24) each found the
  same thing: a paired device's bearer token, which can dispatch agents,
  travels over plain HTTP by default.
- **Evidence.** `commandem pair` handed out `http://` URLs
  (`detectWebURL`), `commandem web` bound `0.0.0.0:7375` with
  `ListenAndServe`, iOS ships `NSAllowsArbitraryLoads`, and Android (target
  SDK 35) blocks cleartext, so it very likely could not connect at all.
- **Mechanism.** Anyone on the same Wi-Fi can read a plain-HTTP bearer token.
  A public certificate authority will not certify a LAN name, a tailnet
  address or a bare IP, so ordinary HTTPS was not available either.
- **Change.** The Mac makes its own long-lived certificate and pairing hands
  the device the fingerprint of its public key over the channel pairing
  already trusts (a QR on the Mac's own screen). The device pins that key.
- **Effect.** Token and traffic are encrypted and the server is authenticated
  on any network, with no certificate authority and nothing to install.
- **Confidence.** The server side is tested (handshake, pin, refusal, payload,
  rotation). No client pins yet; until one does, the pin protects nothing.

## What the Mac serves

`commandem web` and `commandem daemon --web` answer HTTPS and plain HTTP on
the same port (default 7375). The first byte of a connection decides: a TLS
handshake goes to TLS, anything else is treated as plain HTTP.

Which addresses listen is a separate rule (`cmd/commandem/web_bind.go`): this
Mac and its Tailscale addresses by default, the local network only with
`--listen-lan` or an explicit `--listen`. Every bound address gets the same
transport rule, so a local-network bind serves HTTPS and refuses plain HTTP.

Plain HTTP is served only when one of these holds:

| Path | Rule |
|---|---|
| Loopback | the connection is from and to a loopback address |
| Tailscale | it arrived on one of this Mac's Tailscale addresses (an address in `100.64.0.0/10` or `fd7a:115c:a1e0::/48` on a point-to-point interface) and came from an address in those ranges |

Both halves of the Tailscale rule are required. The interface test keeps a
carrier network that hands out `100.64.0.0/10` on ordinary Wi-Fi from being
mistaken for Tailscale. If the interface table cannot be read, only loopback
is served.

Any other plain-HTTP request gets `426 Upgrade Required`, `Content-Type:
text/plain`, and a body that states the reason and the `https://` address to
use. No application handler runs, so the token is never evaluated. (The
client has still sent it in the clear by then; the refusal stops the habit,
it cannot unsend the request.)

Logic: `internal/webtransport` (rule and one-port listener),
`internal/tlscert` (certificate), `cmd/commandem/web_transport.go` (glue).

## The certificate

- Self-signed ECDSA P-256, valid ten years, TLS 1.2 or later, HTTP/1.1.
- Stored in the support directory: `tls/web-key.pem` (mode 0600) and
  `tls/web-cert.pem` (mode 0644), written atomically.
- Subject alternative names: `localhost`, `127.0.0.1`, `::1`, the host name
  and its `.local` form, and the Tailscale addresses and MagicDNS name when
  Tailscale is up.
- A file whose mode is wrong is set back and the reason is logged. A file
  that is not a regular file, a damaged file, or a certificate that does not
  match the key stops the server with an error that names the fix. Nothing is
  silently replaced, because a new key is a new pin.
- When the Mac gains a name or address the certificate does not list, or the
  certificate is within 30 days of expiry, it is reissued **with the same
  key**. The pin does not change.
- `commandem web --rotate-cert` is the only thing that makes a new key. It
  asks first (`--yes` skips the question), prints the new pin on stdout, and
  is refused inside an unattended agent run or a plugin. After a rotation,
  restart phone access and pair every device again.

## The pin

```
pin = "sha256/" + base64url_nopad( SHA-256( DER SubjectPublicKeyInfo ) )
```

The value is always `sha256/` followed by 43 characters from
`A-Z a-z 0-9 - _`.

In Go the hashed bytes are `cert.RawSubjectPublicKeyInfo`; a test vector
checks them against an independent `openssl` fingerprint
(`internal/tlscert/testdata/openssl-p256.crt`). A client must accept both
base64 alphabets, with or without padding.

The digest is over the certificate's SubjectPublicKeyInfo, the same input as
HPKP, OkHttp's `CertificatePinner` and Android's network security config. The
encoding is base64url without padding so the value needs no escaping in a
query string. To feed a tool that wants standard base64, replace `-` with
`+`, `_` with `/`, and append one `=`.

## Pairing payload

Additive and backward compatible. Values are not percent-encoded.

| Form | Payload |
|---|---|
| App deep link | `commandem://pair?u=<url>&c=<code>[&pin=sha256/<base64url>]` |
| Web (`pair --web`) | `<url>/pair?c=<code>[&pin=sha256/<base64url>]` |
| `pair --json` | the existing object, plus `"pin": "sha256/<base64url>"` when a pin applies |
| Manual entry | the printed `URL`, `Code` and, when a pin applies, `Pin` lines |

`<url>` is `https://<host>:7375` by default: the Tailscale MagicDNS name when
Tailscale is up, otherwise `<hostname>.local`.

`pin` is present exactly when the URL is `https://` and the server at that
URL presented this Mac's own certificate during the pairing preflight. That
gives a client three cases:

| Payload | Client behavior |
|---|---|
| `https://` with `pin` | Pin. Accept the server only if its key hashes to the pin. Do not fall back to system trust. |
| `https://` without `pin` | Ordinary certificate trust. The owner put a real certificate in front (Tailscale serve, a reverse proxy). |
| `http://` | Plain HTTP. Allow only for a literal Tailscale address, a loopback address or `localhost`. Never for a name, MagicDNS included: a name can resolve anywhere. The server refuses it anywhere else. |

`commandem pair --http` hands out the `http://` form on the Mac's literal
Tailscale address (`http://100.x.y.z:7375`). It exists for the tailnet and as
the bridge for app builds that cannot pin yet. An older client
ignores the unknown `pin` parameter, but it cannot complete TLS against a
self-signed certificate, so it needs `--http` over Tailscale until it is
updated.

## What a client must do

Common to iOS and Android:

1. Parse `pin` from the payload (or the manual-entry field) and store it with
   the server profile, next to the URL and token.
2. On every TLS handshake to that profile, including the first `POST
   /api/pair`, take the leaf certificate, hash its SubjectPublicKeyInfo with
   SHA-256, and compare with the stored pin. Reject on mismatch. Skip chain,
   expiry and host name checks: the certificate is self-signed, and the pin is
   the stronger statement.
3. On mismatch, say that the Mac's certificate changed and offer to pair
   again. Never offer "trust anyway".
4. Refuse an `http://` URL unless the host is a literal address in
   `100.64.0.0/10` or `fd7a:115c:a1e0::/48`, a loopback address, or
   `localhost`. iOS does this as of `6112d77c8` (`MobileTransport.swift`).
5. Apply the pin before the one-time code is sent, so the code never reaches
   a server that is not the Mac that showed the QR.

iOS:

- Handle `NSURLAuthenticationMethodServerTrust` in the `URLSession` delegate:
  copy the leaf key with `SecTrustCopyKey`, export it with
  `SecKeyCopyExternalRepresentation`, prepend the fixed 26-byte P-256
  SubjectPublicKeyInfo header, hash, compare, and answer with
  `.useCredential` or `.cancelAuthenticationChallenge`.
- Replace `NSAllowsArbitraryLoads` with `NSAllowsLocalNetworking` plus an
  exception for the Tailscale plain-HTTP case. App Transport Security still
  applies its protocol rules to the pinned connection; TLS 1.2 with ECDHE and
  a P-256 key meets them.

Android:

- Build the `OkHttpClient` for a pinned profile with an `X509TrustManager`
  that accepts only a leaf whose `publicKey.encoded` (already
  SubjectPublicKeyInfo DER) hashes to the pin, and a `HostnameVerifier` that
  accepts the profile's host. `CertificatePinner` alone is not enough: it
  runs after the platform's chain check, which a self-signed leaf fails.
- Keep cleartext off globally. Network security config cannot express a CIDR,
  so permit cleartext in config and enforce rule 4 in the app before any
  request is built.

## Limits

- **Browsers cannot pin.** A browser opening `https://<host>:7375/pair` shows
  a certificate warning, and a service worker will not register on an origin
  with a certificate error, so install and Web Push do not work that way. For
  the web client, use Tailscale (plain HTTP on the tailnet, or `tailscale
  serve` for a certificate the browser trusts). The `pin` on the web payload
  is informational.
- **Outpost nodes are unchanged.** `commandem node` still serves plain HTTP;
  fleet clients do not pin yet.
- **A running server keeps its certificate.** After `--rotate-cert` the
  server presents the old key until it restarts.
- **The Mac app's fallback address is a guess.** When `pair --show-url` is
  unavailable the app derives `https://<hostname>.local:7375` itself
  (`WebBoundURL`), without the Tailscale lookup.
