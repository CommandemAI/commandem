import AppKit
import CryptoKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Opt-in source proposal only. Does not enter CommandemApp, AppTestDriver or A1.
@MainActor
final class PlanPrivateCLIWindowTests: XCTestCase {
    private typealias Board = CommandemRoadmapBoard
    private let cliSHA = "8ee26cde8835acffc2032f09ae3a980e4eafd6e3e5d416889792542ddbce64ff"
    private let cliY = "a2f5ea86c5db8affeb393590b985324d5644830a"
    private let partial = "PR reviews omitted from Plan; use commandem inbox to request PR reviews."
    private let project = "private-plan-verification"

    private struct Invalid: Error, CustomStringConvertible {
        let description: String
        init(_ reason: String) { description = "INSTRUMENT_INVALID_PRIVATE_PLAN: " + reason }
    }
    private struct Admission: Decodable {
        let schema: String
        let root: String
        let cases: [CaseSpec]
        let cli_sha256: String
        let expected_cli_y: String
    }
    private struct CaseSpec: Decodable {
        let kind: String
        let root: String
        let case_config_sha256: String
        let launcher_sha256: String
        let expected_ids: [String]
    }
    private struct CaseConfig: Decodable {
        let schema: String
        let kind: String
        let root: String
        let cli: String
        let cli_sha256: String
        let expected_cli_y: String
        let cli_vcs_review: PinnedFile
        let seed_sha256: [String: String]
        let bound_s: Int
    }
    private struct PinnedFile: Decodable {
        let path: String
        let sha256: String
    }
    private struct CLIReview: Decodable {
        let qualified: Bool
        let target: String
        let installed_CLI_sha256: String
        let both_architectures_fullVCS_targetY_modifiedtrue: Bool
    }
    private struct ForwardReceipt: Decodable {
        let role: String
        let `case`: String
        let config_sha256: String
        let cli_sha256: String
        let process_sha256: String
        let stdout_sha256: String
        let stderr_sha256: String
        let qualified: Bool
        let stdout_forwarded: Bool
        let limits: String
    }
    private struct SignalFact: Decodable {
        let pgid: Int
        let signal: String
        let leader_unreaped: Bool
    }
    private struct ProcessFact: Decodable {
        let exit: Int?
        let natural: Bool
        let joined: Bool
        let timed_out: Bool
        let qualified: Bool
        let signals: [SignalFact]
        let errors: [String]
        let process_group_absent_after: Bool?
        let group_query: String
        let elapsed_s: Double
    }
    @MainActor private final class Fixture {
        let installed = XCTestExpectation(description: "owned Plan .task installed finite refresh")
        let finished = XCTestExpectation(description: "owned production refresh returned")
        var refresh: (@MainActor () async -> Void)?
        var task: Task<Void, Never>?
        var publications: [Board.RefreshPublication] = []
        var makeCount = 0
        var runCount = 0
        var host: NSHostingView<AnyView>?
        var window: NSWindow?
        let kind: String
        let expectedIDs: Set<String>
        private(set) var events: [[String: Any]] = []
        private(set) var overflow = false
        private(set) var diagnosticFailure = false
        private(set) var lastPhase = "fixture.created"
        private(set) var cleanupAttempts = 0
        private let phaseHandle: FileHandle
        private var phaseBytes = 0
        init(kind: String, expectedIDs: [String], phaseURL: URL) throws {
            let parent = phaseURL.deletingLastPathComponent()
            guard phaseURL.lastPathComponent == "PHASE_EVENTS.jsonl",
                  let buffer = Darwin.realpath(parent.path, nil) else { throw Invalid("phase parent") }
            defer { free(buffer) }
            var attributes = stat()
            guard String(cString: buffer) == parent.path,
                  Darwin.lstat(parent.path, &attributes) == 0,
                  attributes.st_mode & mode_t(S_IFMT) == mode_t(S_IFDIR),
                  attributes.st_mode & mode_t(0o7777) == mode_t(0o700),
                  attributes.st_uid == geteuid() else { throw Invalid("phase parent identity") }
            let fd = Darwin.open(phaseURL.path, O_WRONLY | O_APPEND | O_CREAT | O_EXCL | O_NOFOLLOW, 0o600)
            guard fd >= 0 else { throw Invalid("fresh private phase records") }
            phaseHandle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
            self.kind = kind; self.expectedIDs = Set(expectedIDs)
        }
        // Test-only, bounded and content-free. Never alters the native/CLI result.
        func mark(_ phase: String, available: Bool? = nil, resultIDs: [String]? = nil,
                  caughtType: String? = nil, failedAt: String? = nil) {
            lastPhase = phase
            guard events.count < 64 else { overflow = true; return }
            let last = publications.last
            let context = last?.contextState ?? "unobserved"
            var row: [String: Any] = ["seq": events.count, "case": kind, "phase": phase,
                "make_count": makeCount, "run_count": runCount,
                "publication_count": publications.count, "loading": last?.loading ?? true,
                "load_error_present": last?.loadError != nil,
                "source_error_count": last?.sourceErrors.count ?? 0,
                "context": ["pending", "available", "unavailable", "unobserved"].contains(context) ? context : "other",
                "current_known_ids": (last?.canonicalIDs ?? []).filter { expectedIDs.contains($0) },
                "unexpected_id_count": (last?.canonicalIDs ?? []).filter { !expectedIDs.contains($0) }.count,
                "cleanup_attempts": cleanupAttempts]
            if let available { row["result_available"] = available }
            if let resultIDs {
                row["result_known_ids"] = resultIDs.filter { expectedIDs.contains($0) }
                row["result_unexpected_id_count"] = resultIDs.filter { !expectedIDs.contains($0) }.count
            }
            if let caughtType { row["caught_type"] = String(caughtType.prefix(160)) }
            if let failedAt { row["failed_at"] = failedAt }
            events.append(row)
            guard let data = try? JSONSerialization.data(withJSONObject: row, options: [.sortedKeys]),
                  data.count <= 4096 else { diagnosticFailure = true; return }
            var line = Data("PRIVATE_PLAN_PHASE ".utf8); line.append(data); line.append(10)
            guard phaseBytes + line.count <= 256 * 1024 else { overflow = true; return }
            phaseBytes += line.count
            do { try phaseHandle.write(contentsOf: line) }
            catch { diagnosticFailure = true }
            do { try FileHandle.standardOutput.write(contentsOf: line) }
            catch { diagnosticFailure = true } // neither diagnostic write may mask the original error
        }
        func failureFacts(failedAt: String, error: Error) -> [String: Any] {
            ["schema": "commandem.private-plan-phase-failure/1", "case": kind,
             "failed_at": failedAt, "caught_type": String(String(reflecting: type(of: error)).prefix(160)),
             "cleanup_attempts_before_catch": cleanupAttempts,
             "overflow": overflow, "diagnostic_failure": diagnosticFailure, "events": events,
             "limits": "Last reached boundaries only; not exception cause, timing or owner-state proof."]
        }
        func finish() async {
            cleanupAttempts += 1; mark("cleanup.begin")
            task?.cancel()
            mark("cleanup.cancelled")
            // Each real child is separately bounded; join before restoring globals.
            mark("cleanup.join.begin")
            if let task { await task.value }
            mark("cleanup.join.returned")
            mark("cleanup.content.clear.begin")
            window?.contentView = nil
            mark("cleanup.content.clear.returned")
            window?.orderOut(nil)
            mark("cleanup.orderout.returned")
            window?.close()
            mark("cleanup.close.returned")
            host = nil; window = nil; task = nil; refresh = nil
            mark("cleanup.released")
        }
    }

    func testPrivateInstalledCLIPlanPublishesSyntheticMissionInOwnedWindow() async throws {
        try await run(kind: "known")
    }

    func testPrivateInstalledCLIEmptyRoadmapClearsOwnedWindow() async throws {
        try await run(kind: "empty")
    }

    private func need(_ condition: Bool, _ reason: String) throws {
        if !condition { throw Invalid(reason) }
    }
    private func digest(_ data: Data) -> String {
        SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
    }
    private func physical(_ path: String, directory: Bool, mode: mode_t) throws -> URL {
        guard let buffer = Darwin.realpath(path, nil) else { throw Invalid("realpath") }
        defer { free(buffer) }
        let canonical = String(cString: buffer)
        var raw = stat(), resolved = stat()
        try need(path == canonical && Darwin.lstat(path, &raw) == 0
                 && Darwin.lstat(canonical, &resolved) == 0, "physical spelling")
        try need(raw.st_dev == resolved.st_dev && raw.st_ino == resolved.st_ino
                 && raw.st_uid == geteuid() && raw.st_mode & 0o7777 == mode, "private identity/mode")
        try need(raw.st_mode & mode_t(S_IFMT) == mode_t(directory ? S_IFDIR : S_IFREG), "private type")
        if !directory { try need(raw.st_nlink == 1, "private file link count") }
        return URL(fileURLWithPath: canonical, isDirectory: directory)
    }
    private func bytes(_ path: URL) throws -> Data {
        _ = try physical(path.path, directory: false, mode: 0o600)
        let size = try path.resourceValues(forKeys: [.fileSizeKey]).fileSize ?? 0
        try need(size <= 8 * 1024 * 1024, "bounded private JSON/raw")
        return try Data(contentsOf: path)
    }
    private func admitCLI(_ config: CaseConfig) throws {
        let path = config.cli
        guard path.hasPrefix("/"), !path.utf8.contains(0),
              let buffer = Darwin.realpath(path, nil) else { throw Invalid("absolute physical CLI") }
        defer { free(buffer) }
        var info = stat()
        try need(String(cString: buffer) == path && Darwin.lstat(path, &info) == 0
                 && info.st_mode & mode_t(S_IFMT) == mode_t(S_IFREG)
                 && Darwin.access(path, X_OK) == 0, "admission-bound physical executable")
        try need(digest(try Data(contentsOf: URL(fileURLWithPath: path))) == cliSHA, "installed Y changed")
        let reviewRaw = try bytes(URL(fileURLWithPath: config.cli_vcs_review.path))
        try need(digest(reviewRaw) == config.cli_vcs_review.sha256, "accepted CLI VCS receipt changed")
        let review = try JSONDecoder().decode(CLIReview.self, from: reviewRaw)
        try need(review.qualified && review.target == cliY && review.installed_CLI_sha256 == cliSHA
                 && review.both_architectures_fullVCS_targetY_modifiedtrue, "accepted hash-to-VCS binding")
    }
    private func object(_ data: Data) throws -> [String: Any] {
        guard let value = try JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            throw Invalid("JSON object")
        }
        return value
    }
    private func rows(_ value: [String: Any], key: String) throws -> [[String: Any]] {
        try need(value.keys.contains(key), "required actual CLI array " + key)
        if value[key] is NSNull { return [] } // real empty Board may encode nil as null
        guard let rows = value[key] as? [[String: Any]] else { throw Invalid("actual CLI array " + key) }
        return rows
    }
    private func identities(_ rows: [[String: Any]]) throws -> [String] {
        try rows.map { row in
            guard let project = row["project"] as? String, let id = row["id"] as? String else {
                throw Invalid("actual stable Mission identity")
            }
            return project + "\t" + id
        }
    }
    private func write(_ value: [String: Any], to path: URL) throws {
        let data = try JSONSerialization.data(withJSONObject: value, options: [.prettyPrinted, .sortedKeys])
        let fd = Darwin.open(path.path, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, 0o600)
        guard fd >= 0 else { throw Invalid("fresh private result file") }
        let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        try handle.write(contentsOf: data)
        try handle.close()
    }

    private func admission(kind: String) throws -> (CaseSpec, CaseConfig, URL) {
        let env = ProcessInfo.processInfo.environment
        guard let path = env["COMMANDEM_PRIVATE_PLAN_WINDOW_ADMISSION"],
              let expected = env["COMMANDEM_PRIVATE_PLAN_WINDOW_ADMISSION_SHA256"] else {
            if env.keys.contains(where: { $0.hasPrefix("COMMANDEM_PRIVATE_PLAN_WINDOW_") }) {
                throw Invalid("incomplete opt-in")
            }
            throw XCTSkip("Requires independently reviewed private Plan-window fixture admission")
        }
        let url = try physical(path, directory: false, mode: 0o600)
        let raw = try bytes(url)
        try need(digest(raw) == expected, "admission hash")
        let value = try JSONDecoder().decode(Admission.self, from: raw)
        try need(value.schema == "commandem.private-plan-window-admission/1"
                 && value.cli_sha256 == cliSHA && value.expected_cli_y == cliY, "admission schema/CLI")
        let root = try physical(value.root, directory: true, mode: 0o700)
        try need(url == root.appendingPathComponent("ADMISSION.json")
                 && value.cases.map(\.kind).sorted() == ["empty", "known"], "admission layout")
        guard let item = value.cases.first(where: { $0.kind == kind }) else { throw Invalid("case absent") }
        let caseRoot = try physical(item.root, directory: true, mode: 0o700)
        try need(caseRoot == root.appendingPathComponent(kind, isDirectory: true), "case location")
        let cfgRaw = try bytes(caseRoot.appendingPathComponent("CASE.json"))
        try need(digest(cfgRaw) == item.case_config_sha256, "case config hash")
        let cfg = try JSONDecoder().decode(CaseConfig.self, from: cfgRaw)
        try need(cfg.schema == "commandem.private-plan-window-case/1" && cfg.kind == kind
                 && cfg.root == caseRoot.path && cfg.bound_s == 15
                 && cfg.cli_sha256 == cliSHA && cfg.expected_cli_y == cliY, "case contract")
        try admitCLI(cfg)
        let launcher = try physical(caseRoot.appendingPathComponent("commandem-fixture").path,
                                    directory: false, mode: 0o700)
        try need(digest(try Data(contentsOf: launcher)) == item.launcher_sha256, "launcher hash")
        try need(Set(cfg.seed_sha256.keys) == ["state/projects/fixture.toml", "project/commandem.toml"], "seed set")
        for (name, expected) in cfg.seed_sha256 {
            try need(digest(try bytes(caseRoot.appendingPathComponent(name))) == expected, "seed bytes")
        }
        let expectedIDs = kind == "known" ? [project + "\tm-01234567"] : []
        try need(item.expected_ids == expectedIDs, "case expected identity")
        let commands = try physical(caseRoot.appendingPathComponent("commands").path, directory: true, mode: 0o700)
        try need(try FileManager.default.contentsOfDirectory(atPath: commands.path).isEmpty, "fresh commands")
        let output = try physical(caseRoot.appendingPathComponent("capture").path, directory: true, mode: 0o700)
        try need(try FileManager.default.contentsOfDirectory(atPath: output.path).isEmpty, "fresh capture")
        return (item, cfg, caseRoot)
    }

    private func receipt(role: String, item: CaseSpec, root: URL) throws -> Data {
        let dir = try physical(root.appendingPathComponent("commands/" + role).path, directory: true, mode: 0o700)
        let raw = try bytes(dir.appendingPathComponent("RESULT.json"))
        let receipt = try JSONDecoder().decode(ForwardReceipt.self, from: raw)
        let processRaw = try bytes(dir.appendingPathComponent("PROCESS.json"))
        let process = try JSONDecoder().decode(ProcessFact.self, from: processRaw)
        let stdout = try bytes(dir.appendingPathComponent("stdout"))
        let stderr = try bytes(dir.appendingPathComponent("stderr"))
        try need(receipt.role == role && receipt.case == item.kind && receipt.qualified && receipt.stdout_forwarded
                 && receipt.cli_sha256 == cliSHA && receipt.config_sha256 == item.case_config_sha256
                 && receipt.process_sha256 == digest(processRaw) && receipt.stdout_sha256 == digest(stdout)
                 && receipt.stderr_sha256 == digest(stderr), "forwarded real CLI receipt")
        try need(process.exit == 0 && process.natural && process.joined && process.qualified
                 && !process.timed_out && process.signals.isEmpty && process.errors.isEmpty
                 && process.process_group_absent_after == true && process.group_query == "ESRCH"
                 && process.elapsed_s >= 0 && process.elapsed_s <= 15, "actual CLI closure")
        return stdout
    }

    private func run(kind: String) async throws {
        let (item, config, root) = try admission(kind: kind)
        try need(TestPrefsOverride.active == nil, "foreign defaults override active")
        let suite = "commandem-private-plan-window-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defaults.set("Table", forKey: "commandem.plan.view")
        defaults.set("all", forKey: "commandem.plan.scope")
        let previous = TestPrefsOverride.active
        let envPaths = ["HOME": "home", "CFFIXED_USER_HOME": "home", "COMMANDEM_HOME": "state",
                        "COMMANDEM_SUPPORT_DIR": "support", "TMPDIR": "tmp", "XDG_CONFIG_HOME": "xdg-config",
                        "XDG_CACHE_HOME": "xdg-cache", "GH_CONFIG_DIR": "gh", "CODEX_HOME": "codex",
                        "CLAUDE_CONFIG_DIR": "claude"]
        let keys = Array(envPaths.keys) + ["POLARIS_HOME", "POLARIS_SUPPORT_DIR"]
        var saved: [String: String?] = [:]
        for key in keys { saved.updateValue(getenv(key).map { String(cString: $0) }, forKey: key) }
        for (key, name) in envPaths {
            let path = root.appendingPathComponent(name, isDirectory: true).path + (key == "TMPDIR" ? "/" : "")
            setenv(key, path, 1)
        }
        unsetenv("POLARIS_HOME"); unsetenv("POLARIS_SUPPORT_DIR")
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
            for (key, value) in saved {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
        }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false,
                                   manifestMirrorSync: { _ in XCTFail("INSTRUMENT_INVALID: manifest synchronization") })
        model.commandemPath = root.appendingPathComponent("commandem-fixture").path
        let f = try Fixture(kind: kind, expectedIDs: item.expected_ids,
                            phaseURL: root.appendingPathComponent("capture/PHASE_EVENTS.jsonl"))
        f.mark("fixture.ready")
        let refreshFixture = Board.RefreshFixture(makePorts: {
            f.makeCount += 1
            f.mark("ports.make")
            let production = Board.RefreshPorts.production
            return Board.RefreshPorts(board: { path in
                f.mark("port.board.begin")
                let result = await production.board(path)
                f.mark("port.board.returned", available: result != nil, resultIDs: result?.missions.map(\.id))
                return result
            }, plan: { path in
                f.mark("port.plan.begin")
                let result = await production.plan(path)
                f.mark("port.plan.returned", available: result != nil, resultIDs: result?.missions.map(\.id))
                return result
            }, tasks: { path, project in
                f.mark("port.tasks.begin")
                let result = await production.tasks(path, project)
                f.mark("port.tasks.returned")
                return result
            }, counts: { path, project in
                f.mark("port.counts.begin")
                let result = await production.counts(path, project)
                f.mark("port.counts.returned", available: result != nil)
                return result
            }, publish: { value in
                f.publications.append(value)
                f.mark("publication")
            })
        }, run: { action in
            f.runCount += 1
            f.refresh = action
            f.mark("fixture.hook.before_fulfill")
            f.installed.fulfill()
            f.mark("fixture.hook.fulfilled")
        }, initialMode: "Table", initialScope: "all")
        // Exact no-contract fixture. This only suppresses an unrelated inspector
        // Gate fetch; Board/Plan/tasks/counts ports all remain actual production.
        let missing = CommandemGate.Entry(path: "", readiness: "missing", contract: nil,
                                          issues: [], written: false)
        let gates = Dictionary(uniqueKeysWithValues: item.expected_ids.map { ($0, missing) })
        let host = NSHostingView(rootView: AnyView(RoadmapBoardView(model: model,
            previewGateEntries: gates, refreshFixture: refreshFixture)
            .defaultAppStorage(defaults).frame(width: 980, height: 620)))
        host.frame = NSRect(x: 0, y: 0, width: 980, height: 620)
        let window = NSWindow(contentRect: NSRect(x: 80, y: 80, width: 980, height: 620),
                              styleMask: [.titled, .closable], backing: .buffered, defer: false)
        window.title = "Private synthetic Plan verification"
        window.isRestorable = false; window.isReleasedWhenClosed = false
        window.contentView = host; f.host = host; f.window = window
        f.mark("mount.before_show")
        window.makeKeyAndOrderFront(nil)
        f.mark("mount.shown")
        do {
            f.mark("install.wait.begin")
            let installed = await XCTWaiter.fulfillment(of: [f.installed], timeout: 2)
            f.mark("install.wait.returned", available: installed == .completed)
            try need(installed == .completed && f.runCount == 1, "real view refresh admission")
            let action = try XCTUnwrap(f.refresh)
            let start = Date()
            f.task = Task {
                f.mark("refresh.begin")
                await action()
                f.mark("refresh.returned")
                f.finished.fulfill()
                f.mark("refresh.fulfilled")
            }
            f.mark("refresh.wait.begin")
            let done = await XCTWaiter.fulfillment(of: [f.finished], timeout: 60)
            f.mark("refresh.wait.returned", available: done == .completed)
            if done != .completed { throw Invalid("refresh deadline; retain child receipts") }
            if let task = f.task { await task.value }
            try need(Date().timeIntervalSince(start) <= 60 && f.makeCount == 1, "single finite refresh")
            f.mark("precheck.roles.begin")
            let expectedRoles = kind == "known" ? ["board", "counts", "plan"] : ["board", "plan"]
            try need(try FileManager.default.contentsOfDirectory(atPath: root.appendingPathComponent("commands").path).sorted()
                     == expectedRoles, "exact actual CLI invocations")
            f.mark("precheck.roles.done")
            let boardRaw = try receipt(role: "board", item: item, root: root)
            let planRaw = try receipt(role: "plan", item: item, root: root)
            let boardJSON = try object(boardRaw), planJSON = try object(planRaw)
            let boardRows = try rows(boardJSON, key: "missions")
            let planRows = try rows(planJSON, key: "missions")
            try need(try identities(boardRows) == item.expected_ids, "actual Board identities")
            try need(try identities(planRows) == item.expected_ids, "actual Plan identities")
            let boardCampaigns = try rows(boardJSON, key: "campaigns")
            let planCampaigns = try rows(planJSON, key: "campaigns")
            try need(boardCampaigns.isEmpty && planCampaigns.isEmpty, "actual zero campaigns")
            if kind == "known" {
                try need(boardRows.first?["title"] as? String == "Synthetic Plan publication witness"
                         && boardRows.first?["status"] as? String == "now"
                         && boardRows.first?["gate_readiness"] as? String == "missing", "actual synthetic card/no-contract")
                _ = try receipt(role: "counts", item: item, root: root)
            }
            let plan = try XCTUnwrap(Board.decodePlanSnapshot(planRaw), "actual production Plan decoder")
            try need(plan.sourceErrors == ["inbox": partial], "current actual Plan partial error contract")
            guard let coverage = planJSON["inbox_coverage"] as? [String: Any] else { throw Invalid("actual coverage missing") }
            try need(coverage["partial"] as? Bool == true && coverage["omitted"] as? [String] == ["prs"], "actual partial coverage")
            f.mark("precheck.raw.done")
            let first = try XCTUnwrap(f.publications.first), last = try XCTUnwrap(f.publications.last)
            try need(f.publications.count >= 2 && first.canonicalIDs == item.expected_ids
                     && first.displayedIDs == item.expected_ids && !first.loading
                     && first.contextState == "pending", "actual board-before-context publication")
            try need(last.canonicalIDs == item.expected_ids && last.displayedIDs == item.expected_ids
                     && last.campaignIDs.isEmpty && !last.loading && last.loadError == nil
                     && last.contextState == "available" && last.sourceErrors == plan.sourceErrors,
                     "actual final mounted identities/errors")
            f.mark("precheck.publications.done")
            host.layoutSubtreeIfNeeded()
            // Publication is the readiness witness; this finite layout allowance
            // makes no latency or pixel-stability equivalence claim.
            try await Task.sleep(for: .milliseconds(100))
            host.layoutSubtreeIfNeeded()
            try need(window.isVisible && window.contentView === host && window.windowNumber > 0,
                     "explicit owned visible window")
            f.mark("capture.begin")
            let capture = try WindowSelfCapture.captureLatest(window: window,
                supportDirectory: root.appendingPathComponent("capture", isDirectory: true))
            f.mark("capture.returned")
            try need(capture.source == .windowServer && capture.opaqueFraction.isFinite
                     && capture.opaqueFraction >= WindowSelfCapture.completenessFloor
                     && WindowSelfCapture.completenessFloor == 0.80, "actual compositor required; fallback INVALID")
            let png = try bytes(capture.url)
            let bitmap = try XCTUnwrap(NSBitmapImageRep(data: png))
            let scale = window.backingScaleFactor
            try need(abs(Double(bitmap.pixelsWide) - Double(window.frame.width * scale)) <= 2
                     && abs(Double(bitmap.pixelsHigh) - Double(window.frame.height * scale)) <= 2,
                     "owned titled-window compositor dimensions")
            for (name, expected) in config.seed_sha256 {
                try need(digest(try bytes(root.appendingPathComponent(name))) == expected, "read-only seed changed")
            }
            let facts: [String: Any] = ["schema": "commandem.private-plan-window-observation/1", "case": kind,
                "mechanical_qualified": true, "visual_acceptance": "PENDING_ROOT_ORIGINAL_IMAGE_REVIEW",
                "expected_ids": item.expected_ids, "actual_ids": last.canonicalIDs,
                "source_errors": last.sourceErrors, "board_raw_sha256": digest(boardRaw),
                "plan_raw_sha256": digest(planRaw), "png_sha256": digest(png),
                "capture_source": capture.source.description, "opaque_fraction": capture.opaqueFraction,
                "window_number": window.windowNumber, "window_frame": NSStringFromRect(window.frame),
                "host_bounds": NSStringFromRect(host.bounds), "backing_scale": Double(scale),
                "png_pixels": [bitmap.pixelsWide, bitmap.pixelsHigh], "publication_count": f.publications.count,
                "first_context": first.contextState, "last_context": last.contextState,
                "suite": suite, "limits": "Current source test window plus installed Y CLI; not installed App/A1/AX/latency/escaped-descendant proof."]
            try write(facts, to: root.appendingPathComponent("capture/OBSERVATION.json"))
            f.mark("observation.written")
            f.mark("success.before_cleanup")
            await f.finish()
            print("PRIVATE_PLAN_WINDOW_MECHANICAL_PASS case=" + kind + " visual=PENDING")
        } catch {
            let failedAt = f.lastPhase
            let failureFacts = f.failureFacts(failedAt: failedAt, error: error)
            f.mark("catch.before_cleanup", caughtType: String(reflecting: type(of: error)), failedAt: failedAt)
            // Best-effort diagnostic before the ORIGINAL cleanup. Preserve the
            // caught object even if this write fails; no replacement exception.
            try? write(failureFacts, to: root.appendingPathComponent("capture/FAILURE_FACTS.json"))
            // Preserve all raw/capture attempts. Do not restore shared test globals
            // until the finite refresh/children have returned.
            await f.finish()
            throw error
        }
    }
}
