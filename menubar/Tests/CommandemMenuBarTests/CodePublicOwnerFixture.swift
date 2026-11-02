import AppKit
import CryptoKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mounted canonical-header contracts only; no native text selection/menu claim.
@MainActor
class CodePublicOwnerFixture: XCTestCase {
    enum Invalid: Error { case fixture }
    static let code = "let sentinel = 7\nprint(sentinel)"
    static let actionIDs = ["code.context.copyCode", "code.context.expandCode"]
    @MainActor final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    @MainActor final class Model: ObservableObject {
        @Published var code: String
        @Published var codePresent = true
        init(code: String) { self.code = code }
    }
    @MainActor struct Root: View {
        @ObservedObject var model: Model
        let context: CodeContextMenu.TestContext
        var body: some View {
            Group {
                if model.codePresent {
                    MarkdownText.CodeBlockView.testing(code: model.code, language: "swift", context: context)
                }
            }
            .frame(width: 620, height: 220, alignment: .topLeading)
        }
    }
    @MainActor struct Owner {
        let root: NSView
        let text: NSView
        let window: Window
        let snapshot: CodeContextMenu.Snapshot
        let physicalViewCount: Int
    }
    func need(_ value: @autoclosure () -> Bool, _ reason: String) throws {
        guard value() else { XCTFail("INSTRUMENT_INVALID: " + reason); throw Invalid.fixture }
    }
    func wait(_ condition: () -> Bool) throws {
        for _ in 0..<20 {
            if condition() { return }
            RunLoop.main.run(until: Date().addingTimeInterval(0.025))
        }
        try need(condition(), "bounded actual owner/state receipt not delivered")
    }
    private func views(_ root: NSView) -> (items: [NSView], truncated: Bool) {
        var queue: [(NSView, Int)] = [(root, 0)]
        var index = 0; var result: [NSView] = []; var truncated = false
        while index < queue.count {
            let (view, depth) = queue[index]; index += 1; result.append(view)
            let children = view.subviews
            if depth >= 12 { truncated = truncated || !children.isEmpty; continue }
            if children.count > 64 { truncated = true }
            for child in children.prefix(64) {
                if queue.count >= 128 { truncated = true; break }
                queue.append((child, depth + 1))
            }
        }
        return (result, truncated)
    }
    func publicCode(_ view: NSView) -> String? {
        guard let ax = view as? any NSAccessibilityProtocol,
              ax.accessibilityRole()?.rawValue == "AXStaticText" else { return nil }
        return ax.accessibilityValue() as? String
    }
    private func syntheticTheme() -> LoadedTheme {
        let syntax = SyntaxColors(comment: "#777777", string: "#777777", keyword: "#777777",
                                  number: "#777777", function: "#777777", type: "#777777",
                                  variable: "#777777", constant: "#777777")
        return LoadedTheme(name: "fixture", appearance: "dark", background: "#111111",
                           foreground: "#eeeeee", accent: "#777777", editorBackground: "#111111",
                           editorForeground: "#eeeeee", terminalBackground: "#111111",
                           terminalForeground: "#eeeeee", ansi: Array(repeating: "#777777", count: 16),
                           status: nil, syntax: syntax, surfaces: nil, chrome: nil)
    }
    func withOwner(_ model: Model, context: CodeContextMenu.TestContext,
                   _ body: (Owner) throws -> Void) throws {
        _ = NSApplication.shared
        let previous = ThemeStore.verificationOverride
        ThemeStore.verificationOverride = syntheticTheme()
        defer { ThemeStore.verificationOverride = previous }
        let host = NSHostingView(rootView: Root(model: model, context: context))
        host.frame = NSRect(x: 0, y: 0, width: 620, height: 220)
        let window = Window(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host; window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        var matches: [NSView] = []
        var physical: [NSView] = []
        var truncated = false
        for _ in 0..<10 {
            host.layoutSubtreeIfNeeded()
            let census = views(host); physical = census.items; truncated = census.truncated
            matches = physical.filter { publicCode($0) == model.code }
            if !truncated && matches.count == 1 && context.probe.latest?.registration != nil { break }
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
        }
        try need(!truncated && matches.count == 1, "exact one public synthetic AXStaticText in bounded owned real Code root")
        let text = try XCTUnwrap(matches.first)
        let mounts = physical.compactMap { $0 as? CodeContextMenu.Host }
        let snapshot = try XCTUnwrap(context.probe.latest)
        try need(window.contentView === host && host.window === window && text.window === window,
                 "public code must belong to this exact private root/window")
        try need(mounts.count == 1 && mounts.first === snapshot.host && snapshot.host.window === window
                 && !snapshot.host.retired && snapshot.registration != nil && snapshot.lifetime != nil
                 && snapshot.host.lifetime === snapshot.lifetime, "actual current attached CodeMount registration")
        try need(!window.isKeyWindow && !window.isMainWindow && host.bounds.width > 0 && host.bounds.height > 0
                 && host.bounds.width.isFinite && host.bounds.height.isFinite, "owned nonkey/nonmain finite host")
        try emit(["phase": "ownerHealthy", "ownedViews": physical.count, "exactPublicCodeCount": matches.count,
                  "publicRole": "AXStaticText", "utf16Length": model.code.utf16.count,
                  "codeSHA256": SHA256.hash(data: Data(model.code.utf8)).map { String(format: "%02x", $0) }.joined(),
                  "currentMount": true, "nonkeyNonmain": true])
        try body(.init(root: host, text: text, window: window, snapshot: snapshot, physicalViewCount: physical.count))
    }
    func adapter(_ entries: [ContextMenuEntry<CodeContextMenu.Action>]) throws -> NSMenu {
        let menu = ContextMenuPresentation.nativeMenu(entries)
        try need(menu.items.compactMap { $0.identifier?.rawValue } == Self.actionIDs,
                 "exact2 canonical action IDs")
        try need(menu.items.map(\.title) == ["Copy Code", "Expand Code"]
                 && menu.items.allSatisfy { $0.isEnabled && $0.target != nil && $0.action != nil },
                 "exact labels and real enabled shared adapter target/action")
        return menu
    }
    func sendCopy(_ menu: NSMenu) throws {
        let positions = menu.items.indices.filter { menu.items[$0].identifier?.rawValue == Self.actionIDs[0] }
        try need(positions.count == 1, "unique enabled canonical Copy target")
        let index = try XCTUnwrap(positions.first)
        try need(menu.items[index].isEnabled && menu.items[index].target != nil && menu.items[index].action != nil,
                 "actual native adapter command target/selector")
        menu.performActionForItem(at: index)
    }
    func emit(_ fields: [String: Any]) throws {
        var values = fields; values["schema"] = 1
        var data = Data("CODE_PUBLIC_OWNER_CONTRACT ".utf8)
        data.append(try JSONSerialization.data(withJSONObject: values, options: [.sortedKeys]))
        data.append(0x0a); try FileHandle.standardOutput.write(contentsOf: data)
    }
    func proveFreshCopy(_ phase: String) throws {
        let board = NSPasteboard.withUniqueName(); defer { board.releaseGlobally() }
        board.clearContents(); try need(board.setString("fresh-owner-sentinel", forType: .string), "private sentinel")
        let probe = CodeContextMenu.Probe()
        let model = Model(code: Self.code)
        try withOwner(model, context: .init(pasteboard: board, probe: probe)) { owner in
            let lifetime = try XCTUnwrap(owner.snapshot.lifetime)
            let first = try adapter(lifetime.entries); _ = try adapter(lifetime.entries)
            try need(board.string(forType: .string) == "fresh-owner-sentinel"
                     && owner.snapshot.observation == .init(copied: false, copyFailed: false, expanded: false),
                     "fresh construction leaves real private destination/state unchanged")
            try sendCopy(first)
            try need(board.string(forType: .string)?.data(using: .utf8) == Self.code.data(using: .utf8),
                     "actual canonical owner writes exact whole-code private bytes")
            XCTAssertNotEqual(board.string(forType: .string), "fresh-owner-sentinel")
            try wait { probe.latest?.observation.copied == true }
            try need(probe.latest?.observation.copyFailed == false && probe.latest?.observation.expanded == false,
                     "real Copy state, no Expand side effect")
            try emit(["phase": phase, "privateWholeCopy": true, "realCopiedState": true,
                      "copyFailed": false, "expanded": false])
        }
    }
}
