import AppKit
import Foundation

/// Repository-owned, system-framework-only support. Detection is observational;
/// only an explicit relaunch call can terminate or open an application.
public enum CommandemRelaunch {
    public struct Config: Sendable {
        public let interval: TimeInterval
        public let suppressWhenEnvSet: [String]

        public init(interval: TimeInterval = 30, suppressWhenEnvSet: [String] = []) {
            self.interval = interval
            self.suppressWhenEnvSet = suppressWhenEnvSet
        }
    }

    public struct Update: Sendable {
        public let installedAt: Date
        public let launchedAt: Date
    }

    public static func isStale(installed: Date?, launched: Date) -> Bool {
        guard let installed else { return false }
        return installed.timeIntervalSince(launched) > 5
    }

    /// Resolve by path each time, never through a cached Bundle infoDictionary.
    public static func installedBuildDate(bundleURL: URL = Bundle.main.bundleURL) -> Date? {
        let info = bundleURL.appendingPathComponent("Contents/Info.plist")
        guard let data = try? Data(contentsOf: info),
              let plist = try? PropertyListSerialization.propertyList(from: data, format: nil),
              let dictionary = plist as? [String: Any],
              let executable = dictionary["CFBundleExecutable"] as? String,
              validExecutableName(executable),
              let attributes = try? FileManager.default.attributesOfItem(
                atPath: bundleURL.appendingPathComponent("Contents/MacOS")
                    .appendingPathComponent(executable).path),
              attributes[.type] as? FileAttributeType == .typeRegular
        else { return nil }
        return attributes[.modificationDate] as? Date
    }

    static func validExecutableName(_ name: String) -> Bool {
        !name.isEmpty && name != "." && name != ".." &&
            !name.contains("/") && !name.contains("\\") &&
            !name.unicodeScalars.contains { CharacterSet.controlCharacters.contains($0) }
    }

    public static func watch(_ config: Config, onStale: @escaping @MainActor (Update) -> Void) {
        let launched = Date()
        guard shouldWatch(config, environment: ProcessInfo.processInfo.environment) else { return }
        Task { @MainActor in
            WatchCoordinator.start(config, launched: launched, onStale: onStale)
        }
    }

    static func shouldWatch(_ config: Config, environment: [String: String]) -> Bool {
        config.interval.isFinite && config.interval > 0 &&
            !config.suppressWhenEnvSet.contains { environment[$0] != nil }
    }

    /// Spawn first; failure never terminates the caller. The child waits for
    /// termination rather than opening after a guessed sleep interval.
    ///
    /// `notify` fires with "helper spawned" right after the helper process
    /// launches and "terminate requested" right before `terminate()` is
    /// called -- the caller's hook for a durable, self-describing log line
    /// at each step, so a future stuck relaunch is visible in that log
    /// rather than only in a hang sample (the 2026-10-15 incident: the app
    /// sat at `.terminateLater` for 16 minutes with nothing recording that
    /// termination had even been requested).
    @MainActor
    @discardableResult
    public static func relaunch(bundleURL: URL = Bundle.main.bundleURL,
                                notify: (String) -> Void = { _ in }) -> Bool {
        launchThenTerminate(bundleURL: bundleURL, launch: { arguments in
            let helper = Process()
            helper.executableURL = URL(fileURLWithPath: "/bin/sh")
            helper.arguments = arguments
            helper.environment = ["PATH": "/usr/bin:/bin", "LC_ALL": "C"]
            helper.standardInput = FileHandle.nullDevice
            helper.standardOutput = FileHandle.nullDevice
            helper.standardError = FileHandle.nullDevice
            do { try helper.run(); return true } catch { return false }
        }, terminate: { NSApplication.shared.terminate(nil) }, notify: notify)
    }

    @MainActor
    static func launchThenTerminate(bundleURL: URL, launch: ([String]) -> Bool,
                                    terminate: () -> Void,
                                    notify: (String) -> Void = { _ in }) -> Bool {
        guard installedBuildDate(bundleURL: bundleURL) != nil,
              let arguments = helperArguments(parentPID: ProcessInfo.processInfo.processIdentifier,
                                              bundleURL: bundleURL, timeout: 60)
        else { return false }
        guard launch(arguments) else { return false }
        notify("helper spawned")
        notify("terminate requested")
        terminate()
        return true
    }

    /// True when the helper could be built for this bundle (a valid .app path and parent). Checked before any
    /// chat is stopped, so a relaunch that cannot start leaves everything running.
    public static func helperIsPreparable(bundleURL: URL = Bundle.main.bundleURL) -> Bool {
        helperArguments(parentPID: ProcessInfo.processInfo.processIdentifier, bundleURL: bundleURL, timeout: 60) != nil
    }

    // Pure construction seam, internal to this package. The production opener
    // is fixed; tests supply a disposable executable instead of launching apps.
    static func helperArguments(parentPID: Int32, bundleURL: URL, timeout: Int,
                                opener: String = "/usr/bin/open") -> [String]? {
        guard parentPID > 1, (1...120).contains(timeout), bundleURL.isFileURL,
              bundleURL.path.hasPrefix("/"), bundleURL.pathExtension == "app",
              !bundleURL.path.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }),
              opener.hasPrefix("/") else { return nil }
        return ["-c", helperScript, "commandem-relaunch", String(parentPID),
                bundleURL.path, opener, String(timeout)]
    }

    static let helperScript = """
    remaining="$4"
    while /bin/kill -0 "$1" 2>/dev/null; do
        if [ "$remaining" -le 0 ]; then exit 75; fi
        /bin/sleep 1
        remaining=$((remaining - 1))
    done
    exec "$3" "$2"
    """
}

struct WatchState {
    let launched: Date
    private(set) var delivered = false

    mutating func observe(installed: Date?) -> CommandemRelaunch.Update? {
        guard !delivered, CommandemRelaunch.isStale(installed: installed, launched: launched),
              let installed else { return nil }
        delivered = true
        return .init(installedAt: installed, launchedAt: launched)
    }
}

@MainActor
private enum WatchCoordinator {
    private static var started = false
    private static var timer: Timer?
    private static var reading = false

    static func start(_ config: CommandemRelaunch.Config, launched: Date,
                      onStale: @escaping @MainActor (CommandemRelaunch.Update) -> Void) {
        guard !started, config.interval.isFinite, config.interval > 0 else { return }
        started = true
        var state = WatchState(launched: launched)
        timer = Timer.scheduledTimer(withTimeInterval: max(1, config.interval), repeats: true) { _ in
            Task { @MainActor in
                guard !reading else { return }
                reading = true
                defer { reading = false }
                let installed = await Task.detached(priority: .utility) {
                    CommandemRelaunch.installedBuildDate()
                }.value
                if let update = state.observe(installed: installed) {
                    timer?.invalidate()
                    timer = nil
                    onStale(update)
                }
            }
        }
    }
}
