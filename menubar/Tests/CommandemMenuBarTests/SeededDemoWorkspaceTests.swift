import AppKit
import SwiftUI
import CoreGraphics
import CryptoKit
import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

final class SeededDemoWorkspaceTests: XCTestCase {
    @MainActor
    func testMountedDemoDoesNotRetireItsTranscriptForAnAutomaticProviderStart() async throws {
        let previous = SeededDemoWorkspace.forceActiveForTesting
        let previousDefaults = TestPrefsOverride.active
        let suite = "seeded-demo-autostart-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        SeededDemoWorkspace.forceActiveForTesting = true
        TestPrefsOverride.active = defaults
        defer {
            SeededDemoWorkspace.forceActiveForTesting = previous
            TestPrefsOverride.active = previousDefaults
            defaults.removePersistentDomain(forName: suite)
        }
        let model = CommandemModel()
        model.commandemPath = "/usr/bin/false"
        let chat = CommandemChat()
        chat.messages = [.init(role: "user", text: "A fictional saved message")]
        let initialGeneration = chat.generation
        var appeared = false
        let pane = ChatPaneView(project: "Harbor isolated start control", model: model, chat: chat,
            mode: .constant("default"), chatModel: .constant("default"),
            chatEffort: .constant("high"), chatAgent: .constant("codex"),
            chatWorkbench: .constant(false), pick: .constant(.fresh),
            reloadNonce: .constant(0), findRequest: .constant(0))
            .defaultAppStorage(defaults).onAppear { appeared = true }
        let host = NSHostingView(rootView: pane)
        host.frame = NSRect(x: 0, y: 0, width: 720, height: 700)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.contentView = nil; window.close(); chat.stop() }
        host.layoutSubtreeIfNeeded()
        try await Task.sleep(nanoseconds: 1_000_000_000)
        XCTAssertTrue(appeared, "The production pane must mount before testing its automatic task")
        XCTAssertEqual(chat.generation, initialGeneration, "A disabled demo provider must not stop/retire saved-history ownership")
        XCTAssertNil(chat.lastError, "A demo-disabled automatic connection is not an attention error")
        XCTAssertFalse(chat.isRunning)
        XCTAssertEqual(chat.messages.map(\.text), ["A fictional saved message"])
    }

    private final class Fixture {
        let root: URL
        var environment: [String: String]
        var info: [String: Any]
        var bundleID: String
        var home: String
        var temporary: String
        var bundlePath: String

        init() throws {
            // The measured Foundation temporary URL drops /private while
            // POSIX realpath retains it. Keep the strict product guard and
            // use a fresh owned fixture below a physical, non-aliased parent.
            root = URL(fileURLWithPath: "/Users/Shared", isDirectory: true)
                .appendingPathComponent("seeded-demo-test-" + UUID().uuidString, isDirectory: true)
            environment = [:]; info = [:]; bundleID = ""; home = ""; temporary = ""; bundlePath = ""
            do {
                let directories = ["", "home", "home/go", "home/go/bin", "tmp", "state", "state/projects", "bin",
                    "projects", "providers", "providers/claude", "providers/codex", "providers/gemini", "application",
                    "application/Commandem Demo.app", "application/Commandem Demo.app/Contents",
                    "application/Commandem Demo.app/Contents/MacOS"] + SeededDemoWorkspace.Context.projects.map { "projects/" + $0.slug }
                for path in directories { try directory(path) }
                home = child("home").path; temporary = child("tmp").path
                bundlePath = child("application/Commandem Demo.app").path
                bundleID = SeededDemoWorkspace.Context.expectedBundleIdentifier(rootPath: root.path)
                info = ["CFBundleIdentifier": bundleID, "CFBundlePackageType": "APPL", "CFBundleExecutable": "Commandem"]
                try write(".commandem-demo-workspace.json", "{\"schema_version\":1,\"purpose\":\"seeded-demo-workspace\",\"seed\":{\"revision\":1}}\n")
                try write("state/agents.runner.stop", "stop\n")
                // Owned inert bytes: these fixtures never execute either image.
                try write("home/go/bin/commandem", "fixture wrapper bytes\n", mode: 0o700)
                try write("bin/commandem-core", "fixture backend bytes\n", mode: 0o700)
                for project in SeededDemoWorkspace.Context.projects { try registration(project.slug, name: project.name) }
                environment = ["PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "HOME": home, "CFFIXED_USER_HOME": home,
                    "TMPDIR": temporary, "COMMANDEM_HOME": child("state").path,
                    "COMMANDEM_SUPPORT_DIR": child("state").path, "COMMANDEM_NO_DOTENV": "1", "COMMANDEM_NO_WEEK_BG": "1",
                    "CLAUDE_CONFIG_DIR": child("providers/claude").path, "CODEX_HOME": child("providers/codex").path,
                    "GEMINI_CLI_HOME": child("providers/gemini").path, "COMMANDEM_SEEDED_DEMO": "1",
                    "COMMANDEM_SEEDED_DEMO_ROOT": root.path,
                    "COMMANDEM_SEEDED_DEMO_CLI_SHA256": try SeededDemoWorkspace.digest(child("home/go/bin/commandem")),
                    "COMMANDEM_SEEDED_DEMO_BACKEND_SHA256": try SeededDemoWorkspace.digest(child("bin/commandem-core"))]
            } catch {
                try? FileManager.default.removeItem(at: root)
                throw error
            }
        }
        deinit { try? FileManager.default.removeItem(at: root) }
        func child(_ path: String) -> URL { root.appendingPathComponent(path) }
        func directory(_ path: String) throws {
            let url = child(path)
            try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: url.path)
        }
        func write(_ path: String, _ text: String, mode: Int = 0o600) throws {
            try Data(text.utf8).write(to: child(path), options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: mode], ofItemAtPath: child(path).path)
        }
        func quote(_ text: String) throws -> String { String(decoding: try JSONEncoder().encode(text), as: UTF8.self) }
        func registration(_ slug: String, name: String, workingDirectory: String? = nil) throws {
            try write("state/projects/" + slug + ".toml", "name = " + quote(name) + "\nworking_dir = " +
                quote(workingDirectory ?? child("projects/" + slug).path) + "\nforge = \"none\"\n")
        }
        func enableSimulation() throws {
            try directory("simulators")
            try directory("projects/harbor-desk/.simulation")
            try directory("projects/harbor-desk/.simulation/state")
            try directory("projects/harbor-desk/.simulation/state/projects")
            try write("projects/harbor-desk/.simulation/state/agents.runner.stop", "stop\n")
            for project in SeededDemoWorkspace.Context.projects {
                let text = try String(contentsOf: child("state/projects/" + project.slug + ".toml"), encoding: .utf8)
                try write("projects/harbor-desk/.simulation/state/projects/" + project.slug + ".toml", text)
            }
            let app = "application/Commandem Demo.app/Contents/MacOS/CommandemDemo"
            try write(app, "owned app fixture never executed\n", mode: 0o700)
            func artifact(_ relative: String) throws -> [String: String] {
                ["path": relative, "sha256": try SeededDemoWorkspace.digest(child(relative))]
            }
            var simulators: [String: [String: String]] = [:]
            for provider in ["claude", "codex", "gemini"] {
                let relative = "simulators/" + provider
                try write(relative, "owned simulator fixture " + provider + " never executed\n", mode: 0o700)
                simulators[provider] = try artifact(relative)
                environment["COMMANDEM_" + provider.uppercased() + "_BIN"] = child(relative).path
            }
            let binding: [String: Any] = ["schema_version": 1, "app": try artifact(app), "simulators": simulators]
            let bytes = try JSONSerialization.data(withJSONObject: binding, options: [.sortedKeys])
            try write("SIMULATION.json", String(decoding: bytes, as: UTF8.self))
            environment["COMMANDEM_SEEDED_DEMO_SIMULATION"] = "1"
            environment["COMMANDEM_SEEDED_DEMO_SIMULATION_SHA256"] = SHA256.hash(data: bytes).map { String(format: "%02x", $0) }.joined()
            environment["COMMANDEM_HOME"] = child("projects/harbor-desk/.simulation/state").path
            environment["COMMANDEM_SUPPORT_DIR"] = environment["COMMANDEM_HOME"]
        }
        func validate(uid: uid_t = getuid(), digest: (URL) throws -> String = SeededDemoWorkspace.digest) throws -> SeededDemoWorkspace.Context {
            try SeededDemoWorkspace.Context.validate(environment: environment, foundationHome: home,
                foundationTemporary: temporary, bundleIdentifier: bundleID, bundlePath: bundlePath,
                info: info, uid: uid, cliDigest: digest)
        }
    }

    func testSimulationAdmitsOnlyPinnedReplayAndWorkspacePrivateState() throws {
        let fixture = try Fixture()
        try fixture.enableSimulation()
        let context = try fixture.validate()
        XCTAssertEqual(context.root.path, fixture.root.path)
        XCTAssertNotNil(context.simulation)
        XCTAssertEqual(context.stateDirectory.path, fixture.child("projects/harbor-desk/.simulation/state").path)
        let ordinary = try Fixture().validate()
        XCTAssertNil(ordinary.simulation)
        XCTAssertEqual(ordinary.stateDirectory.lastPathComponent, "state")
        try fixture.write("simulators/claude", "changed after admission\n", mode: 0o700)
        XCTAssertThrowsError(try context.simulation?.revalidate(environment: fixture.environment), "Admission is rechecked before startup")
    }

    func testSimulationStartRequiresTheExactFreshRegisteredReplayScope() throws {
        let fixture = try Fixture()
        try fixture.enableSimulation()
        let context = try fixture.validate()
        func start(_ change: [String: String] = [:]) throws {
            let values = ["project": "Harbor Desk", "key": "Harbor Desk\u{1}tab:1", "agent": "codex",
                "registered": "codex", "mode": "default", "model": "default", "effort": "default", "account": "default"]
                .merging(change) { _, replacement in replacement }
            try context.admitSimulationStart(commandemPath: change["cli"] ?? context.cli.path,
                project: values["project"]!, preferenceKey: values["key"]!, agent: values["agent"]!,
                registeredAgent: values["registered"]!, mode: values["mode"]!, resume: change["resume"],
                fork: change["fork"] != nil, model: values["model"]!, effort: values["effort"]!,
                account: values["account"]!, workbench: change["workbench"] != nil,
                noSeed: change["seed"] == nil, ephemeral: change["ephemeral"] != nil,
                handoff: change["handoff"] != nil, environment: fixture.environment)
        }
        try start()
        for change in [["project": "Harbor API"], ["key": "Owner Project"], ["agent": "grok"],
                       ["registered": "claude"], ["mode": "bypassPermissions"], ["model": "another"],
                       ["effort": "high"], ["account": "work"], ["cli": "/usr/bin/true"],
                       ["resume": "harbor-sim-codex"], ["fork": "1"], ["workbench": "1"],
                       ["seed": "1"], ["ephemeral": "1"], ["handoff": "1"]] {
            XCTAssertThrowsError(try start(change), String(describing: change))
        }
        try fixture.write("simulators/gemini", "changed after admission\n", mode: 0o700)
        XCTAssertThrowsError(try start(), "Any changed simulator refuses before the first provider starts")
    }

    func testSimulationRefusesChangedMissingAndWrongReplayBeforeAnyStart() throws {
        for mutation in ["changed", "missing", "wrong"] {
            let fixture = try Fixture()
            try fixture.enableSimulation()
            _ = try fixture.validate() // healthy precondition reaches the simulation boundary
            if mutation == "changed" { try fixture.write("simulators/claude", "changed bytes\n", mode: 0o700) }
            if mutation == "missing" { try FileManager.default.removeItem(at: fixture.child("simulators/codex")) }
            if mutation == "wrong" { fixture.environment["COMMANDEM_GEMINI_BIN"] = "/usr/bin/true" }
            XCTAssertThrowsError(try fixture.validate(), mutation)
        }
    }

    func testSimulationRejectsOwnerStateAndMissingSelector() throws {
        for mutation in ["state", "selector"] {
            let fixture = try Fixture()
            try fixture.enableSimulation()
            _ = try fixture.validate()
            if mutation == "state" { fixture.environment["COMMANDEM_SUPPORT_DIR"] = fixture.child("state").path }
            if mutation == "selector" { fixture.environment.removeValue(forKey: "COMMANDEM_SEEDED_DEMO_SIMULATION") }
            XCTAssertThrowsError(try fixture.validate(), mutation)
        }
    }

    private func refuses(_ fixture: Fixture, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertThrowsError(try fixture.validate(), file: file, line: line) { error in
            XCTAssertTrue(error is SeededDemoWorkspace.Refusal, "Expected explicit admission refusal", file: file, line: line)
        }
    }

    func testCaptureWindowRecordRequiresExactOwnerAndFullOnscreenBounds() {
        let display = CGRect(x: 0, y: 0, width: 1440, height: 900)
        let window = 177862
        let pid = 6262
        let base: [String: Any] = [kCGWindowNumber as String: window,
            kCGWindowOwnerPID as String: pid, kCGWindowIsOnscreen as String: true,
            kCGWindowAlpha as String: 1.0,
            kCGWindowBounds as String: ["X": 100.0, "Y": 100.0, "Width": 900.0, "Height": 600.0]]
        func accepts(_ row: [String: Any], display bounds: CGRect? = nil) -> Bool {
            LiveSnapshot.seededWindowIsCapturable(row, processID: pid, windowID: window,
                displayBounds: bounds ?? display)
        }
        XCTAssertTrue(accepts(base), "Exact visible owned window must qualify")
        var row = base; row[kCGWindowAlpha as String] = 0.5
        XCTAssertTrue(accepts(row), "Visible means positive alpha, not necessarily opaque")
        row = base; row[kCGWindowBounds as String] = ["X": -0.5, "Y": 100.0, "Width": 900.0, "Height": 600.0]
        XCTAssertTrue(accepts(row), "Subpoint rounding stays within the one-point tolerance")
        for (key, value) in [(kCGWindowNumber as String, (window + 1) as Any),
                             (kCGWindowOwnerPID as String, (pid + 1) as Any),
                             (kCGWindowIsOnscreen as String, false as Any),
                             (kCGWindowAlpha as String, 0.0 as Any),
                             (kCGWindowAlpha as String, Double.infinity as Any)] {
            row = base; row[key] = value; XCTAssertFalse(accepts(row), key)
        }
        for bounds in [
            ["X": 100.0, "Y": 100.0, "Width": 0.0, "Height": 600.0],
            ["X": 100.0, "Y": 100.0, "Width": 900.0, "Height": -1.0],
            ["X": Double.infinity, "Y": 100.0, "Width": 900.0, "Height": 600.0],
            ["X": 100.0, "Y": 100.0, "Width": Double.nan, "Height": 600.0],
            ["X": 700.0, "Y": 100.0, "Width": 900.0, "Height": 600.0]
        ] {
            row = base; row[kCGWindowBounds as String] = bounds; XCTAssertFalse(accepts(row), "Invalid or off-display bounds")
        }
        row = base; row.removeValue(forKey: kCGWindowIsOnscreen as String)
        XCTAssertFalse(accepts(row), "Missing visibility is unknown, not visible")
        XCTAssertFalse(accepts(base, display: CGRect(x: 0, y: 0, width: 0, height: 900)))
        XCTAssertFalse(accepts(base, display: CGRect(x: CGFloat.infinity, y: 0, width: 1440, height: 900)))
    }

    func testCaptureRequiresItsExactPairedOptInAndEmptyOwnedOutput() throws {
        let fixture = try Fixture()
        try fixture.directory("captures")
        fixture.environment["COMMANDEM_SEEDED_DEMO_CAPTURE"] = "1"
        fixture.environment["COMMANDEM_SEEDED_DEMO_CAPTURE_THEME"] = "dark"
        fixture.environment["COMMANDEM_LIVE_SNAPSHOT"] = fixture.child("captures").path
        XCTAssertNoThrow(try fixture.validate())
        try fixture.write("captures/old.png", "not a fresh capture")
        refuses(fixture)
    }

    func testCaptureThemeRequiresOneFixedPairedAppearance() throws {
        let fixture = try Fixture()
        try fixture.directory("captures")
        fixture.environment["COMMANDEM_SEEDED_DEMO_CAPTURE"] = "1"
        fixture.environment["COMMANDEM_LIVE_SNAPSHOT"] = fixture.child("captures").path
        for theme in ["light", "dark"] {
            fixture.environment["COMMANDEM_SEEDED_DEMO_CAPTURE_THEME"] = theme
            XCTAssertNoThrow(try fixture.validate())
        }
        for theme in ["", "system", "auto", "dark:light"] {
            fixture.environment["COMMANDEM_SEEDED_DEMO_CAPTURE_THEME"] = theme
            refuses(fixture)
        }
        fixture.environment.removeValue(forKey: "COMMANDEM_SEEDED_DEMO_CAPTURE_THEME")
        refuses(fixture)
    }

    func testCaptureDoesNotRelaxNormalDemoEnvironmentOrOutputScope() throws {
        let fixture = try Fixture()
        try fixture.directory("captures")
        let original = fixture.environment
        for value in ["", "0", "true"] {
            fixture.environment = original
            fixture.environment["COMMANDEM_SEEDED_DEMO_CAPTURE"] = value
            fixture.environment["COMMANDEM_LIVE_SNAPSHOT"] = fixture.child("captures").path
            refuses(fixture)
        }
        fixture.environment = original
        fixture.environment["COMMANDEM_SEEDED_DEMO_CAPTURE"] = "1"
        fixture.environment["COMMANDEM_SEEDED_DEMO_CAPTURE_THEME"] = "dark"
        refuses(fixture)
        fixture.environment["COMMANDEM_LIVE_SNAPSHOT"] = fixture.root.path
        refuses(fixture)
        fixture.environment["COMMANDEM_LIVE_SNAPSHOT"] = fixture.child("captures").path
        for key in ["COMMANDEM_SOAK", "COMMANDEM_LIVE_SNAPSHOT_ALLOW_INCOMPLETE", "POLARIS_LIVE_SNAPSHOT_ALLOW_INCOMPLETE"] {
            fixture.environment[key] = "1"; refuses(fixture); fixture.environment.removeValue(forKey: key)
        }
        XCTAssertNoThrow(try fixture.validate())
    }

    @MainActor func testHeroHasFourShortAlternatingMessagesWithoutRunClaims() {
        let rows = LiveSnapshot.seededHeroMessages()
        XCTAssertEqual(rows.map(\.role), ["user", "assistant", "user", "assistant"])
        XCTAssertTrue(rows[1].text.contains("```options"))
        XCTAssertTrue(rows[2].text.contains("15 minutes"))
        XCTAssertTrue(rows.last?.text.contains("No code or checks have run.") == true)
        XCTAssertTrue(rows.allSatisfy { $0.sourceID.isEmpty })
    }

    @MainActor func testHeroSavedFixtureHasFourTurnsThreePartialCallOutputPairsAndNoOutcome() throws {
        let records = LiveSnapshot.seededHeroSavedRecords(workingDirectory: "/fixture/harbor-desk")
        XCTAssertEqual(records.count, 15)
        XCTAssertEqual(records[0]["type"] as? String, "session_meta")
        let payloads = records.dropFirst().compactMap { $0["payload"] as? [String: Any] }
        XCTAssertEqual(payloads.filter { $0["type"] as? String == "message" }.count, 8)
        XCTAssertEqual(payloads.filter { $0["type"] as? String == "function_call" }.count, 3)
        XCTAssertEqual(payloads.filter { $0["type"] as? String == "function_call_output" }.count, 3)
        for payload in payloads.filter({ $0["type"] as? String == "function_call_output" }) {
            XCTAssertTrue((payload["output"] as? String)?.contains("No tool or check was executed") == true)
        }
        XCTAssertFalse(String(decoding: try JSONSerialization.data(withJSONObject: records), as: UTF8.self).contains("gate_passed"))
    }

    func testHealthyOwnedWorkspaceAndInjectableDigest() throws {
        let fixture = try Fixture()
        let context = try fixture.validate()
        XCTAssertEqual(context.root, fixture.root)
        XCTAssertEqual(context.cli, fixture.child("home/go/bin/commandem"))
        XCTAssertEqual(context.backend, fixture.child("bin/commandem-core"))
        XCTAssertEqual(context.title, "Demo workspace")
        XCTAssertEqual(context.bundleIdentifier, fixture.bundleID)
        var observed: [URL] = []
        _ = try fixture.validate { url in observed.append(url); return try SeededDemoWorkspace.digest(url) }
        XCTAssertEqual(observed, [context.cli, context.backend], "Both concrete executable pins must be checked")
    }

    func testRequestsCannotSilentlyFallBackToNormalLaunch() {
        XCTAssertFalse(SeededDemoWorkspace.requested(environment: [:], bundleIdentifier: "fixture.normal"))
        for key in ["COMMANDEM_SEEDED_DEMO", "COMMANDEM_SEEDED_DEMO_ROOT", "COMMANDEM_SEEDED_DEMO_CLI_SHA256",
                    "COMMANDEM_SEEDED_DEMO_BACKEND_SHA256", "COMMANDEM_SEEDED_DEMO_UNKNOWN", "POLARIS_SEEDED_DEMO"] {
            XCTAssertTrue(SeededDemoWorkspace.requested(environment: [key: ""], bundleIdentifier: nil), key)
        }
        XCTAssertTrue(SeededDemoWorkspace.requested(environment: [:], bundleIdentifier: SeededDemoWorkspace.bundlePrefix + "fixture"))
    }

    func testSystemTextEncodingIsBoundedAndBelongsToCurrentUser() throws {
        let fixture = try Fixture()
        for suffix in [":0x0:0x0", ":0:0"] {
            fixture.environment["__CF_USER_TEXT_ENCODING"] = "0x" + String(getuid(), radix: 16) + suffix
            XCTAssertNoThrow(try fixture.validate())
        }
        for value in ["unexpected", "0x" + String(getuid() + 1, radix: 16) + ":0x0:0x0",
                      "0x" + String(getuid(), radix: 16) + ":0x0:0x0:0x0",
                      "0x" + String(getuid(), radix: 16) + ":-1:0",
                      "0x" + String(getuid(), radix: 16) + ":4294967296:0"] {
            fixture.environment["__CF_USER_TEXT_ENCODING"] = value
            refuses(fixture)
        }
    }

    func testMissingOptInOrConflictingEnvironmentRefuses() throws {
        let fixture = try Fixture()
        let original = fixture.environment
        for value in ["", "0", "true"] {
            fixture.environment = original; fixture.environment["COMMANDEM_SEEDED_DEMO"] = value; refuses(fixture)
        }
        fixture.environment = original; fixture.environment.removeValue(forKey: "COMMANDEM_SEEDED_DEMO"); refuses(fixture)
        for key in ["OPENAI_API_KEY", "GITHUB_TOKEN", "GH_CONFIG_DIR", "XDG_CONFIG_HOME", "GROK_HOME", "POLARIS_HOME",
                    "COMMANDEM_SNAPSHOT", "COMMANDEM_SOAK", "COMMANDEM_LIVE_SNAPSHOT", "COMMANDEM_PRIVATE_DEMO"] {
            fixture.environment = original; fixture.environment[key] = "fixture-not-a-secret"; refuses(fixture)
        }
        fixture.environment = original; fixture.environment["PATH"] = "/opt/homebrew/bin:/usr/bin:/bin"; refuses(fixture)
        fixture.environment = original; fixture.environment["COMMANDEM_NO_DOTENV"] = "0"; refuses(fixture)
        fixture.environment = original; fixture.environment["COMMANDEM_NO_WEEK_BG"] = "0"; refuses(fixture)
    }

    func testWrongHomeProviderRootAndBundleRefuse() throws {
        let fixture = try Fixture()
        let original = fixture.environment
        for key in ["HOME", "CFFIXED_USER_HOME", "TMPDIR", "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR",
                    "CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME"] {
            fixture.environment = original; fixture.environment[key] = fixture.root.path; refuses(fixture)
        }
        fixture.environment = original
        let home = fixture.home; fixture.home = fixture.root.path; refuses(fixture); fixture.home = home
        let temporary = fixture.temporary; fixture.temporary = fixture.root.path; refuses(fixture); fixture.temporary = temporary
        let bundle = fixture.bundleID; fixture.bundleID = "fixture.owner-app"; refuses(fixture); fixture.bundleID = bundle
        let path = fixture.bundlePath; fixture.bundlePath = "/Applications/Commandem Demo.app"; refuses(fixture); fixture.bundlePath = path
        for key in ["CFBundleURLTypes", "CFBundleDocumentTypes", "UTExportedTypeDeclarations", "UTImportedTypeDeclarations"] {
            fixture.info[key] = []; refuses(fixture); fixture.info.removeValue(forKey: key)
        }
        XCTAssertNoThrow(try fixture.validate())
    }

    func testMarkerDuplicateKeysSchemaAndPurposeRefuse() throws {
        let fixture = try Fixture()
        for marker in [
            "{\"schema_version\":1,\"purpose\":\"wrong\"}",
            "{\"schema_version\":true,\"purpose\":\"seeded-demo-workspace\"}",
            "{\"schema_version\":1,\"schema_version\":1,\"purpose\":\"seeded-demo-workspace\"}",
            "{\"schema_version\":1,\"purpose\":\"seeded-demo-workspace\",\"extra\":{\"x\":1,\"\\u0078\":2}}",
            "[1,2,3]", "{"
        ] { try fixture.write(".commandem-demo-workspace.json", marker); refuses(fixture) }
    }

    func testRegistryEscapeNameDuplicatesAndAdditionalProjectRefuse() throws {
        let fixture = try Fixture()
        try fixture.registration("harbor-desk", name: "Harbor Desk", workingDirectory: fixture.root.path); refuses(fixture)
        try fixture.registration("harbor-desk", name: "Different fixture"); refuses(fixture)
        try fixture.registration("harbor-desk", name: "Harbor Desk")
        let original = try String(contentsOf: fixture.child("state/projects/harbor-desk.toml"), encoding: .utf8)
        try fixture.write("state/projects/harbor-desk.toml", original + "working_dir = \"/fixture/escape\"\n"); refuses(fixture)
        try fixture.write("state/projects/harbor-desk.toml", original)
        try fixture.write("state/projects/additional.toml", "name = \"Additional fixture\"\n"); refuses(fixture)
    }

    func testProviderStateAndRunnerStopRefuse() throws {
        let fixture = try Fixture()
        try fixture.write("providers/claude/synthetic-state.txt", "fixture-not-auth\n"); refuses(fixture)
        try FileManager.default.removeItem(at: fixture.child("providers/claude/synthetic-state.txt"))
        try fixture.write("state/agents.runner.stop", "go\n"); refuses(fixture)
        try fixture.write("state/agents.runner.stop", "stop\n")
        XCTAssertNoThrow(try fixture.validate())
    }

    func testSystemFrameworkTemporaryDirectoryDoesNotChangeOwnedWorkspace() throws {
        let fixture = try Fixture()
        fixture.temporary = NSTemporaryDirectory()
        let context = try fixture.validate()
        XCTAssertEqual(context.temporaryDirectory, fixture.child("tmp"))
        XCTAssertEqual(context.root, fixture.root)
    }

    func testExecutablePinsAndOwnershipRefuse() throws {
        let fixture = try Fixture()
        let original = fixture.environment
        for key in ["COMMANDEM_SEEDED_DEMO_CLI_SHA256", "COMMANDEM_SEEDED_DEMO_BACKEND_SHA256"] {
            fixture.environment = original; fixture.environment[key] = String(repeating: "0", count: 64); refuses(fixture)
            fixture.environment = original; fixture.environment[key] = "invalid"; refuses(fixture)
        }
        fixture.environment = original
        XCTAssertThrowsError(try fixture.validate(uid: getuid() + 1))
        try fixture.write("bin/commandem-core", "different inert bytes\n", mode: 0o700); refuses(fixture)
    }

    func testNonphysicalRootAndTreeSymlinkOrPublicModeRefuse() throws {
        let fixture = try Fixture()
        let original = fixture.environment["COMMANDEM_SEEDED_DEMO_ROOT"]
        fixture.environment["COMMANDEM_SEEDED_DEMO_ROOT"] = fixture.root.path + "/."; refuses(fixture)
        fixture.environment["COMMANDEM_SEEDED_DEMO_ROOT"] = original
        try FileManager.default.createSymbolicLink(atPath: fixture.child("projects/harbor-ops/link").path,
                                                   withDestinationPath: fixture.child("projects/harbor-desk").path)
        refuses(fixture)
        try FileManager.default.removeItem(at: fixture.child("projects/harbor-ops/link"))
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: fixture.child("projects/harbor-api").path)
        refuses(fixture)
    }
}
