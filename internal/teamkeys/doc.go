// Package teamkeys holds the keys and envelopes of the shared board: device
// keys, the workspace root key, the signed roster, HPKE key wraps, key packets
// with back links, board sealing, freeze records, the recovery kit, request
// signatures and fingerprints.
//
// The package is pure. It does no network or file I/O and keeps no global
// state; callers own storage (store.WriteAtomic, quarantine) and transport.
// Marshal and Parse functions produce and read the bytes of the key files, so
// the caller decides where they live.
//
// Design: the teams brief, section 4 (key lifecycle) and 4.8 (threat model).
// Every signature and every HKDF or HPKE info starts with a distinct context
// string inside a length-prefixed frame, so bytes made for one purpose cannot
// verify or decrypt as another. Signing keys (Ed25519) never encrypt and
// encryption keys (X25519) never sign; there is no conversion between them.
//
// Every wire object carries a schema_version and a reader refuses a version
// newer than SchemaVersion. Signed objects carry their body as the exact
// signed bytes, so additive fields survive an older reader without any JSON
// canonicalization.
//
// Not claimed: forward secrecy inside an epoch, hidden traffic metadata, or
// protection after a member's own Mac is compromised. The composition is
// home-made from standard primitives and needs a security review before
// anyone outside the two owners relies on it (PREVIEW).
//
// Key material never appears in fmt output: the private key types and
// WorkspaceKey print as "[redacted]".
package teamkeys
