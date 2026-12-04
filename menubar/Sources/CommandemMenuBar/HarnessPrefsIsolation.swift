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
/// reads a preference, a harness launch re-execs itself through an external
/// per-run private symlink named `<exe>-harness`. The app/seed tree is never
/// changed. Every `@AppStorage`, `UserDefaults.standard` and
/// `defaults` access in the process then lands in the throwaway
/// `<exe>-harness` domain, with no per-site plumbing, and a kill can leave
/// nothing behind in the real domain because it was never opened. The
/// harness domain is wiped at each start so runs are deterministic. Normal
/// exit removes only this process's owned alias. SIGKILL/fatal signals can
/// leave its private external directory behind; they cannot run atexit.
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

    static let supportOverrideKeys = ["COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR", "COMMANDEM_HOME", "POLARIS_HOME"]

    /// A harness run must not read or write the owner's real support
    /// directory (saved theme, drafts, sessions). When the caller supplied no
    /// override, returns the variables that point the rendered app at a fresh
    /// private directory; nil when the run is not a harness run or the caller
    /// already chose a directory (the verify-* scripts do).
    static func supportEnvironment(environment env: [String: String],
                                   makeSupportDirectory: () throws -> String) rethrows -> [String: String]? {
        guard harnessMarkers.contains(where: { env[$0] != nil }) else { return nil }
        if supportOverrideKeys.contains(where: {
            !(env[$0] ?? "").trimmingCharacters(in: .whitespaces).isEmpty
        }) { return nil }
        let directory = try makeSupportDirectory()
        return ["COMMANDEM_SUPPORT_DIR": directory, "COMMANDEM_HOME": directory]
    }

    static let supportDirectoryPrefix = "commandem-harness-support-"
    private static var supportDirectoryAtExit: String?

    /// A fresh 0700 directory beside the alias, owned by this harness run.
    static func makeSupportDirectory() throws -> String {
        let parent = try systemTemporaryDirectory()
        var template = Array((parent + "/" + supportDirectoryPrefix + "XXXXXX").utf8CString)
        guard mkdtemp(&template) != nil else { throw POSIXError(.init(rawValue: errno) ?? .EIO) }
        let directory = String(cString: template)
        guard chmod(directory, 0o700) == 0 else {
            _ = rmdir(directory)
            throw POSIXError(.init(rawValue: errno) ?? .EIO)
        }
        return directory
    }

    /// Removes only a directory this harness created: our prefix under the
    /// system temp parent, a real directory (not a link) owned by this user.
    @discardableResult
    static func removeOwnedSupportDirectory(_ path: String) -> Bool {
        guard let parent = try? systemTemporaryDirectory() else { return false }
        let url = URL(fileURLWithPath: path)
        guard url.deletingLastPathComponent().path == parent,
              url.lastPathComponent.hasPrefix(supportDirectoryPrefix) else { return false }
        var info = stat()
        guard lstat(path, &info) == 0, info.st_uid == getuid(),
              info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR), info.st_mode & 0o777 == 0o700 else { return false }
        return (try? FileManager.default.removeItem(atPath: path)) != nil
    }

    /// Keep the existing executable-name preference-domain semantics.
    static func harnessName(forExecutable path: String) -> String {
        URL(fileURLWithPath: path).lastPathComponent + suffix
    }

    struct Alias {
        let path: String
        let directory: String
        let target: String
        let directoryDevice: dev_t
        let directoryInode: ino_t
    }
    private static let directoryPrefix = "commandem-harness-"
    private static var aliasAtExit: Alias?
    private static var cachedApplicationBundle: Bundle?

    /// External re-exec intentionally changes Foundation's main bundle. Read
    /// original app metadata/resources explicitly, after the alias preference
    /// domain has initialized. Never infer the app from an environment path.
    static var applicationBundle: Bundle { cachedApplicationBundle ?? .main }

    private static func resolveApplicationBundleAfterDefaultsInitialization() {
        guard let alias = aliasAtExit else { return }
        guard let executable = realExecutablePath(), let pointer = realpath(executable, nil) else {
            refuse("original harness executable cannot be resolved")
        }
        let running = String(cString: pointer); free(pointer)
        guard running == alias.target else { refuse("original harness executable identity changed") }
        let target = URL(fileURLWithPath: alias.target)
        let macOS = target.deletingLastPathComponent()
        let contents = macOS.deletingLastPathComponent()
        let application = contents.deletingLastPathComponent()
        guard macOS.lastPathComponent == "MacOS", contents.lastPathComponent == "Contents",
              application.pathExtension == "app" else { return }
        // A boxed executable must retain its actual app identity. Falling back
        // to the alias's nil identity could bypass fixture admission.
        guard let bundle = Bundle(url: application), let info = bundle.infoDictionary,
              let identifier = info["CFBundleIdentifier"] as? String, !identifier.isEmpty,
              bundle.bundleIdentifier == identifier else {
            refuse("boxed harness application metadata has no valid bundle identifier")
        }
        guard let bundleExecutable = bundle.executableURL,
              let resolved = realpath(bundleExecutable.path, nil) else {
            refuse("boxed harness application executable cannot be resolved")
        }
        defer { free(resolved) }
        guard String(cString: resolved) == running else {
            refuse("boxed harness application executable does not match the running executable")
        }
        cachedApplicationBundle = bundle
    }

    /// Independently reported OS temp, never TMPDIR/Foundation's redirected
    /// fixture directory: the entire seed tree rejects symlinks by design.
    static func systemTemporaryDirectory() throws -> String {
        let key = Int32(_CS_DARWIN_USER_TEMP_DIR)
        let count = confstr(key, nil, 0)
        guard count > 1, count <= 4096 else { throw POSIXError(.ENOENT) }
        var bytes = [CChar](repeating: 0, count: count)
        guard confstr(key, &bytes, count) == count,
              let pointer = realpath(String(cString: bytes), nil) else { throw POSIXError(.ENOENT) }
        defer { free(pointer) }
        return String(cString: pointer)
    }

    static func createAlias(forExecutable executable: String) throws -> Alias {
        guard let pointer = realpath(executable, nil) else { throw POSIXError(.ENOENT) }
        let target = String(cString: pointer); free(pointer)
        let parent = try systemTemporaryDirectory()
        var template = Array((parent + "/" + directoryPrefix + "XXXXXX").utf8CString)
        guard mkdtemp(&template) != nil else { throw POSIXError(.init(rawValue: errno) ?? .EIO) }
        let directory = String(cString: template)
        let path = directory + "/" + harnessName(forExecutable: target)
        var info = stat()
        guard chmod(directory, 0o700) == 0, lstat(directory, &info) == 0,
              info.st_uid == getuid(), info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
              info.st_mode & 0o777 == 0o700, symlink(target, path) == 0 else {
            _ = rmdir(directory)
            throw POSIXError(.init(rawValue: errno) ?? .EIO)
        }
        return Alias(path: path, directory: directory, target: target,
                     directoryDevice: info.st_dev, directoryInode: info.st_ino)
    }

    /// Reconstruct only our private alias after exec, without an inherited
    /// environment key that would weaken the seeded environment allowlist.
    static func ownedAlias(at path: String, executable target: String) -> Alias? {
        guard path.hasPrefix("/"), let parent = try? systemTemporaryDirectory() else { return nil }
        let url = URL(fileURLWithPath: path)
        let directory = url.deletingLastPathComponent()
        guard directory.deletingLastPathComponent().path == parent,
              directory.lastPathComponent.hasPrefix(directoryPrefix),
              url.lastPathComponent == harnessName(forExecutable: target) else { return nil }
        var info = stat(), link = stat()
        guard lstat(directory.path, &info) == 0, info.st_uid == getuid(),
              info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR), info.st_mode & 0o777 == 0o700,
              lstat(path, &link) == 0, link.st_uid == getuid(),
              link.st_mode & mode_t(S_IFMT) == mode_t(S_IFLNK),
              (try? FileManager.default.destinationOfSymbolicLink(atPath: path)) == target else { return nil }
        return Alias(path: path, directory: directory.path, target: target,
                     directoryDevice: info.st_dev, directoryInode: info.st_ino)
    }

    @discardableResult
    static func removeAlias(_ alias: Alias) -> Bool {
        // No recursive deletion. A replaced directory or changed link is
        // outside this ownership record and must be left alone.
        var info = stat()
        guard lstat(alias.directory, &info) == 0, info.st_uid == getuid(),
              info.st_dev == alias.directoryDevice, info.st_ino == alias.directoryInode,
              info.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR), info.st_mode & 0o777 == 0o700,
              (try? FileManager.default.destinationOfSymbolicLink(atPath: alias.path)) == alias.target else { return false }
        return unlink(alias.path) == 0 && rmdir(alias.directory) == 0
    }

    private static func registerExitCleanup(_ alias: Alias) {
        aliasAtExit = alias
        atexit {
            if let dir = HarnessPrefsIsolation.supportDirectoryAtExit {
                HarnessPrefsIsolation.removeOwnedSupportDirectory(dir)
            }
            if let alias = HarnessPrefsIsolation.aliasAtExit,
               !HarnessPrefsIsolation.removeAlias(alias) {
                FileHandle.standardError.write(Data("commandem: owned harness alias cleanup incomplete\n".utf8))
            }
        }
    }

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
            if name.hasSuffix(suffix) {
                guard harnessMarkers.contains(where: { env[$0] != nil }) else {
                    refuse("reserved harness executable requires an explicit harness request")
                }
                guard let executable = realExecutablePath(),
                      let pointer = realpath(executable, nil) else { refuse("cannot resolve harness executable") }
                let target = String(cString: pointer); free(pointer)
                guard let alias = ownedAlias(at: CommandLine.arguments[0], executable: target) else {
                    refuse("harness alias is not an owned external per-run path")
                }
                registerExitCleanup(alias)
                startOrphanWatch()
                if let dir = env["COMMANDEM_SUPPORT_DIR"], dir.contains(supportDirectoryPrefix) {
                    supportDirectoryAtExit = dir
                }
                // Throwaway domain: start every run from empty.
                // Exception: `make your-day` relaunches the app inside one run and
                // needs the interrupted/approval marks to survive; its driver
                // wipes at run start and end instead.
                // Same exception for the Mac interaction probe's second launch, which
                // proves a Settings choice survives a relaunch (phase 1 wipes, phase 2 keeps).
                let keepPrefs = env["COMMANDEM_HARNESS_KEEP_PREFS"] == "1"
                    && (env["COMMANDEM_YOUR_DAY"] == "1" || env["COMMANDEM_INTERACTION_ONLY"] == "1")
                if !keepPrefs {
                    UserDefaults.standard.removePersistentDomain(forName: name)
                }
                // Resolve once only after standard preferences bind to the
                // alias domain. UI metadata reads below remain cache-only.
                resolveApplicationBundleAfterDefaultsInitialization()
            }
        case .reexec:
            guard let exe = realExecutablePath() else { refuse("cannot resolve executable path") }
            let alias: Alias
            do { alias = try createAlias(forExecutable: exe) }
            catch { refuse("cannot create external harness alias (\(error))") }
            // The render must not read the owner's real support directory
            // (saved theme, drafts, sessions): hand it a fresh private one
            // unless the caller already chose a directory.
            do {
                if let vars = try supportEnvironment(environment: env, makeSupportDirectory: makeSupportDirectory) {
                    for (key, value) in vars { setenv(key, value, 1) }
                }
            } catch {
                _ = removeAlias(alias)
                refuse("cannot create a private support directory (\(error))")
            }
            var args: [UnsafeMutablePointer<CChar>?] = [strdup(alias.path)]
            for a in CommandLine.arguments.dropFirst() { args.append(strdup(a)) }
            args.append(nil)
            execv(alias.path, args)
            let failure = errno
            _ = removeAlias(alias)
            refuse("execv failed (errno \(failure))")
        }
    }

    /// Owner report 2026-11-19: ten harness apps sat in the Dock, the oldest
    /// four hours old. A harness quits only when its test reaches teardown, so
    /// a killed, timed-out or crashed test run left its app behind. A harness
    /// started by a test process now quits once that process is gone (the app
    /// is reparented). One started by launchd or `open` has no owner to track.
    static func isOrphaned(initialParent: pid_t, currentParent: pid_t) -> Bool {
        initialParent > 1 && currentParent != initialParent
    }

    nonisolated(unsafe) private static var orphanWatch: DispatchSourceTimer?

    static func startOrphanWatch(interval: TimeInterval = 2) {
        let initial = getppid()
        guard initial > 1, orphanWatch == nil else { return }
        let timer = DispatchSource.makeTimerSource(queue: .global(qos: .utility))
        timer.schedule(deadline: .now() + interval, repeating: interval)
        timer.setEventHandler {
            guard isOrphaned(initialParent: initial, currentParent: getppid()) else { return }
            timer.cancel()
            FileHandle.standardError.write(Data("harness: parent \(initial) is gone; quitting\n".utf8))
            // Quit on the main thread so exit cleanup runs in order; a hung
            // main thread still ends within five seconds.
            DispatchQueue.main.async { exit(0) }
            DispatchQueue.global().asyncAfter(deadline: .now() + 5) { exit(0) }
        }
        orphanWatch = timer
        timer.resume()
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
