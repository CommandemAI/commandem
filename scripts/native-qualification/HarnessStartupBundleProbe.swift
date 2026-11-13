import Darwin
import Foundation

// Compile with the exact product HarnessPrefsIsolation.swift, not a copy.
// This stub supplies only that file's unused XCTest preference override seam.
enum TestPrefsOverride { static var active: UserDefaults? { nil } }

@main enum HarnessStartupBundleProbe {
    static func main() throws {
        HarnessPrefsIsolation.enforceAtLaunch()
        let environment = ProcessInfo.processInfo.environment
        guard let raw = environment["HARNESS_STARTUP_PROBE_OUTPUT"], raw.hasPrefix("/"),
              let token = environment["HARNESS_STARTUP_PROBE_TOKEN"], !token.isEmpty else {
            exit(78)
        }
        let bundle = Bundle.main
        let sentinel = bundle.url(forResource: "HarnessStartupSentinel", withExtension: "txt")
        let application = HarnessPrefsIsolation.applicationBundle
        let applicationSentinel = application.url(forResource: "HarnessStartupSentinel", withExtension: "txt")
        let isolated = ProcessInfo.processInfo.processName.hasSuffix(HarnessPrefsIsolation.suffix)
        var synchronized = false
        // Only admitted harness runs write. The normal sibling is the pure
        // Bundle/resource opposite and does not touch its real defaults domain.
        if isolated {
            HarnessPrefs.store.set(token, forKey: "harness.startup.sentinel")
            synchronized = HarnessPrefs.store.synchronize()
        }
        let row: [String: Any] = ["pid": getpid(), "process_name": ProcessInfo.processInfo.processName,
            "argv0": CommandLine.arguments.first ?? "", "bundle_path": bundle.bundlePath,
            "bundle_identifier": bundle.bundleIdentifier ?? "missing",
            "resource": sentinel.flatMap { try? String(contentsOf: $0, encoding: .utf8) } ?? "missing",
            "application_bundle_path": application.bundlePath,
            "application_bundle_identifier": application.bundleIdentifier ?? "missing",
            "application_resource": applicationSentinel.flatMap { try? String(contentsOf: $0, encoding: .utf8) } ?? "missing",
            "application_bundle_repeated_lookup_same": application === HarnessPrefsIsolation.applicationBundle,
            "isolated": isolated, "sentinel_write_requested": isolated, "preference_sync": synchronized]
        let path = URL(fileURLWithPath: raw)
        try JSONSerialization.data(withJSONObject: row, options: [.sortedKeys]).write(to: path, options: [.withoutOverwriting])
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
    }
}
