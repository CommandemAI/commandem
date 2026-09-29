import AppKit
import Foundation

/// Release-attributed, content-free evidence for the app lifecycle boundaries
/// the product can directly observe. RenderWatch and SwitchProbe remain the
/// detailed incident instruments; this records only cohort-level outcomes and
/// elapsed time, never samples every frame or copies their freeze logs.
enum AppResponsivenessEvidence {
    struct Release: Equatable {
        var version: String
        var build: String
        var revision: String

        static var current: Release {
            let info = Bundle.main.infoDictionary ?? [:]
            return Release(
                version: token(info["CFBundleShortVersionString"] as? String, fallback: "0.0.0"),
                build: token(info["CFBundleVersion"] as? String, fallback: "0"),
                revision: token(info["CommandemGitCommit"] as? String, fallback: "unknown"))
        }

        private static func token(_ value: String?, fallback: String) -> String {
            let raw = value?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if raw.isEmpty { return fallback }
            return raw.components(separatedBy: .whitespacesAndNewlines).joined(separator: "_")
        }
    }

    struct LaunchMarker: Codable, Equatable {
        var launchID: String
        var appVersion: String
        var appBuild: String
        var appRevision: String
        var startedAt: String
        var gracefulTermination: Bool

        enum CodingKeys: String, CodingKey {
            case launchID = "launch_id"
            case appVersion = "app_version"
            case appBuild = "app_build"
            case appRevision = "app_revision"
            case startedAt = "started_at"
            case gracefulTermination = "graceful_termination"
        }
    }

    private struct Pending {
        var id: String
        var started: TimeInterval
        var surface: String
    }

    private static let lock = NSLock()
    private static let resourceQueue = DispatchQueue(
        label: "commandem.app-responsiveness", qos: .utility)
    private static var launchID = ""
    private static var launchStarted: TimeInterval = 0
    private static var started = false
    private static var firstUsableRecorded = false
    private static var projectSwitches: [String: Pending] = [:]
    private static var paneLoads: [String: Pending] = [:]
    private static var memoryEpisode: Pending?
    private static var thermalEpisode: Pending?
    private static var memorySource: DispatchSourceMemoryPressure?
    private static var thermalObserver: NSObjectProtocol?
    private static var privacyObserver: NSObjectProtocol?

    static var markerURL: URL {
        ThemeStore.supportDir.appendingPathComponent("app_lifecycle_state.json")
    }

    static func start() {
        guard InstanceGuard.isPrimary, shouldOperate else { return }
        let privacy = PrivacyModePrefs.effective()
        guard !privacy.usesEphemeralRetention else { return }

        let previous = loadMarker()
        let release = Release.current
        let id = "app-" + UUID().uuidString.lowercased()
        let uptime = ProcessInfo.processInfo.systemUptime
        lock.lock()
        launchID = id
        launchStarted = uptime
        started = true
        firstUsableRecorded = false
        lock.unlock()

        saveMarker(LaunchMarker(
            launchID: id, appVersion: release.version, appBuild: release.build,
            appRevision: release.revision, startedAt: stamp(Date()),
            gracefulTermination: false))
        append(row(id: id, stage: "launched", source: "process", surface: "app",
                   outcome: "started", release: release, privacy: privacy))

        if let previous, !previous.gracefulTermination {
            let affectedRelease = Release(version: previous.appVersion,
                                          build: previous.appBuild,
                                          revision: previous.appRevision)
            append(row(id: id, stage: "recovered", source: "launch_marker", surface: "app",
                       outcome: "abnormal_previous", parentID: previous.launchID,
                       release: affectedRelease, privacy: privacy))
        }
        startResourceMonitoring()
    }

    static func didFinishLaunching() {
        guard let launch = launchSnapshot() else { return }
        let privacy = PrivacyModePrefs.effective()
        append(row(id: launch.id, stage: "launch_ready", source: "process", surface: "app",
                   outcome: "ready", elapsedMS: elapsedMS(since: launch.started),
                   release: .current, privacy: privacy))
    }

    /// Starts at the existing project-selection seam. The project name is an
    /// in-memory correlation key only and never enters the journal.
    static func beginProjectSwitch(project: String, paneKey: String) {
        guard isStarted else { return }
        let privacy = PrivacyModePrefs.effective(project: project)
        guard !privacy.usesEphemeralRetention else { return }
        let pending = Pending(id: newID("switch"),
                              started: ProcessInfo.processInfo.systemUptime,
                              surface: "app")
        lock.lock()
        projectSwitches[paneKey] = pending
        lock.unlock()
        append(row(id: pending.id, stage: "project_switch_started",
                   source: "project_switch", surface: "app", outcome: "started",
                   release: .current, privacy: privacy))
    }

    /// Starts when ProjectViewState mints or changes the pane's canonical tab.
    static func beginPaneLoad(project: String, paneKey: String, pane: String) {
        guard isStarted else { return }
        let privacy = PrivacyModePrefs.effective(project: project, paneKey: paneKey)
        guard !privacy.usesEphemeralRetention else { return }
        let pending = Pending(id: newID("pane"),
                              started: ProcessInfo.processInfo.systemUptime,
                              surface: paneSurface(pane))
        lock.lock()
        paneLoads[paneKey] = pending
        lock.unlock()
        append(row(id: pending.id, stage: "pane_load_started", source: "pane_load",
                   surface: pending.surface, outcome: "started",
                   release: .current, privacy: privacy))
    }

    /// Called from the existing detail-root body marker. Completion is deferred
    /// one main-queue turn so layout/draw work in this transaction is included.
    static func markPaneBody(project: String, paneKey: String, pane: String) {
        let observedPrivacy = PrivacyModePrefs.effective(project: project, paneKey: paneKey)
        guard !observedPrivacy.usesEphemeralRetention else {
            lock.lock()
            projectSwitches.removeValue(forKey: paneKey)
            paneLoads.removeValue(forKey: paneKey)
            lock.unlock()
            return
        }
        let surface = paneSurface(pane)
        lock.lock()
        let projectSwitch = projectSwitches.removeValue(forKey: paneKey)
        let paneLoad = paneLoads[paneKey]?.surface == surface
            ? paneLoads.removeValue(forKey: paneKey) : nil
        let shouldMarkFirst = started && !firstUsableRecorded
        if shouldMarkFirst { firstUsableRecorded = true }
        let launch = (launchID, launchStarted)
        lock.unlock()
        guard projectSwitch != nil || paneLoad != nil || shouldMarkFirst else { return }

        DispatchQueue.main.async {
            let privacy = PrivacyModePrefs.effective(project: project, paneKey: paneKey)
            guard !privacy.usesEphemeralRetention else { return }
            let release = Release.current
            if let projectSwitch {
                append(row(id: projectSwitch.id, stage: "pane_ready",
                           source: "project_switch", surface: surface, outcome: "ready",
                           elapsedMS: elapsedMS(since: projectSwitch.started),
                           release: release, privacy: privacy))
            }
            if let paneLoad {
                append(row(id: paneLoad.id, stage: "pane_ready", source: "pane_load",
                           surface: surface, outcome: "ready",
                           elapsedMS: elapsedMS(since: paneLoad.started),
                           release: release, privacy: privacy))
            }
            if shouldMarkFirst {
                append(row(id: launch.0, stage: "first_usable", source: "process",
                           surface: surface, outcome: "ready",
                           elapsedMS: elapsedMS(since: launch.1),
                           release: release, privacy: privacy))
            }
        }
    }

    static func terminationRequested() {
        guard let launch = launchSnapshot() else { return }
        let privacy = PrivacyModePrefs.effective()
        append(row(id: launch.id, stage: "termination_requested", source: "process",
                   surface: "app", outcome: "started",
                   elapsedMS: elapsedMS(since: launch.started),
                   release: .current, privacy: privacy))
    }

    static func willTerminate() {
        guard let launch = launchSnapshot() else { return }
        let privacy = PrivacyModePrefs.effective()
        let release = Release.current
        if !privacy.usesEphemeralRetention {
            saveMarker(LaunchMarker(
                launchID: launch.id, appVersion: release.version, appBuild: release.build,
                appRevision: release.revision, startedAt: stamp(Date()),
                gracefulTermination: true))
        }
        append(row(id: launch.id, stage: "terminated", source: "process", surface: "app",
                   outcome: "graceful", elapsedMS: elapsedMS(since: launch.started),
                   release: release, privacy: privacy))
        InteractionEventJournal.flushForTermination()
    }

    static func row(id: String, stage: String, source: String, surface: String,
                    outcome: String, elapsedMS: Int64? = nil, parentID: String? = nil,
                    release: Release, privacy: PrivacyMode = .standard)
        -> InteractionEventRecord {
        InteractionEventRecord(
            eventID: id, family: "app", stage: stage, outcome: outcome,
            elapsedMS: elapsedMS, parentEventID: parentID, surface: surface,
            source: source, privacyMode: privacy.rawValue,
            appVersion: release.version, appBuild: release.build,
            appRevision: release.revision)
    }

    private static var shouldOperate: Bool {
        if NSClassFromString("XCTestCase") != nil { return false }
        let env = ProcessInfo.processInfo
        return env.commandemEnv("SNAPSHOT") == nil
            && env.commandemEnv("LIVE_SNAPSHOT") == nil
            && env.commandemEnv("SOAK") == nil
    }

    private static var isStarted: Bool {
        lock.lock(); defer { lock.unlock() }
        return started
    }

    private static func launchSnapshot() -> (id: String, started: TimeInterval)? {
        lock.lock(); defer { lock.unlock() }
        guard started, !launchID.isEmpty else { return nil }
        return (launchID, launchStarted)
    }

    private static func startResourceMonitoring() {
        guard memorySource == nil else { return }
        let source = DispatchSource.makeMemoryPressureSource(
            eventMask: [.normal, .warning, .critical], queue: resourceQueue)
        source.setEventHandler { handleMemoryPressure(source.data) }
        source.resume()
        memorySource = source
        thermalObserver = NotificationCenter.default.addObserver(
            forName: ProcessInfo.thermalStateDidChangeNotification,
            object: ProcessInfo.processInfo, queue: nil) { _ in
                handleThermalPressure(ProcessInfo.processInfo.thermalState)
            }
        handleThermalPressure(ProcessInfo.processInfo.thermalState)
        privacyObserver = NotificationCenter.default.addObserver(
            forName: .commandemPrivacyModeChanged, object: nil, queue: nil) { _ in
                guard PrivacyModePrefs.effective().usesEphemeralRetention else { return }
                lock.lock()
                started = false
                projectSwitches.removeAll()
                paneLoads.removeAll()
                memoryEpisode = nil
                thermalEpisode = nil
                lock.unlock()
                try? FileManager.default.removeItem(at: markerURL)
            }
    }

    private static func handleMemoryPressure(_ event: DispatchSource.MemoryPressureEvent) {
        if event.contains(.critical) {
            beginPressure(kind: "memory_pressure", outcome: "critical")
        } else if event.contains(.warning) {
            beginPressure(kind: "memory_pressure", outcome: "warning")
        } else if event.contains(.normal) {
            recoverPressure(kind: "memory_pressure", outcome: "recovered")
        }
    }

    private static func handleThermalPressure(_ state: ProcessInfo.ThermalState) {
        switch state {
        case .serious:
            beginPressure(kind: "thermal_pressure", outcome: "serious")
        case .critical:
            beginPressure(kind: "thermal_pressure", outcome: "critical")
        case .nominal, .fair:
            recoverPressure(kind: "thermal_pressure", outcome: "nominal")
        @unknown default:
            break
        }
    }

    private static func beginPressure(kind: String, outcome: String) {
        guard isStarted else { return }
        let privacy = PrivacyModePrefs.effective()
        guard !privacy.usesEphemeralRetention else { return }
        let pending = Pending(id: newID("pressure"),
                              started: ProcessInfo.processInfo.systemUptime,
                              surface: "app")
        lock.lock()
        if kind == "memory_pressure" {
            guard memoryEpisode == nil else { lock.unlock(); return }
            memoryEpisode = pending
        } else {
            guard thermalEpisode == nil else { lock.unlock(); return }
            thermalEpisode = pending
        }
        lock.unlock()
        append(row(id: pending.id, stage: "pressure_started", source: kind,
                   surface: "app", outcome: outcome, release: .current, privacy: privacy))
    }

    private static func recoverPressure(kind: String, outcome: String) {
        lock.lock()
        let pending: Pending?
        if kind == "memory_pressure" {
            pending = memoryEpisode
            memoryEpisode = nil
        } else {
            pending = thermalEpisode
            thermalEpisode = nil
        }
        lock.unlock()
        guard let pending else { return }
        let privacy = PrivacyModePrefs.effective()
        append(row(id: pending.id, stage: "pressure_recovered", source: kind,
                   surface: "app", outcome: outcome,
                   elapsedMS: elapsedMS(since: pending.started),
                   release: .current, privacy: privacy))
    }

    private static func append(_ event: InteractionEventRecord) {
        let privacy = PrivacyMode(rawValue: event.privacy_mode ?? "") ?? .standard
        InteractionEventJournal.append(event, incognito: privacy.usesEphemeralRetention)
    }

    private static func loadMarker() -> LaunchMarker? {
        guard let data = try? Data(contentsOf: markerURL) else { return nil }
        return try? JSONDecoder().decode(LaunchMarker.self, from: data)
    }

    private static func saveMarker(_ marker: LaunchMarker) {
        let fm = FileManager.default
        try? fm.createDirectory(at: markerURL.deletingLastPathComponent(),
                                withIntermediateDirectories: true)
        guard let data = try? JSONEncoder().encode(marker) else { return }
        try? data.write(to: markerURL, options: .atomic)
        try? fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: markerURL.path)
    }

    private static func newID(_ prefix: String) -> String {
        prefix + "-" + UUID().uuidString.lowercased()
    }

    private static func paneSurface(_ pane: String) -> String {
        let candidate = pane.lowercased()
        let allowed = Set(["chat", "files", "search", "log", "activity", "history",
                           "graph", "diff", "shell", "config", "stats", "actions",
                           "roadmap", "board", "notes", "links"])
        return allowed.contains(candidate) ? candidate : "chat"
    }

    private static func elapsedMS(since start: TimeInterval) -> Int64 {
        max(0, Int64(((ProcessInfo.processInfo.systemUptime - start) * 1_000).rounded()))
    }

    private static func stamp(_ date: Date) -> String {
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return formatter.string(from: date)
    }
}
