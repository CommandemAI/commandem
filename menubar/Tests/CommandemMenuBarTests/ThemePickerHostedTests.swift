import AppKit
import Combine
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owned windows and in-process actions only. No provider, OS input injection,
/// real theme persistence, or owner-content capture is used by this fixture.
@MainActor
final class ThemePickerHostedTests: XCTestCase {
    private final class Draft: ObservableObject {
        @Published var text = "Synthetic draft kept while comparing themes"
        var sends = 0
    }

    private struct Transcript: NSViewRepresentable {
        func makeNSView(context: Context) -> NSScrollView {
            let scroll = NSScrollView()
            scroll.setAccessibilityIdentifier("fixture.transcript")
            scroll.hasVerticalScroller = true
            scroll.drawsBackground = false
            let text = NSTextView(frame: NSRect(x: 0, y: 0, width: 680, height: 1800))
            text.string = (1...70).map { "Synthetic message \($0) — retained reading position" }.joined(separator: "\n\n")
            text.isEditable = false
            text.drawsBackground = false
            text.font = .systemFont(ofSize: 14)
            text.autoresizingMask = [.width]
            scroll.documentView = text
            return scroll
        }
        func updateNSView(_ scroll: NSScrollView, context: Context) {
            (scroll.documentView as? NSTextView)?.textColor = ThemeStore.current.flatMap { NSColor(hex: $0.foreground) } ?? .labelColor
        }
    }

    private struct Workspace: View {
        @ObservedObject var draft: Draft
        @ThemeGeneration private var revision
        private var scheme: ColorScheme? {
            if let palette = ThemeStore.current { return palette.isDark ? .dark : .light }
            return AppearanceMode(rawValue: UserDefaults.standard.string(forKey: ThemePrefs.modeKey) ?? "system")?.colorScheme
        }
        var body: some View {
            IsolatedHost(key: revision, colorScheme: scheme) {
                VStack(alignment: .leading, spacing: 12) {
                    Text("Synthetic workspace").font(.title2)
                    Text("Messages and draft remain in the same native controls.").font(.caption)
                    Transcript().frame(maxWidth: .infinity, maxHeight: .infinity)
                    ComposerField(text: $draft.text, placeholder: "Write a message", isEnabled: true,
                                  onSend: { draft.sends += 1 })
                        .frame(height: 80)
                }
                .padding(18)
                .preferredColorScheme(scheme)
                .themedForeground()
                .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
            }
        }
    }

    @MainActor private final class Repository {
        let palettes = ["a": ThemePickerHostedTests.palette("Synthetic Midnight", appearance: "dark", background: "#142033"),
                        "b": ThemePickerHostedTests.palette("Synthetic Paper", appearance: "light", background: "#F7F2E4")]
        var persisted: [String] = []
        var refuseKeep = false
        var lastToken: UUID?
        func dependencies() -> ThemePreviewSession.Dependencies {
            .init(catalog: { [self] in
                .init(choices: ["a", "b"].map { id in
                    let p = palettes[id]!
                    return .init(id: id, name: p.name, appearance: p.appearance,
                                 accent: p.accent, source: "commandem:builtin")
                }, activeID: "")
            }, palette: { [self] id in
                guard let p = palettes[id] else { throw ThemePreviewSession.Failure("Synthetic missing palette") }
                return p
            }, acquire: { [self] in
                let token = ThemeStore.acquirePreview(); lastToken = token; return token
            }, owns: { ThemeStore.ownsPreview($0) },
               preview: { ThemeStore.publishPreview($0, theme: $1) },
               release: { ThemeStore.releasePreview($0) },
               persist: { [self] token, id in
                persisted.append(id)
                if refuseKeep { throw ThemePreviewSession.Failure("Synthetic save refused; retry or cancel.") }
                // This fixture records the intended persistence operation and
                // releases the actual preview. It NEVER writes .active.
                ThemeStore.releasePreview(token)
            })
        }
    }

    private static func palette(_ name: String, appearance: String, background: String) -> LoadedTheme {
        let foreground = appearance == "dark" ? "#E3EAF5" : "#272F40"
        return LoadedTheme(name: name, appearance: appearance, background: background,
            foreground: foreground, accent: "#4C8DEA", editorBackground: background,
            editorForeground: foreground, terminalBackground: background, terminalForeground: foreground,
            ansi: Array(repeating: foreground, count: 16), status: nil,
            syntax: SyntaxColors(comment: foreground, string: foreground, keyword: foreground,
                number: foreground, function: foreground, type: foreground, variable: foreground, constant: foreground),
            surfaces: .init(base: background, surface: background, elevated: background,
                            sidebar: background, inset: background), chrome: nil)
    }

    private func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }

    private func ready(_ predicate: @escaping () -> Bool, file: StaticString = #filePath, line: UInt = #line) async throws {
        for _ in 0..<300 {
            if predicate() { return }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        XCTFail("Owned fixture did not deliver the required state within 3 seconds", file: file, line: line)
        throw ThemePreviewSession.Failure("Invalid hosted fixture readiness")
    }

    /// Fixed paint service, not an inferred-idle or timing measurement. State
    /// completion is checked separately; then each owned host gets native
    /// layout/display plus a fixed 350 ms to deliver composed pixels.
    private func settle(_ windows: [NSWindow]) async throws -> Double {
        let started = ProcessInfo.processInfo.systemUptime
        for _ in 0..<14 {
            for window in windows {
                window.orderFrontRegardless()
                window.contentView?.layoutSubtreeIfNeeded()
                window.contentView?.displayIfNeeded()
            }
            try await Task.sleep(nanoseconds: 25_000_000)
        }
        return ProcessInfo.processInfo.systemUptime - started
    }

    private func axObjects(_ root: NSView) -> [NSObject] {
        var queue: [Any] = [root], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !queue.isEmpty && seen.count < 5000 {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            if let accessible = object as? any NSAccessibilityProtocol {
                queue += accessible.accessibilityChildren() ?? []
                queue += accessible.accessibilityContents() ?? []
                queue += accessible.accessibilityChildrenInNavigationOrder() ?? []
            } else if (object as AnyObject).accessibilityRole != nil {
                queue += (object as AnyObject).accessibilityChildren?() ?? []
            } else {
                queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            }
            queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            for attribute in [NSAccessibility.Attribute.contents, .visibleChildren,
                              NSAccessibility.Attribute(rawValue: "AXChildrenInNavigationOrder")] {
                if let extra = object.accessibilityAttributeValue(attribute) as? [Any] { queue += extra }
            }
            if let view = object as? NSView { queue += view.subviews }
        }
        return result
    }

    private func axIdentifier(_ object: NSObject) -> String? {
        if let accessible = object as? any NSAccessibilityProtocol { return accessible.accessibilityIdentifier() }
        if (object as AnyObject).accessibilityIdentifier != nil {
            return (object as AnyObject).accessibilityIdentifier?()
        }
        return object.accessibilityAttributeValue(.identifier) as? String
    }

    private func ax(_ root: NSView, id: String) -> NSObject? {
        axObjects(root).first { axIdentifier($0) == id }
    }

    private func dumpAX(_ root: NSView, missing: String) {
        print("THEME_PICKER_AX_MISSING", missing)
        for object in axObjects(root).prefix(500) {
            let dynamic: AnyObject = object
            let role: String
            let label: String
            if let accessible = object as? any NSAccessibilityProtocol {
                role = accessible.accessibilityRole()?.rawValue ?? "nil"
                label = accessible.accessibilityLabel() ?? accessible.accessibilityTitle() ?? "nil"
            } else {
                role = dynamic.accessibilityRole?()?.rawValue ?? "nil"
                label = dynamic.accessibilityLabel?() ?? dynamic.accessibilityTitle?() ?? "nil"
            }
            print("THEME_PICKER_AX", NSStringFromClass(type(of: object)), axIdentifier(object) ?? "nil", role, label)
        }
    }

    private func press(_ root: NSView, id: String) async throws {
        if let window = root.window { _ = try await settle([window]) }
        do { try await ready { self.ax(root, id: id) != nil } }
        catch { dumpAX(root, missing: id); throw error }
        let target = try XCTUnwrap(ax(root, id: id), "Real AX control missing: \(id)")
        if let accessible = target as? any NSAccessibilityProtocol {
            XCTAssertTrue(accessible.isAccessibilityEnabled(), "Control must be enabled before press")
            XCTAssertTrue(accessible.accessibilityPerformPress(), "AX press must actually be delivered")
        } else {
            XCTAssertTrue((target as AnyObject).accessibilityPerformPress?() == true)
        }
    }

    private func key(_ window: NSWindow, code: UInt16, modifiers: NSEvent.ModifierFlags = []) throws -> NSEvent {
        let characters: String
        switch code { case 36: characters = "\r"; case 53: characters = "\u{1b}";
        case 123: characters = "\u{f702}"; case 124: characters = "\u{f703}"; default: characters = "x" }
        let event = try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero,
            modifierFlags: modifiers, timestamp: ProcessInfo.processInfo.systemUptime,
            windowNumber: window.windowNumber, context: nil, characters: characters,
            charactersIgnoringModifiers: characters, isARepeat: false, keyCode: code))
        XCTAssertTrue(event.window === window, "Event must be addressed to this exact owned window")
        return event
    }

    private struct Mounted {
        let window: NSWindow
        let host: NSHostingView<Workspace>
        let draft: Draft
        let editor: ComposerTextView
        let transcript: NSScrollView
        func close() {
            editor.invalidateFocusPublication()
            window.contentView = nil; window.orderOut(nil); window.close()
        }
    }

    private func mount() async throws -> Mounted {
        _ = NSApplication.shared
        let draft = Draft()
        let host = NSHostingView(rootView: Workspace(draft: draft))
        host.frame = NSRect(x: 0, y: 0, width: 760, height: 480)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.hasShadow = false
        window.animationBehavior = .none
        window.backgroundColor = .windowBackgroundColor
        window.isOpaque = true
        window.contentView = host
        window.setFrameOrigin(NSPoint(x: 80, y: 100))
        window.orderFront(nil)
        host.layoutSubtreeIfNeeded()
        try await ready { self.descendants(host).contains { $0 is ComposerTextView } }
        let editor = try XCTUnwrap(descendants(host).compactMap { $0 as? ComposerTextView }.first)
        let transcript = try XCTUnwrap(descendants(host).compactMap { $0 as? NSScrollView }
            .first { $0.accessibilityIdentifier() == "fixture.transcript" })
        editor.setSelectedRange(NSRange(location: 4, length: 7))
        transcript.contentView.scroll(to: NSPoint(x: 0, y: 360))
        transcript.reflectScrolledClipView(transcript.contentView)
        XCTAssertGreaterThan(transcript.contentView.bounds.origin.y, 0)
        _ = window.makeFirstResponder(editor)
        return .init(window: window, host: host, draft: draft, editor: editor, transcript: transcript)
    }

    private func currentMounted(_ fixture: Mounted) throws -> Mounted {
        let editors = descendants(fixture.host).compactMap { $0 as? ComposerTextView }
        let transcripts = descendants(fixture.host).compactMap { $0 as? NSScrollView }
            .filter { $0.accessibilityIdentifier() == "fixture.transcript" }
        XCTAssertEqual(editors.count, 1, "Exactly one currently mounted composer must be inspected")
        XCTAssertEqual(transcripts.count, 1, "Exactly one currently mounted transcript must be inspected")
        return .init(window: fixture.window, host: fixture.host, draft: fixture.draft,
                     editor: try XCTUnwrap(editors.first), transcript: try XCTUnwrap(transcripts.first))
    }

    private func observeCurrent(_ fixture: Mounted, stage: String) throws {
        let current = try currentMounted(fixture)
        let record: [String: Any] = ["stage": stage,
            "editor_id": String(describing: ObjectIdentifier(current.editor)),
            "transcript_id": String(describing: ObjectIdentifier(current.transcript)),
            "host_id": String(describing: ObjectIdentifier(current.host)),
            "draft": current.editor.string, "binding_draft": current.draft.text,
            "selected_range": NSStringFromRange(current.editor.selectedRange()),
            "scroll_origin": NSStringFromPoint(current.transcript.contentView.bounds.origin),
            "palette": ThemeStore.current?.name ?? "nil", "revision": ThemePreviewRevision.shared.value]
        let data = try JSONSerialization.data(withJSONObject: record, options: [.sortedKeys])
        print("THEME_HOSTED_STATE", String(decoding: data, as: UTF8.self))
    }

    private func assertPreserved(_ fixture: Mounted, offset: NSPoint, range: NSRange,
                                 file: StaticString = #filePath, line: UInt = #line) {
        do {
            let current = try currentMounted(fixture)
            XCTAssertTrue(current.editor === fixture.editor, "Currently mounted composer identity changed", file: file, line: line)
            XCTAssertTrue(current.transcript === fixture.transcript, "Currently mounted transcript identity changed", file: file, line: line)
            XCTAssertEqual(current.editor.string, "Synthetic draft kept while comparing themes", file: file, line: line)
            XCTAssertEqual(current.draft.text, current.editor.string, file: file, line: line)
            XCTAssertEqual(current.editor.selectedRange(), range, file: file, line: line)
            XCTAssertEqual(current.transcript.contentView.bounds.origin, offset, file: file, line: line)
            XCTAssertEqual(current.draft.sends, 0, file: file, line: line)
        } catch { XCTFail("Current mounted controls missing: \(error)", file: file, line: line) }
    }

    func testGenerationOnlyAndAuthoredToAuthoredIdentityControls() async throws {
        let f = try await mount(); defer { f.close() }
        let offset = f.transcript.contentView.bounds.origin, range = f.editor.selectedRange()
        try observeCurrent(f, stage: "initial")
        let token = ThemeStore.acquirePreview()
        defer { ThemeStore.releasePreview(token) }
        XCTAssertTrue(ThemeStore.ownsPreview(token))
        let unchangedPalette = ThemeStore.current
        for index in 0..<3 {
            XCTAssertTrue(ThemeStore.publishPreview(token, theme: unchangedPalette))
            _ = try await settle([f.window])
            try observeCurrent(f, stage: "generation-only-\(index)")
            assertPreserved(f, offset: offset, range: range)
        }
        XCTAssertTrue(ThemeStore.publishPreview(token, theme: Self.palette("A", appearance: "dark", background: "#142033")))
        _ = try await settle([f.window])
        try observeCurrent(f, stage: "after-first-authored")
        // Rebase observation ONLY for this opposite control. This does NOT
        // excuse a nil->authored identity failure in the independent test.
        let authored = try currentMounted(f)
        let authoredOffset = authored.transcript.contentView.bounds.origin
        let authoredRange = authored.editor.selectedRange()
        XCTAssertTrue(ThemeStore.publishPreview(token, theme: Self.palette("B", appearance: "light", background: "#F7F2E4")))
        _ = try await settle([f.window])
        try observeCurrent(f, stage: "authored-to-authored")
        assertPreserved(authored, offset: authoredOffset, range: authoredRange)
    }

    func testPanelKeyScopeCycleCancelAndIsolatedWorkspacePreservation() async throws {
        let f = try await mount(); defer { f.close() }
        let offset = f.transcript.contentView.bounds.origin, range = f.editor.selectedRange()
        let repository = Repository(), controller = ThemePickerController()
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        controller.present(session: session, owner: f.window)
        let panel = try XCTUnwrap(controller.presentedPanel)
        defer { if let token = repository.lastToken { ThemeStore.releasePreview(token) }; panel.close() }
        try await ready { session.canKeep }
        let foreign = try key(f.window, code: 53)
        XCTAssertTrue(controller.handle(foreign) === foreign)
        XCTAssertNotNil(controller.presentedPanel)
        let modified = try key(panel, code: 124, modifiers: .command)
        XCTAssertTrue(controller.handle(modified) === modified)
        XCTAssertNil(controller.handle(try key(panel, code: 124)))
        try await ready { session.selectedID == "a" && session.previewReady }
        XCTAssertEqual(ThemeStore.current?.name, "Synthetic Midnight")
        _ = try await settle([f.window, panel])
        try observeCurrent(f, stage: "panel-first-authored")
        assertPreserved(f, offset: offset, range: range)
        XCTAssertNil(controller.handle(try key(panel, code: 124)))
        try await ready { session.selectedID == "b" && session.previewReady }
        XCTAssertEqual(ThemeStore.current?.name, "Synthetic Paper")
        _ = try await settle([f.window, panel])
        try observeCurrent(f, stage: "panel-second-authored")
        assertPreserved(f, offset: offset, range: range)
        XCTAssertNil(controller.handle(try key(panel, code: 53)))
        XCTAssertNil(controller.presentedPanel)
        XCTAssertEqual(repository.persisted, [])
        _ = try await settle([f.window])
        try observeCurrent(f, stage: "panel-cancelled")
        assertPreserved(f, offset: offset, range: range)
    }

    func testRealAXKeepFailureRetryThenNativeCloseCancellation() async throws {
        let f = try await mount(); defer { f.close() }
        let repository = Repository(); repository.refuseKeep = true
        let controller = ThemePickerController(), session = ThemePreviewSession(dependencies: repository.dependencies())
        controller.present(session: session, owner: f.window)
        let panel = try XCTUnwrap(controller.presentedPanel)
        defer { if let token = repository.lastToken { ThemeStore.releasePreview(token) }; panel.close() }
        try await ready { session.canKeep }
        let content = try XCTUnwrap(panel.contentView)
        try await press(content, id: "themePicker.choice.a")
        try await ready { session.selectedID == "a" && session.canKeep }
        try await press(content, id: "themePicker.keep")
        try await ready { session.error != nil && !session.saving }
        try await ready { self.ax(content, id: "themePicker.error") != nil }
        XCTAssertNotNil(ax(content, id: "themePicker.error"))
        XCTAssertEqual(repository.persisted, ["a"])
        XCTAssertTrue(controller.presentedPanel === panel)
        repository.refuseKeep = false
        // Return uses the real panel key route; it must not reach the composer.
        XCTAssertNil(controller.handle(try key(panel, code: 36)))
        try await ready { controller.presentedPanel == nil }
        XCTAssertEqual(repository.persisted, ["a", "a"])
        XCTAssertEqual(f.draft.sends, 0)

        let next = ThemePreviewSession(dependencies: repository.dependencies())
        controller.present(session: next, owner: f.window)
        let nextPanel = try XCTUnwrap(controller.presentedPanel)
        try await ready { next.canKeep }
        nextPanel.performClose(nil)
        XCTAssertNil(controller.presentedPanel)
        XCTAssertTrue(next.closed)
        XCTAssertEqual(repository.persisted, ["a", "a"])
    }

    func testInitialPanelLayoutAndCardPublication() async throws {
        let f = try await mount(); defer { f.close() }
        let repository = Repository(), controller = ThemePickerController()
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        controller.present(session: session, owner: f.window)
        let panel = try XCTUnwrap(controller.presentedPanel)
        defer { if let token = repository.lastToken { ThemeStore.releasePreview(token) }; panel.close() }
        try await ready { session.hasCatalog && !session.loading }
        _ = try await settle([panel])
        let content = try XCTUnwrap(panel.contentView)
        if let path = ProcessInfo.processInfo.environment["COMMANDEM_THEME_PICKER_CAPTURE_DIR"] {
            let out = URL(fileURLWithPath: path).appendingPathComponent("initial-layout")
            try FileManager.default.createDirectory(at: out, withIntermediateDirectories: true)
            let graph = descendants(content).map { view -> [String: Any] in
                ["class": String(describing: type(of: view)), "frame": NSStringFromRect(view.frame),
                 "bounds": NSStringFromRect(view.bounds), "visible": NSStringFromRect(view.visibleRect),
                 "hidden": view.isHiddenOrHasHiddenAncestor]
            }
            try JSONSerialization.data(withJSONObject: graph, options: [.prettyPrinted, .sortedKeys])
                .write(to: out.appendingPathComponent("frames.json"))
            let identifier = CGWindowID(panel.windowNumber)
            var raw: [String: Any] = ["frame": NSStringFromRect(panel.frame),
                "content": NSStringFromRect(content.bounds), "scale": panel.backingScaleFactor,
                "visible": panel.isVisible, "on_active_space": panel.isOnActiveSpace]
            if let image = CGWindowListCreateImage(.null, .optionIncludingWindow, identifier,
                                                  [.boundsIgnoreFraming, .bestResolution]) {
                let rep = NSBitmapImageRep(cgImage: image)
                raw["cg_pixels"] = [image.width, image.height]
                raw["cg_opaque_fraction"] = WindowSelfCapture.opaqueSampleFraction(rep)
                if let png = rep.representation(using: .png, properties: [:]) {
                    try png.write(to: out.appendingPathComponent("raw-own-window-server.png"))
                }
            } else { raw["cg_nil"] = true }
            if let rows = CGWindowListCopyWindowInfo(.optionIncludingWindow, identifier) as? [[String: Any]] {
                raw["own_cg_rows"] = rows.filter { ($0[kCGWindowOwnerPID as String] as? Int) == Int(getpid()) }
                    .map { row in ["id": row[kCGWindowNumber as String] ?? 0,
                                   "bounds": row[kCGWindowBounds as String] ?? [:],
                                   "onscreen": row[kCGWindowIsOnscreen as String] ?? false] }
            }
            try JSONSerialization.data(withJSONObject: raw, options: [.prettyPrinted, .sortedKeys])
                .write(to: out.appendingPathComponent("raw-own-cg.json"))
            let capture = try WindowSelfCapture.captureLatest(window: panel, supportDirectory: out)
            XCTAssertEqual(capture.source, .windowServer)
            try Data(contentsOf: capture.url).write(to: out.appendingPathComponent("initial-panel.png"))
        }
        dumpAX(content, missing: "initial-observation")
        XCTAssertNotNil(ax(content, id: "themePicker.next"), "Outside-scroll accessibility positive control")
        XCTAssertNotNil(ax(content, id: "themePicker.choice.a"), "Actual visible palette card must be accessible")
    }

    func testSmallRealPanelAndWorkspaceCaptureSample() async throws {
        guard let directory = ProcessInfo.processInfo.environment["COMMANDEM_THEME_PICKER_CAPTURE_DIR"], !directory.isEmpty else {
            throw XCTSkip("Opt-in owned-window sample; no capture without an explicit evidence directory")
        }
        let output = URL(fileURLWithPath: directory, isDirectory: true)
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
        let f = try await mount(); defer { f.close() }
        let originalOffset = f.transcript.contentView.bounds.origin
        let originalRange = f.editor.selectedRange()
        let repository = Repository(), controller = ThemePickerController()
        let session = ThemePreviewSession(dependencies: repository.dependencies())
        controller.present(session: session, owner: f.window)
        let panel = try XCTUnwrap(controller.presentedPanel)
        defer { if let token = repository.lastToken { ThemeStore.releasePreview(token) }; panel.close() }
        try await ready { session.canKeep }
        try await press(try XCTUnwrap(panel.contentView), id: "themePicker.choice.a")
        try await ready { session.previewReady && ThemeStore.current?.name == "Synthetic Midnight" }
        let paintService = try await settle([f.window, panel])
        assertPreserved(f, offset: originalOffset, range: originalRange)
        try observeCurrent(f, stage: "small-sample-after-actual-AX-selection")
        // First sample is intentionally only two images. Grade them before
        // adding a larger screenshot matrix or claiming broad UI acceptance.
        var receipts: [[String: Any]] = []
        for (name, window) in [("sample-workspace", f.window), ("sample-picker", panel)] {
            window.contentView?.layoutSubtreeIfNeeded()
            let capture = try WindowSelfCapture.captureLatest(window: window,
                supportDirectory: output.appendingPathComponent(name))
            XCTAssertEqual(capture.source, .windowServer, "Offscreen fallback cannot qualify a live preview")
            guard capture.source == .windowServer else { throw ThemePreviewSession.Failure("Invalid non-WindowServer sample") }
            let bytes = try Data(contentsOf: capture.url)
            try bytes.write(to: output.appendingPathComponent(name + ".png"), options: .atomic)
            let bitmap = try ThemeCaptureRaster(data: bytes)
            let scale = window.backingScaleFactor
            // WindowServer includes the native title bar; the content view is
            // shorter for NSPanel. Compare physical window pixels with the
            // full frame rather than weakening the dimension tolerance.
            XCTAssertLessThanOrEqual(abs(Double(bitmap.width) - window.frame.width * scale), 2)
            XCTAssertLessThanOrEqual(abs(Double(bitmap.height) - window.frame.height * scale), 2)
            var sampleRGB: [Double] = []
            if name == "sample-workspace" {
                let observed = try bitmap.rgba8(x: Int(8 * scale), y: Int(8 * scale))
                let expected = try XCTUnwrap(NSColor(hex: "#142033"))
                sampleRGB = observed.prefix(3).map { Double($0) / 255.0 }
                let expectedRGB = [Double(expected.redComponent), Double(expected.greenComponent), Double(expected.blueComponent)]
                for (actual, expected) in zip(sampleRGB, expectedRGB) {
                    XCTAssertEqual(actual, expected, accuracy: 2.0 / 255.0, "Real workspace background must receive selected palette")
                }
            }
            receipts.append(["name": name, "source": capture.source.description,
                             "window_number": window.windowNumber, "png_bytes": bytes.count,
                             "pixel_size": [bitmap.width, bitmap.height], "scale": scale,
                             "fixed_paint_service_seconds": paintService, "workspace_sample_rgb": sampleRGB,
                             "frame": NSStringFromRect(window.frame), "content": NSStringFromRect(window.contentView?.bounds ?? .zero)])
        }
        assertPreserved(f, offset: originalOffset, range: originalRange)
        try observeCurrent(f, stage: "small-sample-after-both-native-captures")
        let receipt = try JSONSerialization.data(withJSONObject: receipts, options: [.prettyPrinted, .sortedKeys])
        try receipt.write(to: output.appendingPathComponent("SAMPLE.json"), options: .atomic)
    }
}
