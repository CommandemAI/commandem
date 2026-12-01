import AppKit
import Foundation
import SwiftUI

/// Fixture-only verification of the real window's preview Close action.
/// Opening uses the normal request mailbox; closing sends mouse events to the
/// rendered button in this process. A missing target is never a helper-call pass.
@MainActor
enum PreviewReturnVerification {
    nonisolated static var enabled: Bool {
        let environment = ProcessInfo.processInfo.environment
        return LiveSnapshot.enabled && LiveSoak.enabled
            && environment["COMMANDEM_PREVIEW_RETURN_ONLY"] == "1"
            && !(environment["COMMANDEM_SUPPORT_DIR"] ?? "").isEmpty
    }

    private struct State: Codable, Equatable {
        var selection: String
        var secondary: String
        var visible: Bool
        var follows: Bool
        var companionHidden: Bool
        var durableSecondary: String
        var primaryTab: String
        var secondaryTab: String
        var secondaryAgent: String
        var secondaryModel: String
        var secondaryChatIdentity: String

        enum CodingKeys: String, CodingKey {
            case selection, secondary, visible, follows
            case companionHidden = "companion_hidden"
            case durableSecondary = "durable_secondary"
            case primaryTab = "primary_tab"
            case secondaryTab = "secondary_tab"
            case secondaryAgent = "secondary_agent"
            case secondaryModel = "secondary_model"
            case secondaryChatIdentity = "secondary_chat_identity"
        }
    }

    private struct Verdict: Codable {
        let schema = "commandem.preview-return-verification/2"
        var status: String
        var detail: String
        var actualMousePresses: Int
        let interaction = "NSEvent mouse down/up through NSWindow.sendEvent at the rendered Close file pane button"
        var states: [String: State]
        var assertions: [String: Bool]
        let limitations = [
            "Provider processes are suppressed by the existing SOAK guard.",
            "Window captures may use cacheDisplay, which can omit composited sidebar surfaces.",
        ]
    }

    private enum Failure: Error {
        case blocked(String)
        case failed(String)

        var status: String {
            switch self {
            case .blocked: return "BLOCKED"
            case .failed: return "FAIL"
            }
        }

        var detail: String {
            switch self {
            case .blocked(let message), .failed(let message): return message
            }
        }
    }

    private static var states: [String: State] = [:]
    private static var assertions: [String: Bool] = [:]
    private static var actualMousePresses = 0
    private static let closeButtonProbes = NSHashTable<PreviewReturnCloseButtonProbe.FrameView>.weakObjects()

    fileprivate static func registerCloseButtonProbe(_ view: PreviewReturnCloseButtonProbe.FrameView) {
        guard enabled else { return }
        closeButtonProbes.add(view)
    }

    static func run(model: CommandemModel) async {
        guard enabled, let directory = LiveSnapshot.dir else { return }
        let output = URL(fileURLWithPath: directory, isDirectory: true)
        do {
            try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
            try seedProjects(model: model)
            await settle(1)
            guard let selected = mainWindow() else { throw Failure.blocked("No fixture document window.") }
            let windows = NSApp.windows.filter { $0.isVisible && !($0 is NSPanel)
                && ($0.contentView?.bounds.width ?? 0) > 500
                && ($0.contentView?.bounds.height ?? 0) > 300 }
            log("Fixture document windows: \(windows.map(\.windowNumber)); selected \(selected.windowNumber).")
            for window in windows where window !== selected { window.close() }
            selected.requestFocus(.makeKeyAndOrderFront, because: "restore-preview-window")
            await settle(0.5)

            let pinned = try await exercise(model: model, setup: "explicit", name: "explicit")
            _ = try await exercise(model: model, setup: "explicit", name: "nested", nested: true)
            _ = try await exercise(model: model, setup: "explicit", name: "pinned-switch", switchProject: true)
            _ = try await exercise(model: model, setup: "following", name: "following-switch",
                                   switchProject: true, followingDestination: pinned)
            _ = try await exercise(model: model, setup: "companion", name: "companion")
            _ = try await exercise(model: model, setup: "hidden", name: "hidden")

            try await command("previewFixture:explicit", model: model)
            _ = try await record("hide-before", model: model)
            try capture("preview-hide-01-before")
            try await open("docs/report.md", model: model)
            _ = try await record("hide-open", model: model)
            try capture("preview-hide-02-open")
            try await command("previewFixture:hide", model: model)
            let hidden = try await record("hide-after", model: model)
            try require(hidden.secondary.isEmpty && !hidden.visible && hidden.companionHidden
                        && hidden.durableSecondary.isEmpty, "Whole-pane hide did not close the slot.")
            assertions["deliberate_hide_closes_slot"] = true
            try capture("preview-hide-03-after")
            _ = try await exercise(model: model, setup: "following", name: "reopen-after-hide")

            try write(Verdict(status: "PASS", detail: "All preview returns used mouse presses on the rendered Close file pane button.",
                              actualMousePresses: actualMousePresses, states: states, assertions: assertions),
                      to: output.appendingPathComponent("preview-verification.json"))
            log("PASS: \(actualMousePresses) real close-button mouse presses; evidence: \(output.path)")
            exit(0)
        } catch {
            let failure = error as? Failure ?? .blocked("Harness error: \(error.localizedDescription)")
            try? write(Verdict(status: failure.status, detail: failure.detail,
                               actualMousePresses: actualMousePresses, states: states, assertions: assertions),
                       to: output.appendingPathComponent("preview-verification.json"))
            log("\(failure.status): \(failure.detail); evidence: \(output.path)")
            exit(failure.status == "BLOCKED" ? 2 : 1)
        }
    }

    private static func seedProjects(model: CommandemModel) throws {
        guard let support = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"] else {
            throw Failure.blocked("The fixture support directory is unavailable.")
        }
        LiveSoak.claimPreviewFixtureProjects()
        let fixtures = URL(fileURLWithPath: support, isDirectory: true)
            .appendingPathComponent("preview-fixtures", isDirectory: true)
        var projects: [[String: Any]] = []
        for (name, slug) in [("Preview A", "preview-a"), ("Preview B", "preview-b")] {
            let directory = fixtures.appendingPathComponent(slug, isDirectory: true)
            let documents = directory.appendingPathComponent("docs", isDirectory: true)
            try FileManager.default.createDirectory(at: documents, withIntermediateDirectories: true)
            try "name = \"\(name)\"\n".write(to: directory.appendingPathComponent("commandem.toml"),
                                             atomically: true, encoding: .utf8)
            try "# Recovery report\n\nA local preview fixture.\n\n[Another report](another.md)\n"
                .write(to: documents.appendingPathComponent("report.md"), atomically: true, encoding: .utf8)
            try "# Another report\n\nThe second local preview fixture.\n"
                .write(to: documents.appendingPathComponent("another.md"), atomically: true, encoding: .utf8)
            projects.append(["name": name, "working_dir": directory.path,
                             "bucket": "active", "check_ok": true])
        }
        let data = try JSONSerialization.data(withJSONObject: projects)
        model.commandemPath = "/usr/bin/false"
        model.projects = try JSONDecoder().decode([CommandemProject].self, from: data)
    }

    /// A nested file replaces the current preview but retains the first origin.
    /// Following uses the destination's own state, captured by the pinned-B arm.
    private static func exercise(model: CommandemModel, setup: String, name: String,
                                 nested: Bool = false, switchProject: Bool = false,
                                 followingDestination: State? = nil) async throws -> State {
        try await command("previewFixture:\(setup)", model: model)
        let before = try await record("\(name)-before", model: model)
        try validateSetup(before, setup: setup)
        try capture("preview-\(name)-01-before")
        try await open("docs/report.md", model: model)
        let opened = try await record("\(name)-open", model: model)
        try require(opened.secondary == PaneContent.file("Preview A", "docs/report.md").encoded
                    && opened.visible, "\(name): the normal file request did not display its preview.")
        assertions["\(name)_request_delivered"] = true
        try capture("preview-\(name)-02-open")
        if nested {
            try await open("docs/another.md", model: model)
            let next = try await record("\(name)-nested", model: model)
            try require(next.secondary == PaneContent.file("Preview A", "docs/another.md").encoded,
                        "Nested file request did not replace the preview.")
            try capture("preview-\(name)-02b-nested")
        }

        var expected = before
        if switchProject {
            try await command("previewFixture:selectB", model: model)
            let selected = try await record("\(name)-selected", model: model)
            try require(selected.selection == "Preview B", "The project-switch request was not delivered.")
            expected.selection = "Preview B"
            expected.primaryTab = selected.primaryTab
            if let destination = followingDestination {
                expected.secondary = PaneContent.project("Preview B").encoded
                expected.durableSecondary = expected.secondary
                expected.secondaryTab = destination.secondaryTab
                expected.secondaryAgent = destination.secondaryAgent
                expected.secondaryModel = destination.secondaryModel
                expected.secondaryChatIdentity = destination.secondaryChatIdentity
            }
            try capture("preview-\(name)-02c-selection")
        }
        try await pressCloseFileButton()
        let after = try await record("\(name)-after", model: model)
        let activePreview = PaneContent.file("Preview A", nested ? "docs/another.md" : "docs/report.md").encoded
        guard after.secondary != activePreview else {
            throw Failure.blocked("\(name): mouse events did not consume the rendered Close file pane button; the preview is still active.")
        }
        assertions["\(name)_button_action_delivered"] = true
        if after != expected {
            try write(expected, to: URL(fileURLWithPath: LiveSnapshot.dir!)
                .appendingPathComponent("\(name)-expected.json"))
            throw Failure.failed("\(name): preview close did not restore content, visibility, follow/hidden state, durable layout, tabs, model and chat identity.")
        }
        assertions["\(name)_exact_return"] = true
        try capture("preview-\(name)-03-after")
        return before
    }

    private static func validateSetup(_ state: State, setup: String) throws {
        let project = setup == "explicit" ? "Preview B" : "Preview A"
        switch setup {
        case "explicit", "following":
            guard state.selection == "Preview A", state.secondary == PaneContent.project(project).encoded,
                  state.visible, state.follows == (setup == "following"),
                  !state.secondaryTab.isEmpty, !state.secondaryAgent.isEmpty,
                  !state.secondaryModel.isEmpty, !state.secondaryChatIdentity.isEmpty else {
                throw Failure.blocked("\(setup): fixture did not establish an observable independent project/chat pane.")
            }
        case "companion":
            guard state.secondary.isEmpty, state.visible, !state.companionHidden else {
                throw Failure.blocked("Companion fixture did not establish the implicit visible companion.")
            }
        case "hidden":
            guard state.secondary.isEmpty, !state.visible, state.companionHidden else {
                throw Failure.blocked("Hidden fixture did not establish a closed secondary slot.")
            }
        default: throw Failure.blocked("Unknown fixture setup.")
        }
    }

    private static func open(_ path: String, model: CommandemModel) async throws {
        model.openFileRequest = FileOpenRequest(project: "Preview A", relativePath: path)
        for _ in 0..<80 {
            if model.openFileRequest == nil { await settle(0.3); return }
            await settle(0.025)
        }
        throw Failure.blocked("The window did not consume its file request mailbox.")
    }

    private static func command(_ value: String, model: CommandemModel) async throws {
        model.queueWindowCommand(value, because: "preview-return-probe")
        for _ in 0..<80 {
            if model.pendingWindowCommand == nil { await settle(0.3); return }
            await settle(0.025)
        }
        throw Failure.blocked("The window did not consume \(value).")
    }

    private static func record(_ name: String, model: CommandemModel) async throws -> State {
        let path = URL(fileURLWithPath: LiveSnapshot.dir!).appendingPathComponent("preview-state.json")
        if FileManager.default.fileExists(atPath: path.path) { try FileManager.default.removeItem(at: path) }
        try await command("previewFixture:record", model: model)
        guard FileManager.default.fileExists(atPath: path.path) else {
            throw Failure.blocked("The window did not write a fresh preview-state.json receipt.")
        }
        let state = try JSONDecoder().decode(State.self, from: Data(contentsOf: path))
        states[name] = state
        try write(state, to: path.deletingLastPathComponent().appendingPathComponent("\(name)-state.json"))
        return state
    }

    private static func pressCloseFileButton() async throws {
        for _ in 0..<80 {
            if let window = mainWindow(), let probe = closeButtonProbes.allObjects.first(where: {
                $0.window === window && !$0.isHidden && $0.bounds.width > 4 && $0.bounds.height > 4
            }) {
                let point = probe.convert(NSPoint(x: probe.bounds.midX, y: probe.bounds.midY), to: nil)
                let time = ProcessInfo.processInfo.systemUptime
                guard let down = NSEvent.mouseEvent(with: .leftMouseDown, location: point,
                    modifierFlags: [], timestamp: time, windowNumber: window.windowNumber,
                    context: nil, eventNumber: 0, clickCount: 1, pressure: 1),
                      let up = NSEvent.mouseEvent(with: .leftMouseUp, location: point,
                    modifierFlags: [], timestamp: time + 0.01, windowNumber: window.windowNumber,
                    context: nil, eventNumber: 1, clickCount: 1, pressure: 0) else {
                    throw Failure.blocked("Could not construct the real close-button mouse events.")
                }
                log("Sending Close file pane mouse press at window point \(point), button bounds \(probe.bounds).")
                window.sendEvent(down)
                window.sendEvent(up)
                actualMousePresses += 1
                await settle(0.4)
                return
            }
            await settle(0.05)
        }
        let geometry = closeButtonProbes.allObjects.map {
            "bounds=\($0.bounds), window=\($0.window?.windowNumber ?? -1), hidden=\($0.isHidden)"
        }.joined(separator: "; ")
        throw Failure.blocked("The rendered Close file pane button has no usable frame probe (\(geometry)); no substitute close command was used.")
    }

    private static func mainWindow() -> NSWindow? {
        NSApp.windows.first { $0.isVisible && !($0 is NSPanel)
            && ($0.contentView?.bounds.width ?? 0) > 500
            && ($0.contentView?.bounds.height ?? 0) > 300 }
    }

    private static func capture(_ name: String) throws {
        LiveSnapshot.capture(name)
        let path = URL(fileURLWithPath: LiveSnapshot.dir!).appendingPathComponent("\(name).png")
        guard let size = try? path.resourceValues(forKeys: [.fileSizeKey]).fileSize, size > 0 else {
            throw Failure.blocked("The real window capture was not retained: \(name).")
        }
    }

    private static func require(_ condition: Bool, _ detail: String) throws {
        if !condition { throw Failure.failed(detail) }
    }

    private static func write<T: Encodable>(_ value: T, to path: URL) throws {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        try encoder.encode(value).write(to: path, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: path.path)
    }

    private static func settle(_ seconds: Double) async {
        try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000))
    }

    private static func log(_ message: String) {
        FileHandle.standardError.write(Data("commandem-preview-verification: \(message)\n".utf8))
    }
}

/// A geometry witness attached only to the real Button under the isolated
/// verification gate. It neither owns the Button action nor handles events.
struct PreviewReturnCloseButtonProbe: NSViewRepresentable {
    final class FrameView: NSView {
        override func hitTest(_ point: NSPoint) -> NSView? { nil }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            if window != nil { PreviewReturnVerification.registerCloseButtonProbe(self) }
        }
    }

    func makeNSView(context: Context) -> FrameView {
        let view = FrameView(frame: .zero)
        PreviewReturnVerification.registerCloseButtonProbe(view)
        return view
    }
    func updateNSView(_ view: FrameView, context: Context) {
        PreviewReturnVerification.registerCloseButtonProbe(view)
    }
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: FrameView, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 16, height: proposal.height ?? 16)
    }
}
