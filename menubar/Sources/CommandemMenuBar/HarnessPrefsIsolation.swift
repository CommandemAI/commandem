import Darwin
import Foundation

/// HarnessPrefsIsolation: a harness run (off-screen snapshot, live snapshot,
/// soak) must be UNABLE to change the owner's real preferences, even when the
/// process is SIGKILLed mid-run.
///
/// Trigger (2026-11-12): `make snapshots` runs killed by the 300s hang limit
/// never ran Snapshot.swift's `defer` restore, leaving the owner's chat style
/// at vsCode preset + Green. The debug binary shares the real
/// `CommandemMenuBar` defaults domain.
///
/// Mechanism: a bundle-less executable's `UserDefaults.standard` domain is
/// derived from the process's executable NAME (measured: a symlink named
/// differently gets its own domain; `exec -a` does not). So before anything
/// reads a preference, a harness launch re-execs itself through a sibling
/// symlink `<exe>-harness`. Every `@AppStorage`, `UserDefaults.standard` and
/// `defaults` access in the process then lands in the throwaway
/// `<exe>-harness` domain, with no per-site plumbing, and a kill can leave
/// nothing behind in the real domain because it was never opened. The
/// harness domain is wiped at each start so runs are deterministic.
/// Fail-closed: if the re-exec cannot be arranged the process exits 78.
enum HarnessPrefsIsolation {
    static let suffix = "-harness"
    static let markerEnv = "COMMANDEM_HARNESS_PREFS_ISOLATED"
    static let harnessMarkers = [
        "COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT",
        "COMMANDEM_LIVE_SNAPSHOT", "POLARIS_LIVE_SNAPSHOT",
        "COMMANDEM_SOAK", "POLARIS_SOAK",
    ]

    enum Decision: Equatable {
        case proceed          // not a harness run, or already isolated
        case reexec           // harness run still on the real domain
    }

    /// Pure decision seam (unit-tested).
    static func decide(environment env: [String: String], processName: String) -> Decision {
        guard harnessMarkers.contains(where: { env[$0] != nil }) else { return .proceed }
        return processName.hasSuffix(suffix) ? .proceed : .reexec
    }

    /// Name of the harness executable for a given real executable path.
    static func harnessPath(forExecutable path: String) -> String { path + suffix }

    /// True when this process's standard domain is known not to be the
    /// owner's: an isolated harness process or an XCTest host.
    static var isIsolated: Bool {
        let env = ProcessInfo.processInfo.environment
        if env["XCTestConfigurationFilePath"] != nil || env["XCTestBundlePath"] != nil { return true }
        return ProcessInfo.processInfo.processName.hasSuffix(suffix)
    }

    /// Call first in main(), before any preference read. Re-execs (never
    /// returns) when a harness run is still on the real domain.
    static func enforceAtLaunch() {
        let env = ProcessInfo.processInfo.environment
        let name = ProcessInfo.processInfo.processName
        switch decide(environment: env, processName: name) {
        case .proceed:
            if harnessMarkers.contains(where: { env[$0] != nil }), name.hasSuffix(suffix) {
                // Throwaway domain: start every run from empty.
                UserDefaults.standard.removePersistentDomain(forName: name)
            }
        case .reexec:
            guard let exe = realExecutablePath() else { refuse("cannot resolve executable path") }
            let link = harnessPath(forExecutable: exe)
            let tmp = link + ".\(getpid()).tmp"
            unlink(tmp)
            guard symlink(exe, tmp) == 0, rename(tmp, link) == 0 else {
                unlink(tmp)
                refuse("cannot create \(link)")
            }
            var args: [UnsafeMutablePointer<CChar>?] = [strdup(link)]
            for a in CommandLine.arguments.dropFirst() { args.append(strdup(a)) }
            args.append(nil)
            execv(link, args)
            refuse("execv failed (errno \(errno))")
        }
    }

    private static func realExecutablePath() -> String? {
        var size: UInt32 = 0
        _ = _NSGetExecutablePath(nil, &size)
        var buf = [CChar](repeating: 0, count: Int(size))
        guard _NSGetExecutablePath(&buf, &size) == 0 else { return nil }
        return URL(fileURLWithPath: String(cString: buf)).standardizedFileURL.path
    }

    private static func refuse(_ why: String) -> Never {
        FileHandle.standardError.write(Data(
            "commandem: harness refused: \(why). A harness run must not touch the real preferences domain.\n".utf8))
        exit(78)
    }
}

/// The ONE store harness code (Snapshot.swift, LiveSnapshot*.swift,
/// LiveSoak.swift, SeededDemo*.swift) may write preferences through. It is
/// `UserDefaults.standard`, but only handed out when the process is known to
/// be isolated (see HarnessPrefsIsolation); otherwise it fails closed rather
/// than writing the owner's domain.
enum HarnessPrefs {
    static var store: UserDefaults {
        if let active = TestPrefsOverride.active { return active }
        guard HarnessPrefsIsolation.isIsolated else {
            fatalError("harness preference write attempted on the real defaults domain")
        }
        return .standard
    }
}
