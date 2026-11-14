import AppKit
import CryptoKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// External SOURCE ONLY: actual mounted Check and actual capture, synthetic CLI.
/// No live App, scope creation, provider, real Go gate or production treatment.
@MainActor
final class ChatCheckExitContractMountedTests: XCTestCase {
    private struct Invalid: Error { let message: String }
    private var postureStopped = false
    private weak var mountedRoot: NSWindow?

    private func physical(_ raw: String) -> URL {
        URL(fileURLWithPath: raw, isDirectory: true).standardizedFileURL.resolvingSymlinksInPath()
    }
    private func privateNode(_ url: URL, directory: Bool, mode: mode_t) throws {
        var info = stat()
        guard Darwin.lstat(url.path, &info) == 0, info.st_uid == geteuid(),
              info.st_mode & mode_t(S_IFMT) == mode_t(directory ? S_IFDIR : S_IFREG),
              info.st_mode & 0o7777 == mode else {
            throw Invalid(message: "INSTRUMENT_INVALID: private owned node type/UID/mode")
        }
    }
    private func admittedOutput(_ environment: [String: String]) throws -> URL {
        guard let flag = environment["COMMANDEM_CHAT_CHECK_EXIT_FIXTURE"] else {
            throw XCTSkip("Dedicated mounted Check exit fixture is not selected")
        }
        guard flag == "1" else { throw Invalid(message: "INSTRUMENT_INVALID: malformed fixture opt-in") }
        for key in ["COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT", "COMMANDEM_LIVE_SNAPSHOT", "POLARIS_LIVE_SNAPSHOT",
                    "COMMANDEM_SOAK", "POLARIS_SOAK", "COMMANDEM_PRIVATE_DEMO", "POLARIS_PRIVATE_DEMO"] where environment[key] != nil {
            throw Invalid(message: "INSTRUMENT_INVALID: live/demo/snapshot mode forbidden")
        }
        guard let outputText = environment["COMMANDEM_CHAT_CHECK_EXIT_OUTPUT"], outputText.hasPrefix("/"),
              let expectedText = environment["COMMANDEM_CHAT_CHECK_EXPECT_HOME"], expectedText.hasPrefix("/"),
              let homeText = environment["HOME"], let fixedText = environment["CFFIXED_USER_HOME"] else {
            throw Invalid(message: "INSTRUMENT_INVALID: explicit private HOME/output binding required")
        }
        let output = physical(outputText), runtime = output.deletingLastPathComponent()
        let expected = physical(expectedText), namedHome = runtime.appendingPathComponent("home", isDirectory: true)
        guard output.lastPathComponent == "output", expected == namedHome,
              Data(physical(homeText).path.utf8) == Data(expected.path.utf8),
              Data(physical(fixedText).path.utf8) == Data(expected.path.utf8),
              Data(physical(NSHomeDirectory()).path.utf8) == Data(expected.path.utf8),
              output.path != expected.path else {
            throw Invalid(message: "INSTRUMENT_INVALID: physical Foundation/HOME/CFFIXED agreement")
        }
        try privateNode(runtime, directory: true, mode: 0o700)
        try privateNode(output, directory: true, mode: 0o700)
        try privateNode(expected, directory: true, mode: 0o700)
        let marker = runtime.appendingPathComponent(".chat-check-fixture.json")
        try privateNode(marker, directory: false, mode: 0o600)
        let attributes = try FileManager.default.attributesOfItem(atPath: marker.path)
        guard (attributes[.size] as? NSNumber)?.intValue == 57,
              try Data(contentsOf: marker) == Data("{\"schema_version\":1,\"purpose\":\"mounted-chat-check-exit\"}\n".utf8),
              try FileManager.default.contentsOfDirectory(atPath: output.path).isEmpty else {
            throw Invalid(message: "INSTRUMENT_INVALID: wrong marker or nonfresh output")
        }
        return output
    }
    private func save(_ data: Data, to url: URL) throws {
        guard !FileManager.default.fileExists(atPath: url.path) else {
            throw Invalid(message: "INSTRUMENT_INVALID: output already exists")
        }
        try data.write(to: url, options: .withoutOverwriting)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
    }
    private func digest(_ data: Data) -> String { SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined() }
    private final class OwnedOffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -12000, y: -12000), size: frameRect.size)
        }
    }
    private func requireOwnedPosture(_ root: NSWindow) throws {
        guard !postureStopped else { throw Invalid(message: "INSTRUMENT_INVALID: historical posture STOP") }
        var accepted = false
        defer { if !accepted { postureStopped = true } }
        let screens = NSScreen.screens.map(\.frame)
        func outside(_ frame: NSRect) -> Bool {
            frame.minX.isFinite && frame.minY.isFinite && frame.width.isFinite && frame.height.isFinite &&
                frame.width > 0 && frame.height > 0 && !screens.contains { $0.intersects(frame) }
        }
        guard !screens.isEmpty, !outside(screens[0]) else {
            throw Invalid(message: "INSTRUMENT_INVALID: display/negative geometry control")
        }
        for window in try ownedWindows(root) {
            guard outside(window.frame), !window.isKeyWindow, !window.isMainWindow else {
                throw Invalid(message: "INSTRUMENT_INVALID: owned parent/sheet posture")
            }
        }
        guard !root.canBecomeKey, !root.canBecomeMain else {
            throw Invalid(message: "INSTRUMENT_INVALID: owned root must refuse key/main")
        }
        accepted = true
    }
    private func requireMountedPosture() throws {
        guard let root = mountedRoot else { throw Invalid(message: "INSTRUMENT_INVALID: no owned root") }
        try requireOwnedPosture(root)
    }
    private func mount(_ view: AnyView, width: CGFloat, height: CGFloat, dark: Bool) throws -> (NSWindow, NSHostingView<AnyView>) {
        _ = NSApplication.shared
        let root = AnyView(view.frame(width: width, height: height)
            .background(Color(nsColor: .windowBackgroundColor))
            .environment(\.colorScheme, dark ? .dark : .light)
            .environment(\.accessibilityEnabled, true))
        let host = NSHostingView(rootView: root)
        host.frame = NSRect(x: 0, y: 0, width: width, height: height)
        let window = OwnedOffscreenWindow(contentRect: NSRect(x: -12000, y: -12000, width: width, height: height),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.initialFirstResponder = nil
        do {
            window.contentView = host
            try requireOwnedPosture(window) // Actual geometry BEFORE visibility.
            window.setIsVisible(true)
            try requireOwnedPosture(window)
            window.makeFirstResponder(nil)
            XCTAssertFalse(window.isKeyWindow)
            mountedRoot = window
            return (window, host)
        } catch { close(window); throw error }
    }
    private func close(_ window: NSWindow) {
        if mountedRoot === window { mountedRoot = nil }
        if let sheet = window.attachedSheet { window.endSheet(sheet); sheet.orderOut(nil) }
        for child in window.childWindows ?? [] { child.orderOut(nil) }
        window.orderOut(nil); window.contentView = nil; window.close()
    }
    private func ownedWindows(_ root: NSWindow) throws -> [NSWindow] {
        var pending = [root], result: [NSWindow] = [], seen = Set<ObjectIdentifier>()
        while let window = pending.popLast() {
            guard seen.insert(ObjectIdentifier(window)).inserted else { continue }
            guard seen.count <= 32 else { throw Invalid(message: "INSTRUMENT_INVALID: owned window cap") }
            result.append(window)
            pending += window.childWindows ?? []
            if let sheet = window.attachedSheet { pending.append(sheet) }
        }
        return result
    }
    // The stock calibration proved child traversal misses virtual ScrollView
    // controls that this public, owned-host query can reach. No pointer event,
    // global accessibility lookup, product mutation or navigation claim.
    private func nodes(_ root: NSView) throws -> [NSObject] {
        try requireMountedPosture()
        guard let owner = root.window, let fixture = mountedRoot,
              try ownedWindows(fixture).contains(where: { $0 === owner }) else {
            throw Invalid(message: "INSTRUMENT_INVALID: observer outside owned tree")
        }
        let bounds = root.bounds
        guard bounds.minX.isFinite, bounds.minY.isFinite,
              bounds.width.isFinite, bounds.height.isFinite,
              bounds.width > 0, bounds.height > 0,
              bounds.width <= 800, bounds.height <= 800 else {
            throw Invalid(message: "INSTRUMENT_INVALID: observer viewport")
        }
        let columns = Int(ceil(bounds.width / 12)), rows = Int(ceil(bounds.height / 10))
        guard columns * rows <= 4096 else {
            throw Invalid(message: "INSTRUMENT_INVALID: observer query cap")
        }
        let deadline = ProcessInfo.processInfo.systemUptime + 2
        var pending: [NSObject] = [root], result: [NSObject] = []
        var seen = Set<ObjectIdentifier>(), seeded = Set<ObjectIdentifier>(), edges = 0
        func timeBudget() throws {
            guard ProcessInfo.processInfo.systemUptime <= deadline else {
                throw Invalid(message: "INSTRUMENT_INVALID: observer time bound")
            }
        }
        func append(_ array: NSArray) throws {
            try timeBudget()
            guard array.count <= 16384 - edges else {
                throw Invalid(message: "INSTRUMENT_INVALID: observer edge cap")
            }
            edges += array.count
            for index in 0..<array.count {
                try timeBudget()
                if let child = array.object(at: index) as? NSObject { pending.append(child) }
            }
            guard pending.count <= 16384 else {
                throw Invalid(message: "INSTRUMENT_INVALID: observer pending cap")
            }
        }
        func walk() throws {
            while let node = pending.popLast() {
                try timeBudget()
                guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
                guard seen.count <= 4096 else {
                    throw Invalid(message: "INSTRUMENT_INVALID: AX node cap")
                }
                if let view = node as? NSView, let window = view.window, window !== owner {
                    throw Invalid(message: "INSTRUMENT_INVALID: foreign observer view")
                }
                result.append(node)
                for name in ["accessibilityChildren", "accessibilityContents"] {
                    try timeBudget()
                    let selector = NSSelectorFromString(name)
                    if node.responds(to: selector), let array = node.perform(selector)?.takeUnretainedValue() as? NSArray {
                        try append(array)
                    }
                }
                for key in [NSAccessibility.Attribute.children, .contents] {
                    try timeBudget()
                    if let array = node.accessibilityAttributeValue(key) as? NSArray { try append(array) }
                }
                if let view = node as? NSView { try append(view.subviews as NSArray) }
            }
        }
        try walk() // Preserve the original route; add only measured query seeds.
        for row in 0..<rows {
            try requireMountedPosture(); try timeBudget()
            for column in 0..<columns {
                try timeBudget()
                let local = NSPoint(x: min(bounds.maxX - 0.5, bounds.minX + 6 + CGFloat(column) * 12),
                                    y: min(bounds.maxY - 0.5, bounds.minY + 5 + CGFloat(row) * 10))
                let point = NSAccessibility.screenPoint(fromView: root, point: local)
                guard NSAccessibility.screenRect(fromView: root, rect: bounds).contains(point) else {
                    throw Invalid(message: "INSTRUMENT_INVALID: query escaped owned host")
                }
                if let hit = root.accessibilityHitTest(point) as? NSObject,
                   !seen.contains(ObjectIdentifier(hit)), seeded.insert(ObjectIdentifier(hit)).inserted {
                    pending.append(hit)
                    guard pending.count <= 4096 else {
                        throw Invalid(message: "INSTRUMENT_INVALID: query seed cap")
                    }
                }
            }
        }
        try walk(); try requireMountedPosture(); try timeBudget()
        return result
    }
    private func text(_ node: NSObject, _ selectorName: String) -> String? {
        let selector = NSSelectorFromString(selectorName)
        guard node.responds(to: selector) else { return nil }
        let raw = node.perform(selector)?.takeUnretainedValue()
        if let attributed = raw as? NSAttributedString { return attributed.string }
        return raw as? String
    }
    private func allNodes(_ root: NSWindow) throws -> [NSObject] {
        try requireOwnedPosture(root)
        var result: [NSObject] = [], seen = Set<ObjectIdentifier>()
        for window in try ownedWindows(root).filter(\.isVisible) {
            if let view = window.contentView {
                for node in try nodes(view) where seen.insert(ObjectIdentifier(node)).inserted { result.append(node) }
            }
        }
        return result
    }
    private func find(_ root: NSWindow, identifier: String? = nil, title: String? = nil) throws -> NSObject? {
        let observed = try allNodes(root)
        let matches = observed.filter { node in
            if let identifier { return text(node, "accessibilityIdentifier") == identifier }
            return ["accessibilityLabel", "accessibilityTitle", "accessibilityValue"].contains { text(node, $0) == title }
        }
        let nativeButtons = matches.compactMap { $0 as? NSButton }
        if !nativeButtons.isEmpty { return nativeButtons.count == 1 ? nativeButtons[0] : nil }
        let actionable = matches.filter { $0.responds(to: NSSelectorFromString("accessibilityPerformPress")) }
        if actionable.count == 1 { return actionable[0] }
        if matches.count == 1 { return matches[0] }
        return nil
    }
    private func enabled(_ node: NSObject) -> Bool {
        if let control = node as? NSControl { return control.isEnabled }
        if let ax = node as? any NSAccessibilityProtocol { return ax.isAccessibilityEnabled() }
        return (node as AnyObject).isAccessibilityEnabled?() ?? false
    }
    private func press(_ node: NSObject) throws {
        try requireMountedPosture()
        guard enabled(node) else { throw Invalid(message: "INSTRUMENT_INVALID: disabled press") }
        if let button = node as? NSButton { button.performClick(nil) }
        else if let ax = node as? any NSAccessibilityProtocol { _ = ax.accessibilityPerformPress() }
        else {
            guard node.responds(to: NSSelectorFromString("accessibilityPerformPress")) else {
                throw Invalid(message: "INSTRUMENT_INVALID: no native press")
            }
            _ = (node as AnyObject).accessibilityPerformPress?()
        }
    }
    private func shown(_ window: NSWindow) throws -> String {
        try allNodes(window).flatMap { node in
            ["accessibilityTitle", "accessibilityLabel", "accessibilityValue"].compactMap { text(node, $0) }
        }.joined(separator: "\n")
    }
    private func until(_ label: String, _ condition: () throws -> Bool) async throws {
        let deadline = ProcessInfo.processInfo.systemUptime + 5
        repeat {
            try requireMountedPosture()
            if try condition() { return }
            await Task.yield()
            try await Task.sleep(nanoseconds: 10_000_000)
        } while ProcessInfo.processInfo.systemUptime < deadline
        throw Invalid(message: "INSTRUMENT_INVALID: bounded settle expired: " + label)
    }
    // Observation only: no signal may target a PID reconstructed from files.
    // Actual CommandemExec owns/reaps its Process; cancellation is not a kill guarantee.
    private func knownClosed(_ root: URL, expectedStarts: Int) -> Bool {
        guard let files = try? FileManager.default.contentsOfDirectory(at: root, includingPropertiesForKeys: nil), files.count <= 64 else { return false }
        let starts = files.filter { $0.pathExtension == "started" }
        guard starts.count == expectedStarts else { return false }
        for start in starts {
            guard let pid = Int32(start.deletingPathExtension().lastPathComponent), pid > 1,
                  (try? String(contentsOf: start, encoding: .utf8)) == "started\n",
                  let data = try? String(contentsOf: root.appendingPathComponent("\(pid).exit"), encoding: .utf8),
                  let code = Int(data.trimmingCharacters(in: .whitespacesAndNewlines)), [0, 1, 7].contains(code) else { return false }
            errno = 0
            guard Darwin.kill(pid, 0) == -1 && errno == ESRCH else { return false }
        }
        return true
    }
    private func observeClosure(_ root: URL, expectedStarts: Int) async -> Bool {
        let deadline = ProcessInfo.processInfo.systemUptime + 5
        repeat {
            if knownClosed(root, expectedStarts: expectedStarts) { return true }
            do { try await Task.sleep(nanoseconds: 10_000_000) } catch { return false }
        } while ProcessInfo.processInfo.systemUptime < deadline
        return false
    }

    func testMountedCheckHonorsProcessFailureAndKeepsRecordedFailureJSON() async throws {
        // Explicit typed String snapshot; no getenv pointer/generic inference.
        let environment: [String: String] = ProcessInfo.processInfo.environment
        let root = try admittedOutput(environment)
        let suite = "commandem-chat-check-exit-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let priorDefaults = TestPrefsOverride.active
        let priorJournal = InteractionEventJournal.pathOverride
        let supportKeys: [String] = ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"]
        let priorEnvironment: [(String, String?)] = supportKeys.map { key in (key, environment[key]) }
        defer {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = priorJournal
            InteractionEventJournal.resetForTesting()
            TestPrefsOverride.active = priorDefaults
            defaults.removePersistentDomain(forName: suite)
            for (key, value) in priorEnvironment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
        }
        let state = root.appendingPathComponent("state", isDirectory: true)
        try FileManager.default.createDirectory(at: state, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        TestPrefsOverride.active = defaults
        for key in supportKeys { setenv(key, state.path, 1) }
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
        InteractionEventJournal.resetForTesting()
        let chat = CommandemChat()
        chat.checkScopeID = "1234567890abcdef12345678" // Explicit synthetic attached-scope boundary.
        let executable = root.appendingPathComponent("fake-commandem")
        let calls = root.appendingPathComponent("calls")
        let phaseFile = root.appendingPathComponent("phase")
        var issued = 0
        var ownedWindow: NSWindow?
        var primaryError: Error?
        var observations: [[String: Any]] = []
        var scriptDigest = ""
        do {
        func quote(_ value: String) -> String { "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        let script = #"""
        #!/bin/sh
        set -eu
        umask 077
        fixture=__FIXTURE_ROOT__
        id=$$
        printf '%s\n' started > "$fixture/$id.started"
        trap 'rc=$?; printf "%s\n" "$rc" > "$fixture/$id.exit"' EXIT
        [ "$#" -eq 6 ] && [ "$1" = gate ] && [ "$3" = Fixture ] && [ "$4" = --id ] && [ "$5" = 1234567890abcdef12345678 ] && [ "$6" = --json ] || exit 91
        case "$2" in
        chat-debrief)
          phase=debrief
          payload='{"status":"unverified","scope":{"id":"1234567890abcdef12345678","workspace":"/synthetic-isolated-workspace","mission_ref":"Fixture@m-12345678","provider":"codex","account":"default","session_id":"synthetic-session"},"checks":0,"limitations":["CHAT_EXIT_DEBRIEF_APPLIED_4D1A Synthetic caller fixture; no gate or provider ran."]}'
          status=0 ;;
        chat-check)
          IFS= read -r phase < "$fixture/phase"
          case "$phase" in
          healthy) status=0; payload='{"id":"healthy","status":"verified","reason":"Synthetic successful exit CHAT_EXIT_HEALTHY_APPLIED_4D1A","subject_kind":"chat"}' ;;
          nonzero) status=7; payload='{"id":"nonzero","status":"verified","reason":"Synthetic nonzero exit CHAT_EXIT_NONZERO_APPLIED_4D1A","subject_kind":"chat"}' ;;
          failed) status=1; payload='{"id":"failed","status":"failed","reason":"Synthetic recorded rejection CHAT_EXIT_FAILED_APPLIED_4D1A","subject_kind":"chat"}' ;;
          invalid) status=0; payload='CHAT_EXIT_MALFORMED_APPLIED_4D1A {not-json' ;;
          *) exit 92 ;;
          esac ;;
        *) exit 93 ;;
        esac
        printf '%s\n' "$id" > "$fixture/$phase.pid"
        printf '%s\n' "$2:$phase:$status" >> "$fixture/calls"
        printf '%s\n' "$@" > "$fixture/$phase.argv"
        printf '%s\n' "$payload" > "$fixture/$phase.response"
        printf '%s\n' "$payload"
        exit "$status"
        """#.replacingOccurrences(of: "__FIXTURE_ROOT__", with: quote(root.path))
        try save(Data(script.utf8), to: executable)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        scriptDigest = digest(Data(script.utf8))
        try save(Data((scriptDigest + "\n").utf8), to: root.appendingPathComponent("fake-commandem.sha256"))
        try "healthy\n".write(to: phaseFile, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: phaseFile.path)
        let (window, _) = try mount(AnyView(ChatChecksPane(
            commandemPath: executable.path, project: "Fixture", provider: "codex", account: "default",
            chat: chat, ephemeral: false, adopt: { _ in XCTFail("INSTRUMENT_INVALID: unexpected scope creation") })
            .defaultAppStorage(defaults)), width: 600, height: 420, dark: false)
        ownedWindow = window
        func delivered() -> [String] {
            ((try? String(contentsOf: calls, encoding: .utf8)) ?? "").split(separator: "\n").map(String.init)
        }
        try await until("existing-scope Debrief control") { try find(window, title: "Read this chat's Debrief") != nil }
        try press(XCTUnwrap(find(window, title: "Read this chat's Debrief")))
        issued += 1
        var lastAppliedText = ""
        try await until("Debrief response applied") {
            guard let button = try find(window, identifier: "chat.check.run") else { return false }
            let rendered = try shown(window)
            guard delivered() == ["chat-debrief:debrief:0"], enabled(button), rendered.contains("Unverified"),
                  rendered.contains("CHAT_EXIT_DEBRIEF_APPLIED_4D1A") else { return false }
            lastAppliedText = rendered
            return true
        }
        for (index, phase, expected, witness) in [
            (2, "healthy", "Verified candidate", "CHAT_EXIT_HEALTHY_APPLIED_4D1A"),
            (3, "nonzero", "", "CHAT_EXIT_NONZERO_APPLIED_4D1A"),
            (4, "failed", "Check failed", "CHAT_EXIT_FAILED_APPLIED_4D1A"),
            (5, "invalid", "No bound verdict", "CHAT_EXIT_MALFORMED_APPLIED_4D1A")] {
            // The preceding accepted surface cannot satisfy this phase witness.
            guard !lastAppliedText.contains(witness) else {
                throw Invalid(message: "INSTRUMENT_INVALID: phase witness already on prior surface")
            }
            guard digest(try Data(contentsOf: executable)) == scriptDigest else {
                throw Invalid(message: "INSTRUMENT_INVALID: fake executable changed")
            }
            try (phase + "\n").write(to: phaseFile, atomically: true, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: phaseFile.path)
            let button = try XCTUnwrap(find(window, identifier: "chat.check.run"))
            guard enabled(button) else { throw Invalid(message: "INSTRUMENT_INVALID: Check disabled") }
            try press(button)
            issued += 1
            var appliedText: String?
            try await until("actual " + phase + " unique result applied") {
                guard let button = try find(window, identifier: "chat.check.run") else { return false }
                let candidate = try shown(window)
                guard delivered().count == index, enabled(button), candidate.contains(witness) else { return false }
                appliedText = candidate // Freeze the same snapshot used for admission and verdict.
                return true
            }
            let rendered = try XCTUnwrap(appliedText)
            lastAppliedText = rendered
            let accepted = phase == "nonzero" ? !rendered.contains("Verified candidate") : rendered.contains(expected)
            if phase == "nonzero" {
                XCTAssertTrue(accepted, "CHAT_CHECK_NONZERO_VERIFIED: failed process cannot confirm a successful check")
            } else {
                XCTAssertTrue(accepted, "CHAT_CHECK_OPPOSITE: wrong rendered result for " + phase)
                guard accepted else { throw Invalid(message: "INSTRUMENT_INVALID: opposing control failed: " + phase) }
                if phase == "failed" {
                    XCTAssertTrue(rendered.contains("Synthetic recorded rejection"), "Recorded failed JSON must remain useful")
                }
            }
            let payload = try String(contentsOf: root.appendingPathComponent(phase + ".response"), encoding: .utf8)
            let argv = try String(contentsOf: root.appendingPathComponent(phase + ".argv"), encoding: .utf8)
            let expectedArguments = ["gate", "chat-check", "Fixture", "--id", "1234567890abcdef12345678", "--json"]
            XCTAssertEqual(argv.split(separator: "\n").map(String.init), expectedArguments)
            let childPIDText = try String(contentsOf: root.appendingPathComponent(phase + ".pid"), encoding: .utf8)
            let childPID = try XCTUnwrap(Int32(childPIDText.trimmingCharacters(in: .whitespacesAndNewlines)))
            guard childPID > 1 else { throw Invalid(message: "INSTRUMENT_INVALID: fake child identity") }
            let childExitText = try String(contentsOf: root.appendingPathComponent("\(childPID).exit"), encoding: .utf8)
            let childExit = try XCTUnwrap(Int(childExitText.trimmingCharacters(in: .whitespacesAndNewlines)))
            XCTAssertEqual(childExit, phase == "nonzero" ? 7 : phase == "failed" ? 1 : 0)
            observations.append(["phase": phase, "delivery": delivered().count, "accepted": accepted,
                                 "argv": argv.split(separator: "\n").map(String.init), "response": payload,
                                 "child_pid": childPID, "child_exit": childExit,
                                 "applied_message_witness": witness, "phase_witness_observed": rendered.contains(witness),
                                 "rendered_text": String(rendered.prefix(8192))])
        }
        XCTAssertEqual(delivered(), ["chat-debrief:debrief:0", "chat-check:healthy:0", "chat-check:nonzero:7",
                                     "chat-check:failed:1", "chat-check:invalid:0"])
        let debriefPIDText = try String(contentsOf: root.appendingPathComponent("debrief.pid"), encoding: .utf8)
        let debriefPID = try XCTUnwrap(Int32(debriefPIDText.trimmingCharacters(in: .whitespacesAndNewlines)))
        guard debriefPID > 1 else { throw Invalid(message: "INSTRUMENT_INVALID: Debrief child identity") }
        let debriefExit = try String(contentsOf: root.appendingPathComponent("\(debriefPID).exit"), encoding: .utf8)
        XCTAssertEqual(debriefExit, "0\n")
        let debriefArguments = try String(contentsOf: root.appendingPathComponent("debrief.argv"), encoding: .utf8)
        XCTAssertEqual(debriefArguments.split(separator: "\n").map(String.init),
                       ["gate", "chat-debrief", "Fixture", "--id", "1234567890abcdef12345678", "--json"])
        guard digest(try Data(contentsOf: executable)) == scriptDigest else {
            throw Invalid(message: "INSTRUMENT_INVALID: fake executable changed after delivery")
        }
        XCTAssertFalse(chat.isRunning)
        } catch {
            primaryError = error
            if let invalid = error as? Invalid { print("CHAT_CHECK_FIXTURE_FAILURE " + String(invalid.message.prefix(512))) }
        }
        // Unmount cancels publication; CommandemExec retains actual Process
        // ownership. No claim that Task.cancel kills its child. Finite shell
        // commands must exit naturally; UNKNOWN leaves every byte for caller review.
        if let window = ownedWindow { close(window) }
        if chat.isRunning { chat.stop() } // Only this fixture-owned controller.
        let closed = await observeClosure(root, expectedStarts: issued)
        let record: [String: Any] = ["scope": "mounted synthetic CLI exit contract only", "issued": issued,
            "closure_observed": closed, "fake_executable_sha256": scriptDigest, "observations": observations,
            "original_error": primaryError.map { String(describing: type(of: $0)) } ?? "none"]
        let evidence = try JSONSerialization.data(withJSONObject: record, options: [.sortedKeys, .prettyPrinted])
        try save(evidence, to: root.appendingPathComponent("EVIDENCE.json"))
        print("CHAT_CHECK_FIXTURE_EVIDENCE " + root.path)
        XCTAssertTrue(closed, "INSTRUMENT_INVALID: process closure unknown; owned output retained")
        if !closed { throw Invalid(message: "INSTRUMENT_INVALID: process closure UNKNOWN") }
        if let primaryError { throw primaryError }
    }

    /// Same owned mounted path, with Go's additive current reading opposed to
    /// retained historical evidence. Each selection requires a fresh caller root.
    func testMountedDebriefReadsCurrentGoTrustWithoutPromotingTheRecordedAttempt() async throws {
        // Explicit typed String snapshot; no getenv pointer/generic inference.
        let environment: [String: String] = ProcessInfo.processInfo.environment
        let root = try admittedOutput(environment)
        let suite = "commandem-chat-check-exit-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let priorDefaults = TestPrefsOverride.active
        let priorJournal = InteractionEventJournal.pathOverride
        let supportKeys: [String] = ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"]
        let priorEnvironment: [(String, String?)] = supportKeys.map { key in (key, environment[key]) }
        defer {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = priorJournal
            InteractionEventJournal.resetForTesting()
            TestPrefsOverride.active = priorDefaults
            defaults.removePersistentDomain(forName: suite)
            for (key, value) in priorEnvironment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
        }
        let state = root.appendingPathComponent("state", isDirectory: true)
        try FileManager.default.createDirectory(at: state, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        TestPrefsOverride.active = defaults
        for key in supportKeys { setenv(key, state.path, 1) }
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
        InteractionEventJournal.resetForTesting()
        let chat = CommandemChat()
        chat.checkScopeID = "1234567890abcdef12345678" // Explicit synthetic attached-scope boundary.
        let executable = root.appendingPathComponent("fake-commandem")
        let phaseFile = root.appendingPathComponent("phase")
        let calls = root.appendingPathComponent("calls")
        var issued = 0
        var ownedWindow: NSWindow?
        var primaryError: Error?
        var observations: [[String: Any]] = []
        do {
            let scope: [String: Any] = ["id":"1234567890abcdef12345678", "workspace":"/synthetic-isolated-workspace",
                "mission_ref":"Fixture@m-12345678", "provider":"codex", "account":"default", "session_id":"synthetic-session"]
            for (phase, state, label, latestState, latestLabel) in [
                ("bound", "verified", "Verified by check", "verified", "Verified by check"),
                ("edited", "record_untrusted", "Check record cannot be trusted", "verified", "Verified by check"),
                ("restored", "verified", "Verified by check", "verified", "Verified by check"),
                ("newer-problem", "tampered", "Check was tampered with", "tampered", "Check was tampered with")] {
                let latest: [String: Any] = ["id":"historical-1", "status":latestState == "tampered" ? "failed" : "unverified",
                    "reason":"A retained synthetic attempt; not a live provider check.", "subject_kind":"chat",
                    "trust_state":latestState, "trust_label":latestLabel, "known_by":"Synthetic recorded evidence."]
                let payload: [String: Any] = ["status":phase == "newer-problem" ? "failed" : "unverified", "scope":scope,
                    "checks":1, "latest_check":latest,
                    "trust":["trust_state":state, "trust_label":label, "known_by":"Synthetic current binding: " + phase],
                    "limitations":["CURRENT_TRUST_PHASE_" + phase]]
                try save(JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys]),
                         to: root.appendingPathComponent("payload-" + phase + ".json"))
            }
            func quote(_ value: String) -> String { "'" + value.replacingOccurrences(of: "'", with: "'\\''") + "'" }
            let script = #"""
            #!/bin/sh
            set -eu
            umask 077
            fixture=__ROOT__
            id=$$
            printf '%s\n' started > "$fixture/$id.started"
            trap 'rc=$?; printf "%s\n" "$rc" > "$fixture/$id.exit"' EXIT
            [ "$#" -eq 6 ] && [ "$1" = gate ] && [ "$3" = Fixture ] && [ "$4" = --id ] && [ "$5" = 1234567890abcdef12345678 ] && [ "$6" = --json ] || exit 91
            case "$2" in
            chat-debrief)
              IFS= read -r phase < "$fixture/phase"
              printf '%s\n' "$2:$phase" >> "$fixture/calls"
              /bin/cat "$fixture/payload-$phase.json" ;;
            chat-check)
              printf '%s\n' "$2:unapproved" >> "$fixture/calls"
              printf '%s\n' '{"id":"unapproved","status":"unverified","reason":"CURRENT_TRUST_UNAPPROVED_CHECK","subject_kind":"chat","trust_state":"verified","trust_label":"Verified by check","known_by":"Synthetic red on base and green on work."}' ;;
            *) exit 93 ;;
            esac
            """#.replacingOccurrences(of: "__ROOT__", with: quote(root.path))
            try save(Data(script.utf8), to: executable)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
            let scriptHash = digest(Data(script.utf8))
            try save(Data("bound\n".utf8), to: phaseFile)
            let (window, _) = try mount(AnyView(ChatChecksPane(commandemPath: executable.path, project: "Fixture",
                provider: "codex", account: "default", chat: chat, ephemeral: false,
                adopt: { _ in XCTFail("INSTRUMENT_INVALID: no scope should be created") }).defaultAppStorage(defaults)),
                width: 600, height: 420, dark: false)
            ownedWindow = window
            func delivered() -> [String] {
                ((try? String(contentsOf: calls, encoding: .utf8)) ?? "").split(separator: "\n").map(String.init)
            }
            for (phase, expected) in [("bound", "Verified by check"), ("edited", "Check record cannot be trusted"),
                                       ("restored", "Verified by check"), ("newer-problem", "Check was tampered with")] {
                guard digest(try Data(contentsOf: executable)) == scriptHash else { throw Invalid(message: "INSTRUMENT_INVALID: executable changed") }
                try (phase + "\n").write(to: phaseFile, atomically: true, encoding: .utf8)
                try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: phaseFile.path)
                if phase == "bound" {
                    try await until("initial Debrief affordance") { try find(window, title: "Read this chat's Debrief") != nil }
                    try press(XCTUnwrap(find(window, title: "Read this chat's Debrief")))
                } else {
                    try press(XCTUnwrap(find(window, identifier: "chat.check.debrief")))
                }
                issued += 1
                var applied: String?
                try await until("current Go reading " + phase + " delivered") {
                    let text = try shown(window)
                    guard let button = try find(window, identifier: "chat.check.debrief"), enabled(button),
                          delivered().count == issued, text.contains("CURRENT_TRUST_PHASE_" + phase) else { return false }
                    applied = text
                    return true
                }
                let text = try XCTUnwrap(applied)
                XCTAssertTrue(text.contains(expected), "CURRENT_GO_READING_NOT_SHOWN: " + phase)
                if phase == "edited" || phase == "newer-problem" {
                    XCTAssertFalse(text.contains("Verified by check"), "HISTORICAL_ATTEMPT_PROMOTED: " + phase)
                }
                observations.append(["phase":phase, "text":String(text.prefix(8192)), "delivery_count":delivered().count])
                if phase == "bound" {
                    try press(XCTUnwrap(find(window, identifier: "chat.check.run")))
                    issued += 1
                    try await until("unapproved successful CLI reading delivered") {
                        let text = try shown(window)
                        guard let button = try find(window, identifier: "chat.check.run"), enabled(button),
                              delivered().count == issued, text.contains("CURRENT_TRUST_UNAPPROVED_CHECK") else { return false }
                        XCTAssertTrue(text.contains("Verified by check"))
                        return true
                    }
                }
            }
            XCTAssertEqual(delivered(), ["chat-debrief:bound", "chat-check:unapproved", "chat-debrief:edited",
                                          "chat-debrief:restored", "chat-debrief:newer-problem"])
            XCTAssertFalse(chat.isRunning)
        } catch { primaryError = error }
        if let window = ownedWindow { close(window) }
        if chat.isRunning { chat.stop() }
        let closed = await observeClosure(root, expectedStarts: issued)
        let report: [String: Any] = ["issued":issued, "closure_observed":closed, "observations":observations,
                                   "original_error":primaryError.map { String(describing: type(of: $0)) } ?? "none"]
        try save(JSONSerialization.data(withJSONObject: report, options: [.sortedKeys, .prettyPrinted]),
                 to: root.appendingPathComponent("CURRENT_TRUST_EVIDENCE.json"))
        XCTAssertTrue(closed, "INSTRUMENT_INVALID: owned child closure unknown")
        if !closed { throw Invalid(message: "INSTRUMENT_INVALID: owned child closure unknown") }
        if let primaryError { throw primaryError }
    }
}
