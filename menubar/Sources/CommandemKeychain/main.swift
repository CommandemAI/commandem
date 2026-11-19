import Foundation
import LocalAuthentication
import Security

// commandem-keychain: reads and writes com.commandem.provider Keychain items
// that carry a user-presence access control (SecAccessControl .userPresence),
// so macOS asks for Touch ID or the login password on EVERY read. The `security`
// CLI cannot create or read such items, which is why this helper exists.
//
// Owner decision 2026-11-05 still binds: this is not a vault. Commandem keeps
// references only; the value lives in the Keychain and is handed to Go over a
// pipe Go owns. This helper prints a value only to its own stdout, only for
// `read`, and never to stderr, argv or a file.
//
// Protocol (shelled by internal/credentialroute/presence.go):
//   read   --account A   Touch ID prompt, print the value on stdout, exit 0
//   write  --account A   read the value from stdin, store it with user presence
//                        (replacing any existing item), exit 0
//   check  --account A   exit 0 if the item exists, never prompts, never prints
//   delete --account A   remove the item, exit 0 (also if it was absent)
//   selfcheck            store and delete a throwaway presence-protected item;
//                        exit 0 only if this build can really store one (never
//                        prompts, never prints). The Go side and the app hide
//                        the Touch ID option unless this passes.
// Exit codes: 0 ok, 3 the person declined or authentication failed, 4 no such
// item, 2 bad usage, 1 any other failure. A diagnostic is a fixed word, never
// OS text that could echo an item.
//
// CEILING (honest): this raises the bar from "any same-user process can read it
// silently" to "a person must authenticate per read". It does not stop a person
// from approving a prompt an agent triggered, and a same-user attacker who
// replaces this binary is the same class the CapBroker design excludes.

let defaultService = "com.commandem.provider"

enum Exit {
    static let ok: Int32 = 0, failure: Int32 = 1, usage: Int32 = 2, denied: Int32 = 3, notFound: Int32 = 4
}

func die(_ word: String, _ code: Int32) -> Never {
    FileHandle.standardError.write(Data((word + "\n").utf8))
    exit(code)
}

/// Pure mapping from a Security status to an exit code, unit-tested.
func exitCode(forStatus status: OSStatus) -> Int32 {
    switch status {
    case errSecSuccess: return Exit.ok
    case errSecItemNotFound: return Exit.notFound
    case errSecUserCanceled, errSecAuthFailed, errSecInteractionNotAllowed: return Exit.denied
    default: return Exit.failure
    }
}

/// Only a test service name may replace the production one, so a test never
/// touches real provider items and a caller cannot redirect production reads.
func resolvedService(_ requested: String?) -> String? {
    guard let requested else { return defaultService }
    return requested.hasPrefix("com.commandem.provider.test") ? requested : nil
}

struct Arguments { let command: String; let account: String; let service: String }

func parse(_ argv: [String]) -> Arguments? {
    if argv == ["selfcheck"] { return Arguments(command: "selfcheck", account: "", service: defaultService + ".selfcheck") }
    guard argv.count >= 3, ["read", "write", "check", "delete"].contains(argv[0]), argv[1] == "--account" else { return nil }
    let account = argv[2]
    guard !account.isEmpty, !account.hasPrefix("-"), account.utf8.count <= 512,
          !account.contains(where: { $0 == "\n" || $0 == "\r" || $0 == "\0" }) else { return nil }
    var requested: String?
    if argv.count == 5 {
        guard argv[3] == "--service" else { return nil }
        requested = argv[4]
    } else if argv.count != 3 { return nil }
    guard let service = resolvedService(requested) else { return nil }
    return Arguments(command: argv[0], account: account, service: service)
}

func baseQuery(_ a: Arguments) -> [String: Any] {
    [kSecClass as String: kSecClassGenericPassword,
     kSecAttrService as String: a.service,
     kSecAttrAccount as String: a.account,
     kSecUseDataProtectionKeychain as String: true]
}

func readItem(_ a: Arguments) -> Never {
    let ctx = LAContext()
    ctx.localizedReason = "Allow Commandem to read the credential \"\(a.account)\" for an agent run"
    var q = baseQuery(a)
    q[kSecReturnData as String] = true
    q[kSecMatchLimit as String] = kSecMatchLimitOne
    q[kSecUseAuthenticationContext as String] = ctx
    var item: CFTypeRef?
    let st = SecItemCopyMatching(q as CFDictionary, &item)
    guard st == errSecSuccess, let data = item as? Data else {
        die(st == errSecItemNotFound ? "not_found" : (exitCode(forStatus: st) == Exit.denied ? "denied" : "failed"), exitCode(forStatus: st) == Exit.ok ? Exit.failure : exitCode(forStatus: st))
    }
    FileHandle.standardOutput.write(data)
    exit(Exit.ok)
}

func checkItem(_ a: Arguments) -> Never {
    let ctx = LAContext()
    ctx.interactionNotAllowed = true
    var q = baseQuery(a)
    q[kSecReturnAttributes as String] = true
    q[kSecUseAuthenticationContext as String] = ctx
    let st = SecItemCopyMatching(q as CFDictionary, nil)
    // The item exists even when reading it would need authentication.
    if st == errSecSuccess || st == errSecInteractionNotAllowed { exit(Exit.ok) }
    exit(st == errSecItemNotFound ? Exit.notFound : Exit.failure)
}

func selfCheck(_ a: Arguments) -> Never {
    var err: Unmanaged<CFError>?
    guard let access = SecAccessControlCreateWithFlags(
        kCFAllocatorDefault, kSecAttrAccessibleWhenUnlockedThisDeviceOnly, .userPresence, &err) else { exit(Exit.failure) }
    let probe = Arguments(command: "selfcheck", account: "probe-" + UUID().uuidString, service: a.service)
    var add = baseQuery(probe)
    add[kSecValueData as String] = Data("probe".utf8)
    add[kSecAttrAccessControl as String] = access
    let st = SecItemAdd(add as CFDictionary, nil)
    if st == errSecSuccess { SecItemDelete(baseQuery(probe) as CFDictionary) }
    exit(st == errSecSuccess ? Exit.ok : Exit.failure)
}

func deleteItem(_ a: Arguments) -> Never {
    let st = SecItemDelete(baseQuery(a) as CFDictionary)
    exit(st == errSecSuccess || st == errSecItemNotFound ? Exit.ok : Exit.failure)
}

func writeItem(_ a: Arguments) -> Never {
    var data = FileHandle.standardInput.readDataToEndOfFile()
    guard !data.isEmpty, data.count <= 64 << 10 else { die("bad_value", Exit.usage) }
    // `security add-generic-password -w` style callers append a newline; a
    // credential never ends in a protocol newline.
    if data.last == 0x0A { data.removeLast() }
    var err: Unmanaged<CFError>?
    guard let access = SecAccessControlCreateWithFlags(
        kCFAllocatorDefault, kSecAttrAccessibleWhenUnlockedThisDeviceOnly, .userPresence, &err) else {
        die("access_control_failed", Exit.failure)
    }
    // A same-name legacy item would stay readable without any prompt; remove
    // it so the presence-protected item is the only copy.
    let legacy: [String: Any] = [kSecClass as String: kSecClassGenericPassword,
                                 kSecAttrService as String: a.service, kSecAttrAccount as String: a.account]
    SecItemDelete(legacy as CFDictionary)
    SecItemDelete(baseQuery(a) as CFDictionary)
    var add = baseQuery(a)
    add[kSecValueData as String] = data
    add[kSecAttrAccessControl as String] = access
    let st = SecItemAdd(add as CFDictionary, nil)
    data.resetBytes(in: 0..<data.count)
    if st == errSecSuccess { exit(Exit.ok) }
    die(st == errSecMissingEntitlement ? "missing_entitlement" : "failed", Exit.failure)
}

guard let args = parse(Array(CommandLine.arguments.dropFirst())) else { die("usage", Exit.usage) }
switch args.command {
case "read": readItem(args)
case "write": writeItem(args)
case "check": checkItem(args)
case "selfcheck": selfCheck(args)
default: deleteItem(args)
}
