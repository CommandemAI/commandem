import Foundation
import LocalAuthentication
import Security

// commandem-touchid: the UN-FORGEABLE presence factor for the CapBroker
// (phase 136 option 2, docs/cap-broker-design.md). It is the answer to the
// 2026-09-11 audit's critical finding: the passphrase factor gated only on
// term.IsTerminal, which an agent forges with openpty. A Touch ID signature
// cannot be forged -- the private key lives in the Secure Enclave and every
// use REQUIRES a live fingerprint, which an agent cannot synthesize.
//
// Mechanism: a P-256 key in the Secure Enclave, created with a biometry-gated
// access control (.biometryCurrentSet -- invalidated if the enrolled set
// changes). `enroll` mints it and prints the PUBLIC key; the Go core stores the
// pubkey. `sign` loads the key (which prompts Touch ID) and signs the card
// message; the Go core verifies the ECDSA signature against the enrolled pubkey.
// The private key never leaves the enclave, so even a same-uid process cannot
// extract it, and cannot produce a signature without the human's finger.
//
// Protocol (a tiny shelled helper, the commandem-embed / commandem-generate
// pattern; Foundation + Security + LocalAuthentication only, no UI deps):
//   enroll            -> create the SE key, print the hex X9.63 public key, exit 0
//   sign <hex-msg>    -> Touch ID prompt, print the hex DER signature, exit 0
//   check             -> exit 0 (+ "available") if biometrics are usable AND a
//                        key is enrolled, else exit 1 with a reason (NEVER
//                        prompts) -- so the Go side's Enrolled() is honest
// Built product is "CommandemTouchID"; build.sh installs it as
// ~/go/bin/commandem-touchid next to the commandem binary.
//
// CEILING (honest): this defeats the confused/opportunistic agent (it cannot
// produce a fingerprint). It does NOT defend a hostile same-uid agent that
// replaces this helper binary or swaps the keychain item for a non-biometric
// key under the same tag AND overwrites the Go-side pubkey -- that is the same
// "rewrites the binary" class the design ceiling (2.1) already excludes.

let keyTag = "app.commandem.cap.touchid".data(using: .utf8)!

func fail(_ msg: String) -> Never {
    FileHandle.standardError.write(Data((msg + "\n").utf8))
    exit(1)
}

func hexEncode(_ d: Data) -> String { d.map { String(format: "%02x", $0) }.joined() }

func hexDecode(_ s: String) -> Data? {
    let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
    guard t.count % 2 == 0 else { return nil }
    var out = Data(capacity: t.count / 2)
    var idx = t.startIndex
    while idx < t.endIndex {
        let next = t.index(idx, offsetBy: 2)
        guard let b = UInt8(t[idx..<next], radix: 16) else { return nil }
        out.append(b)
        idx = next
    }
    return out
}

// enrolledNoPrompt reports whether an SE key exists under our tag WITHOUT ever
// triggering biometric auth (kSecUseAuthenticationUISkip). errSecInteractionNotAllowed
// means "the item exists but would need auth" -> still enrolled.
func enrolledNoPrompt() -> Bool {
    let q: [String: Any] = [
        kSecClass as String: kSecClassKey,
        kSecAttrApplicationTag as String: keyTag,
        kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
        kSecReturnRef as String: true,
        kSecUseAuthenticationUI as String: kSecUseAuthenticationUISkip,
    ]
    var item: CFTypeRef?
    let st = SecItemCopyMatching(q as CFDictionary, &item)
    return st == errSecSuccess || st == errSecInteractionNotAllowed
}

func loadKey(prompt: String) -> SecKey? {
    let ctx = LAContext()
    ctx.localizedReason = prompt
    let q: [String: Any] = [
        kSecClass as String: kSecClassKey,
        kSecAttrApplicationTag as String: keyTag,
        kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
        kSecReturnRef as String: true,
        kSecUseAuthenticationContext as String: ctx,
    ]
    var item: CFTypeRef?
    let st = SecItemCopyMatching(q as CFDictionary, &item)
    if st != errSecSuccess { return nil }
    // Force-cast is safe: kSecReturnRef of a key class returns a SecKey.
    return (item as! SecKey)
}

func enroll() {
    // Replace any existing enrollment (the Go side gates this on the current
    // passphrase / interactive human, so an agent can't silently re-enroll).
    let del: [String: Any] = [
        kSecClass as String: kSecClassKey,
        kSecAttrApplicationTag as String: keyTag,
    ]
    SecItemDelete(del as CFDictionary)

    var acErr: Unmanaged<CFError>?
    guard let access = SecAccessControlCreateWithFlags(
        kCFAllocatorDefault,
        kSecAttrAccessibleWhenUnlockedThisDeviceOnly,
        [.privateKeyUsage, .biometryCurrentSet],
        &acErr
    ) else {
        fail("access control: \(acErr!.takeRetainedValue())")
    }

    let attrs: [String: Any] = [
        kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
        kSecAttrKeySizeInBits as String: 256,
        kSecAttrTokenID as String: kSecAttrTokenIDSecureEnclave,
        kSecPrivateKeyAttrs as String: [
            kSecAttrIsPermanent as String: true,
            kSecAttrApplicationTag as String: keyTag,
            kSecAttrAccessControl as String: access,
        ],
    ]
    var err: Unmanaged<CFError>?
    guard let priv = SecKeyCreateRandomKey(attrs as CFDictionary, &err) else {
        fail("create Secure Enclave key (a signed binary + biometrics are required): \(err!.takeRetainedValue())")
    }
    guard let pub = SecKeyCopyPublicKey(priv) else { fail("copy public key") }
    var expErr: Unmanaged<CFError>?
    guard let data = SecKeyCopyExternalRepresentation(pub, &expErr) as Data? else {
        fail("export public key: \(expErr!.takeRetainedValue())")
    }
    // X9.63: 0x04 || X(32) || Y(32) for P-256 -- what Go's elliptic.Unmarshal reads.
    print(hexEncode(data))
}

func sign(_ hexMsg: String) {
    guard let msg = hexDecode(hexMsg) else { fail("sign: argument must be a hex-encoded message") }
    guard let key = loadKey(prompt: "Authorize a Commandem hard-floor command") else {
        fail("no enrolled Touch ID key (run `commandem cap touchid`)")
    }
    var err: Unmanaged<CFError>?
    guard let sig = SecKeyCreateSignature(
        key, .ecdsaSignatureMessageX962SHA256, msg as CFData, &err
    ) as Data? else {
        fail("Touch ID declined or signing failed: \(err!.takeRetainedValue())")
    }
    // DER-encoded ECDSA (ASN.1) over SHA-256(msg) -- Go verifies with VerifyASN1.
    print(hexEncode(sig))
}

func check() {
    let ctx = LAContext()
    var e: NSError?
    if !ctx.canEvaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, error: &e) {
        fail("biometrics unavailable: \(e?.localizedDescription ?? "unknown")")
    }
    if !enrolledNoPrompt() {
        fail("no enrolled Touch ID key")
    }
    print("available")
}

let args = CommandLine.arguments
guard args.count >= 2 else {
    fail("usage: commandem-touchid <enroll|sign <hex-msg>|check>")
}
switch args[1] {
case "enroll": enroll()
case "sign":
    guard args.count >= 3 else { fail("usage: commandem-touchid sign <hex-msg>") }
    sign(args[2])
case "check": check()
default: fail("unknown subcommand \(args[1]) (want enroll|sign|check)")
}
