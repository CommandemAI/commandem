#!/usr/bin/env python3
"""Print the base64 Ed25519 public key for a Sparkle private key file (base64 of a 32-byte seed).

Stdlib only (RFC 8032 key derivation). Used by update-path-test.sh --throwaway-key, because
the Tart guest has no login keychain to hold the real Commandem key and Sparkle's tools do not
print a public key for a key file. Test: python3 scripts/ed25519_pub.py --selftest
"""
import base64
import hashlib
import sys

P = 2**255 - 19
D = -121665 * pow(121666, P - 2, P) % P
Q = 2**252 + 27742317777372353535851937790883648493
I = pow(2, (P - 1) // 4, P)


def _inv(x):
    return pow(x, P - 2, P)


def _add(a, b):
    (x1, y1, z1, t1), (x2, y2, z2, t2) = a, b
    A = (y1 - x1) * (y2 - x2) % P
    B = (y1 + x1) * (y2 + x2) % P
    C = 2 * t1 * t2 * D % P
    Dd = 2 * z1 * z2 % P
    E, F, G, H = B - A, Dd - C, Dd + C, B + A
    return (E * F % P, G * H % P, F * G % P, E * H % P)


def _mul(s, pt):
    r = (0, 1, 1, 0)
    while s:
        if s & 1:
            r = _add(r, pt)
        pt = _add(pt, pt)
        s >>= 1
    return r


def _base():
    y = 4 * _inv(5) % P
    x2 = (y * y - 1) * _inv(D * y * y + 1) % P
    x = pow(x2, (P + 3) // 8, P)
    if (x * x - x2) % P:
        x = x * I % P
    if x & 1:
        x = P - x
    return (x, y, 1, x * y % P)


def public_key(seed: bytes) -> bytes:
    h = hashlib.sha512(seed).digest()
    a = int.from_bytes(h[:32], "little")
    a &= (1 << 254) - 8
    a |= 1 << 254
    x, y, z, _ = _mul(a, _base())
    zi = _inv(z)
    x, y = x * zi % P, y * zi % P
    return (y | ((x & 1) << 255)).to_bytes(32, "little")


def main(argv):
    if argv == ["--selftest"]:
        seed = bytes.fromhex("9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60")
        want = "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a"
        got = public_key(seed).hex()
        print("ok" if got == want else f"MISMATCH {got}")
        return 0 if got == want else 1
    if len(argv) != 1:
        print("usage: ed25519_pub.py KEYFILE | --selftest", file=sys.stderr)
        return 2
    seed = base64.b64decode(open(argv[0]).read().strip())
    if len(seed) != 32:
        print("key file is not a base64 32-byte seed", file=sys.stderr)
        return 1
    print(base64.b64encode(public_key(seed)).decode())
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
