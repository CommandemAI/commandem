// Compare actual composer and Roadmap card paint in an opt-in private window.
import AppKit
import CryptoKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ComposerRoadmapColorTests: XCTestCase {
    private struct InvalidProbe: Error, CustomStringConvertible {
        let description: String
        init(_ message: String) { description = "INVALID: " + message }
    }
    private struct ProductionComposition: View {
        let model: CommandemModel
        let chat: CommandemChat
        @AppStorage(ThemeStore.generationKey) private var generation = 0
        @AppStorage(ThemePrefs.modeKey) private var mode = "light"
        private var dark: Bool {
            _ = generation
            return ThemeStore.current?.isDark ?? (mode == "dark")
        }
        var body: some View {
            let pane = ChatPaneView(project: "Synthetic project", model: model, chat: chat,
                mode: .constant("default"), chatModel: .constant("default"),
                chatEffort: .constant("default"), chatAgent: .constant("claude"),
                chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0))
            HStack(spacing: 0) {
                VStack(spacing: 12) {
                    ProjectTabBar(chat: chat, tab: .constant(.chat))
                    ChatTabStrip(items: [
                        .init(id: 0, title: "Review", agent: "claude", busy: false),
                        .init(id: 1, title: "Notes", agent: "codex", busy: false)
                    ], selected: 0, onSelect: { _ in }, onClose: { _ in }, onAdd: {})
                    Spacer(minLength: 12)
                    // Actual production computed content. The owning pane is
                    // not mounted: no pane body/onAppear/provider lifecycle.
                    pane.composerBox
                }.padding(12).frame(width: 620)
                Divider()
                VStack(alignment: .leading, spacing: 14) {
                    Label("Roadmap", systemImage: "map").font(.headline)
                    RoadmapView(project: "Synthetic project", model: model)
                        .healthStrip(HealthSummary(passed: 1, total: 1, failing: []))
                    Spacer()
                }.padding(14).frame(width: 520)
            }
            .frame(width: 1141, height: 620)
            // Exact real detailPanes roles, not a fabricated comparison card.
            .themedSurface(.base, fallback: Color.clear)
            .background(Color(nsColor: .windowBackgroundColor))
            .themedForeground()
            .preferredColorScheme(dark ? .dark : .light)
            .environment(\.accessibilityEnabled, true)
        }
    }
    private struct Ready {
        let composer: NSRect       // canonical lower-left window coordinates
        let health: NSRect
        let editor: ComposerTextView
        let editorRect: NSRect
        let tracks: [ToolbarGlassTrackView]
    }
    private struct Sample {
        let name: String
        let deltas: [Double]        // RGB8 maximum channel difference per pair
    }
    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }
    // This is the actual hosted NSAccessibility tree, following the existing
    // DesktopGestureHostedTests traversal. No AXUIElement/process-wide access.
    private func accessibilityObject(_ identifier: String, in root: NSView) -> NSObject? {
        var queue: [Any] = [root], seen = Set<ObjectIdentifier>()
        var visited = 0
        while !queue.isEmpty && visited < 5000 {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            visited += 1
            if let accessible = object as? any NSAccessibilityProtocol {
                if accessible.accessibilityIdentifier() == identifier { return object }
                queue += accessible.accessibilityChildren() ?? []
            } else if (object as AnyObject).accessibilityRole != nil {
                let dynamic: AnyObject = object
                if dynamic.accessibilityIdentifier?() == identifier { return object }
                queue += dynamic.accessibilityChildren?() ?? []
            } else {
                if object.accessibilityAttributeValue(.identifier) as? String == identifier { return object }
                queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            }
            if let view = object as? NSView { queue += view.subviews }
        }
        return nil
    }
    private func accessibilityFrame(_ object: NSObject) -> NSRect? {
        if let accessible = object as? any NSAccessibilityProtocol {
            return accessible.accessibilityFrame()
        }
        if (object as AnyObject).accessibilityFrame != nil {
            let dynamic: AnyObject = object
            return dynamic.accessibilityFrame?()
        }
        guard let position = object.accessibilityAttributeValue(.position) as? NSValue,
              let size = object.accessibilityAttributeValue(.size) as? NSValue else { return nil }
        return NSRect(origin: position.pointValue, size: size.sizeValue)
    }
    private func finite(_ rect: NSRect) -> Bool {
        [rect.minX, rect.minY, rect.width, rect.height].allSatisfy { $0.isFinite }
            && rect.width > 0 && rect.height > 0
    }
    private func observe(window: NSWindow, host: NSView) -> Ready? {
        guard let composerObject = accessibilityObject("chat.composer.surface", in: host),
              let healthObject = accessibilityObject("roadmap.health.surface", in: host),
              let composerScreen = accessibilityFrame(composerObject),
              let healthScreen = accessibilityFrame(healthObject),
              finite(composerScreen), finite(healthScreen) else { return nil }
        let composer = window.convertFromScreen(composerScreen)
        let health = window.convertFromScreen(healthScreen)
        let all = descendants(host)
        let editors = all.compactMap { $0 as? ComposerTextView }
        let projectBars = all.compactMap { $0 as? ProjectGroupChipBarView }
        let chatBars = all.compactMap { $0 as? ChatTabBarView }
        let tracks = all.compactMap { $0 as? ToolbarGlassTrackView }
        guard editors.count == 1, projectBars.count == 1, chatBars.count == 1,
              (2...3).contains(tracks.count), let editor = editors.first,
              !editor.isHiddenOrHasHiddenAncestor, editor.string.isEmpty,
              editor.accessibilityLabel() == "Message" else { return nil }
        let editorRect = editor.convert(editor.bounds, to: nil)
        let contentRect = host.convert(host.bounds, to: nil)
        guard finite(editorRect), composer.width > 160, composer.height > 30,
              health.width > 160, health.height > 25,
              contentRect.insetBy(dx: -0.5, dy: -0.5).contains(composer),
              contentRect.insetBy(dx: -0.5, dy: -0.5).contains(health),
              composer.insetBy(dx: -0.5, dy: -0.5).contains(editorRect) else { return nil }
        return Ready(composer: composer, health: health, editor: editor,
                     editorRect: editorRect, tracks: tracks)
    }
    private func ready(window: NSWindow, host: NSView, output: URL, name: String) throws -> Ready {
        let started = Date(), deadline = started.addingTimeInterval(5)
        var priorSignature: String?, repeats = 0
        while Date() < deadline {
            host.layoutSubtreeIfNeeded()
            window.displayIfNeeded()
            if let result = observe(window: window, host: host) {
                let signature = NSStringFromRect(result.composer) + NSStringFromRect(result.health)
                    + NSStringFromRect(result.editorRect) + NSStringFromRect(host.bounds)
                if signature == priorSignature { repeats += 1 } else { repeats = 0 }
                priorSignature = signature
                // Fixed minimum paint service + two unchanged actual geometry
                // observations. No wait-until-color-match or idle-queue drain.
                if repeats >= 2 && Date().timeIntervalSince(started) >= 0.30 { return result }
            }
            RunLoop.main.run(until: min(deadline, Date().addingTimeInterval(0.02)))
        }
        let graph = descendants(host).map { view -> [String: Any] in
            ["class": String(describing: type(of: view)), "frame": NSStringFromRect(view.convert(view.bounds, to: nil)), "hidden": view.isHiddenOrHasHiddenAncestor]
        }
        var markers: [String: String] = [:]
        for id in ["chat.composer.surface", "roadmap.health.surface"] {
            if let object = accessibilityObject(id, in: host) {
                markers[id] = accessibilityFrame(object).map { NSStringFromRect(window.convertFromScreen($0)) } ?? "missing frame"
            } else { markers[id] = "missing object" }
        }
        try writeJSON(["classification": "INVALID", "markers": markers, "native_graph": graph], to: output.appendingPathComponent(name + "-readiness.json"))
        _ = try? WindowSelfCapture.captureLatest(window: window, supportDirectory: output.appendingPathComponent(name + "-invalid-capture"))
        throw InvalidProbe("5s readiness deadline: real AX card frames/editor/bars not delivered or stable")
    }
    private func writeJSON(_ value: [String: Any], to url: URL) throws {
        try JSONSerialization.data(withJSONObject: value, options: [.prettyPrinted, .sortedKeys])
            .write(to: url, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
    }
    private func sha(_ data: Data) -> String {
        SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
    }
    private func rgb(_ color: NSColor) throws -> [Double] {
        guard let srgb = color.usingColorSpace(.sRGB) else {
            throw InvalidProbe("sample cannot convert to sRGB")
        }
        guard srgb.alphaComponent >= 0.99 else {
            throw InvalidProbe("interior pixel is not opaque")
        }
        return [srgb.redComponent, srgb.greenComponent, srgb.blueComponent].map { Double($0) * 255 }
    }
    private func patch(_ rect: NSRect, content: NSRect, bitmap: NSBitmapImageRep,
                       scaleX: CGFloat, scaleY: CGFloat) throws -> ([String: Any], [Double], NSRect) {
        guard content.contains(rect) else { throw InvalidProbe("patch escapes actual content bounds") }
        // AX -> window base is lower-left. PNG bitmap row zero is the top.
        let x0 = Int(ceil((rect.minX - content.minX) * scaleX))
        let x1 = Int(floor((rect.maxX - content.minX) * scaleX))
        let y0 = Int(ceil((content.maxY - rect.maxY) * scaleY))
        let y1 = Int(floor((content.maxY - rect.minY) * scaleY))
        guard x0 >= 0, y0 >= 0, x1 <= bitmap.pixelsWide, y1 <= bitmap.pixelsHigh,
              x1 > x0, y1 > y0 else { throw InvalidProbe("mapped patch is empty or outside PNG") }
        var channels = [[Double](), [Double](), [Double]()]
        for y in y0..<y1 {
            for x in x0..<x1 {
                guard let color = bitmap.colorAt(x: x, y: y) else {
                    throw InvalidProbe("PNG pixel unavailable")
                }
                let values = try rgb(color)
                for c in 0..<3 { channels[c].append(values[c]) }
            }
        }
        var medians: [Double] = [], spreads: [Double] = []
        for channel in channels {
            let sorted = channel.sorted()
            medians.append(sorted[sorted.count / 2])
            spreads.append(sorted[Int(Double(sorted.count - 1) * 0.9)]
                - sorted[Int(Double(sorted.count - 1) * 0.1)])
        }
        return ([
            "window_rect": NSStringFromRect(rect),
            "png_rect": [x0, y0, x1 - x0, y1 - y0],
            "median_rgb8": medians, "p90_p10_rgb8": spreads,
            "uniform": spreads.allSatisfy { $0 <= 8 }
        ], medians, NSRect(x: x0, y: y0, width: x1 - x0, height: y1 - y0))
    }
    private func mark(_ rect: NSRect, on bitmap: NSBitmapImageRep, color: NSColor) {
        // Captured PNGs carry an embedded custom color space; setColor cannot
        // write it. Write RGB8 annotation samples directly, leaving raw PNGs
        // and the independent sRGB measurements untouched.
        guard bitmap.bitsPerSample == 8, !bitmap.isPlanar,
              (3...4).contains(bitmap.samplesPerPixel),
              let rgb = color.usingColorSpace(.sRGB) else { return }
        var pixel = [rgb.redComponent, rgb.greenComponent, rgb.blueComponent]
            .map { Int(($0 * 255).rounded()) }
        if bitmap.samplesPerPixel == 4 {
            if bitmap.bitmapFormat.contains(.alphaFirst) { pixel.insert(255, at: 0) }
            else { pixel.append(255) }
        }
        let x0 = Int(rect.minX), y0 = Int(rect.minY)
        let x1 = Int(rect.maxX) - 1, y1 = Int(rect.maxY) - 1
        for x in x0...x1 { bitmap.setPixel(&pixel, atX: x, y: y0); bitmap.setPixel(&pixel, atX: x, y: y1) }
        for y in y0...y1 { bitmap.setPixel(&pixel, atX: x0, y: y); bitmap.setPixel(&pixel, atX: x1, y: y) }
    }
    private func sample(name: String, window: NSWindow, host: NSView, output: URL,
                        model: CommandemModel, chat: CommandemChat) throws -> Sample {
        let observed = try ready(window: window, host: host, output: output, name: name)
        guard model.commandemPath == nil, !chat.connected, !observed.editor.drawsBackground else {
            throw InvalidProbe("private fixture invariant lost: nilPath=\(model.commandemPath == nil) connected=\(chat.connected) editorDraws=\(observed.editor.drawsBackground)")
        }
        let content = host.convert(host.bounds, to: nil)
        guard window.styleMask == .borderless, !window.hasShadow,
              abs(window.frame.width - content.width) <= 0.25,
              abs(window.frame.height - content.height) <= 0.25,
              abs(content.width - 1141) <= 0.25, abs(content.height - 620) <= 0.25 else {
            throw InvalidProbe("borderless current window/content dimensions differ from frozen fixture")
        }
        let capture = try WindowSelfCapture.captureLatest(window: window,
            supportDirectory: output.appendingPathComponent(name, isDirectory: true))
        let bytes = try Data(contentsOf: capture.url)
        let rawURL = output.appendingPathComponent(name + ".png")
        try bytes.write(to: rawURL, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: rawURL.path)
        let decoded = NSBitmapImageRep(data: bytes)
        try writeJSON([
            "case": name, "raw_png_sha256": sha(bytes),
            "capture_source": capture.source.description, "opaque_fraction": capture.opaqueFraction,
            "window_number": window.windowNumber, "window_frame": NSStringFromRect(window.frame),
            "content_in_window": NSStringFromRect(content), "host_bounds": NSStringFromRect(host.bounds),
            "backing_scale": Double(window.backingScaleFactor),
            "png_pixels": decoded.map { [$0.pixelsWide, $0.pixelsHigh] } ?? [],
            "composer_ax_window": NSStringFromRect(observed.composer),
            "health_ax_window": NSStringFromRect(observed.health)
        ], to: output.appendingPathComponent(name + "-capture.json"))
        guard capture.source == .windowServer, let bitmap = decoded else {
            throw InvalidProbe("actual native WindowServer capture required; raw attempt retained")
        }
        let sx = CGFloat(bitmap.pixelsWide) / content.width
        let sy = CGFloat(bitmap.pixelsHigh) / content.height
        guard abs(sx - sy) <= 0.005,
              abs(sx - window.backingScaleFactor) <= 0.005,
              abs(CGFloat(bitmap.pixelsWide) - content.width * window.backingScaleFactor) <= 1,
              abs(CGFloat(bitmap.pixelsHigh) - content.height * window.backingScaleFactor) <= 1 else {
            throw InvalidProbe("native PNG/current content/backing scale mismatch; raw retained")
        }
        guard let annotated = NSBitmapImageRep(data: bytes) else {
            throw InvalidProbe("cannot allocate annotated evidence copy")
        }
        var pairs: [[String: Any]] = [], deltas: [Double] = [], contaminated = false
        // Frozen before execution, no scan/search for a better-looking patch.
        // Centered vertically in the real empty native editor/right card band.
        for (index, offset) in [CGFloat(30), 55, 80].enumerated() {
            let composerPatch = NSRect(x: observed.editorRect.maxX - offset - 3.5,
                y: observed.editorRect.midY - 3.5, width: 7, height: 7)
            let healthPatch = NSRect(x: observed.health.maxX - offset - 3.5,
                y: observed.health.midY - 3.5, width: 7, height: 7)
            guard observed.composer.insetBy(dx: 12, dy: 12).contains(composerPatch),
                  observed.editorRect.contains(composerPatch),
                  observed.health.insetBy(dx: 12, dy: 5).contains(healthPatch) else {
                throw InvalidProbe("frozen patch does not fit actual AX/editor interior")
            }
            let c = try patch(composerPatch, content: content, bitmap: bitmap, scaleX: sx, scaleY: sy)
            let h = try patch(healthPatch, content: content, bitmap: bitmap, scaleX: sx, scaleY: sy)
            let delta = zip(c.1, h.1).map { abs($0.0 - $0.1) }.max() ?? 0
            contaminated = contaminated || !(c.0["uniform"] as? Bool ?? false) || !(h.0["uniform"] as? Bool ?? false)
            deltas.append(delta)
            pairs.append(["index": index, "composer": c.0, "health": h.0,
                          "max_channel_delta_rgb8": delta, "near_match": delta <= 3])
            mark(c.2, on: annotated, color: .systemRed)
            mark(h.2, on: annotated, color: .systemBlue)
        }
        let annotatedURL = output.appendingPathComponent(name + "-patches.png")
        guard let annotatedPNG = annotated.representation(using: .png, properties: [:]) else {
            throw InvalidProbe("cannot encode annotated evidence")
        }
        guard annotatedPNG != bytes else { throw InvalidProbe("patch annotation was not delivered") }
        try annotatedPNG.write(to: annotatedURL, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: annotatedURL.path)
        let graph: [[String: Any]] = (observed.tracks as [NSView] + [observed.editor]).map { view in
            ["class": String(describing: type(of: view)), "identity": String(describing: ObjectIdentifier(view)),
             "frame_in_window": NSStringFromRect(view.convert(view.bounds, to: nil)),
             "frame_in_host": NSStringFromRect(host.convert(view.bounds, from: view)),
             "appearance": view.effectiveAppearance.name.rawValue,
             "corner_radius": Double(view.layer?.cornerRadius ?? 0),
             "root_background": view.layer?.backgroundColor?.components?.map(Double.init) ?? [],
             "hidden": view.isHiddenOrHasHiddenAncestor]
        }
        let verdict = contaminated ? "INVALID" : (deltas.allSatisfy { $0 <= 3 } ? "PASS" : "FAIL")
        try writeJSON([
            "case": name, "classification": verdict, "raw_png_sha256": sha(bytes),
            "annotated_png_sha256": sha(annotatedPNG), "capture_source": capture.source.description,
            "window_number": window.windowNumber, "window_frame": NSStringFromRect(window.frame),
            "content_in_window": NSStringFromRect(content), "host_bounds": NSStringFromRect(host.bounds),
            "png_pixels": [bitmap.pixelsWide, bitmap.pixelsHigh], "pixel_scale": [Double(sx), Double(sy)],
            "composer_ax_window": NSStringFromRect(observed.composer),
            "health_ax_window": NSStringFromRect(observed.health),
            "composer_ax_host": NSStringFromRect(host.convert(observed.composer, from: nil)),
            "health_ax_host": NSStringFromRect(host.convert(observed.health, from: nil)),
            "theme": ThemeStore.current?.name ?? "nil/default", "style": "glass",
            "reduce_transparency": NSWorkspace.shared.accessibilityDisplayShouldReduceTransparency,
            "increase_contrast": NSWorkspace.shared.accessibilityDisplayShouldIncreaseContrast,
            "native_graph": graph, "patch_pairs": pairs,
            "editor_first_responder": window.firstResponder === observed.editor, "window_key": window.isKeyWindow,
            "scope": "Static actual composerBox and real Roadmap healthStrip paint, with actual toolbar context.",
            "limits": "Owning ChatPaneView is not mounted. No pane interaction, draft/focus-isolation, provider, owner-window, responsiveness or live theme-change claim. Roadmap owning pane is not mounted; its exact production healthStrip is. Child composer metadata tasks may schedule but nil command path forbids subprocess execution."
        ], to: output.appendingPathComponent(name + ".json"))
        if contaminated { throw InvalidProbe("nonuniform frozen interior patch; full case receipt retained") }
        return Sample(name: name, deltas: deltas)
    }
    private func authoredTheme() -> LoadedTheme {
        LoadedTheme(name: "Synthetic distinct roles", appearance: "dark", background: "#151B22",
            foreground: "#EEEEEE", accent: "#DDA859", editorBackground: "#5A3D27",
            editorForeground: "#EEEEEE", terminalBackground: "#151B22", terminalForeground: "#EEEEEE",
            ansi: Array(repeating: "#000000", count: 16), status: nil,
            syntax: SyntaxColors(comment: "#EEEEEE", string: "#EEEEEE", keyword: "#EEEEEE",
                number: "#EEEEEE", function: "#EEEEEE", type: "#EEEEEE", variable: "#EEEEEE", constant: "#EEEEEE"),
            surfaces: ThemeSurfaces(base: "#151B22", surface: "#47566A", elevated: "#65445E",
                sidebar: "#26342D", inset: "#342628"), chrome: nil)
    }
    func testActualComposerMatchesActualRoadmapRaisedCardBaseline() throws {
        let env = ProcessInfo.processInfo.environment
        guard let path = env["COMMANDEM_COMPOSER_COLOR_DIR"] else {
            throw XCTSkip("explicit private synthetic color fixture directory required")
        }
        func absolute(_ path: String) -> Bool {
            path.hasPrefix("/") && path != "/" && !path.utf8.contains(0)
                && !path.split(separator: "/").contains(where: { $0 == "." || $0 == ".." })
        }
        guard absolute(path), let home = env["HOME"], absolute(home),
              env["CFFIXED_USER_HOME"] == home,
              let support = env["COMMANDEM_HOME"], absolute(support),
              let temporary = env["TMPDIR"], absolute(temporary) else {
            throw InvalidProbe("launcher must explicitly isolate HOME, CFFIXED_USER_HOME, COMMANDEM_HOME and TMPDIR")
        }
        // These paths are launcher-owned private fixtures, not the owner's state.
        // The opt-in plus launcher receipt must attest they are fresh/private.
        let output = URL(fileURLWithPath: path, isDirectory: true)
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true,
            attributes: [.posixPermissions: 0o700])
        let priorTheme = ThemeStore.verificationOverride
        ThemeStore.verificationOverride = nil
        defer { ThemeStore.verificationOverride = priorTheme }
        guard ThemeStore.current == nil else {
            throw InvalidProbe("true default sample requires isolated support without an active theme")
        }
        // ISOLATION: these theme/layout keys have no injectable `defaults`
        // parameter -- routed through TestPrefsOverride into an isolated
        // suite instead of racing other `swift test` processes on the
        // real, shared UserDefaults.standard domain.
        let suiteName = "commandem-composer-roadmap-color-baseline-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        let keys = [ThemePrefs.toolbarStyleKey, ThemePrefs.modeKey, ThemePrefs.accentKey,
            ThemeStore.generationKey, TabLayoutPrefs.hiddenKey, TabLayoutPrefs.orderKey,
            "commandem.tabBarIconsOnly", "commandem.tabIconSize"]
        for key in keys { defaults.removeObject(forKey: key) }
        defaults.set("glass", forKey: ThemePrefs.toolbarStyleKey)
        _ = NSApplication.shared
        var results: [Sample] = [], invalids: [[String: String]] = []
        let cases: [(String, Bool, LoadedTheme?)] = [
            ("default-light", false, nil), ("default-dark", true, nil), ("authored-A", true, authoredTheme())
        ]
        for (name, dark, theme) in cases {
            // Each case gets its own native window; all raw captures/receipts
            // are written before ANY semantic XCTAssert is emitted.
            do {
                ThemeStore.verificationOverride = theme
                defaults.set(dark ? "dark" : "light", forKey: ThemePrefs.modeKey)
                defaults.set(defaults.integer(forKey: ThemeStore.generationKey) + 1,
                             forKey: ThemeStore.generationKey)
                let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
                    synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
                model.commandemPath = nil
                let chat = CommandemChat()
                let host = NSHostingView(rootView: ProductionComposition(model: model, chat: chat).defaultAppStorage(defaults))
                host.frame = NSRect(x: 0, y: 0, width: 1141, height: 620)
                let window = NSWindow(contentRect: NSRect(x: 100, y: 120, width: 1141, height: 620),
                    styleMask: [.borderless], backing: .buffered, defer: false)
                window.isReleasedWhenClosed = false
                window.hasShadow = false; window.animationBehavior = .none
                window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
                window.backgroundColor = .windowBackgroundColor
                window.isOpaque = true; window.contentView = host; window.initialFirstResponder = nil
                defer { window.contentView = nil; window.orderOut(nil); window.close() }
                window.orderFrontRegardless()
                _ = window.makeFirstResponder(nil)
                results.append(try sample(name: name, window: window, host: host,
                    output: output, model: model, chat: chat))
            } catch {
                let message = String(describing: error)
                invalids.append(["case": name, "classification": "INVALID", "reason": message])
                try writeJSON(["case": name, "classification": "INVALID", "reason": message],
                    to: output.appendingPathComponent(name + "-invalid.json"))
            }
        }
        try writeJSON([
            "classification": invalids.isEmpty ? (results.allSatisfy { $0.deltas.allSatisfy { $0 <= 3 } } ? "PASS" : "FAIL") : "INVALID",
            "expected_cases": 3, "completed_valid_cases": results.count, "invalids": invalids,
            "results": results.map { ["case": $0.name, "deltas_rgb8": $0.deltas] as [String: Any] },
            "expected_semantic_comparisons": 9, "max_channel_tolerance_rgb8": 3,
            "scope": "Static production raised-card color comparison; no live-update claim."
        ], to: output.appendingPathComponent("SUMMARY.json"))
        guard invalids.isEmpty, results.count == 3 else {
            throw InvalidProbe("one or more setup/delivery/capture/patch gates failed; inspect SUMMARY.json, not a product RED")
        }
        // Both cases are captured and classified before any product assertion.
        for result in results {
            for (index, delta) in result.deltas.enumerated() {
                XCTAssertLessThanOrEqual(delta, 3,
                    "\(result.name) patch \(index): actual composer vs real Roadmap elevated card RGB8 maximum-channel delta")
            }
        }
    }
    // Exercise theme subscriptions without remounting the actual native controls.
    private struct LiveColorSample {
        let name: String
        let bodyDeltas: [Double]
        let medians: [String: [[Double]]]
    }
    private func withRoles(_ theme: LoadedTheme, elevated: String? = nil,
                           surface: String? = nil) throws -> LoadedTheme {
        guard let old = theme.surfaces else { throw InvalidProbe("authored role fixture lacks surfaces") }
        return LoadedTheme(name: theme.name, appearance: theme.appearance,
            background: theme.background, foreground: theme.foreground, accent: theme.accent,
            editorBackground: theme.editorBackground, editorForeground: theme.editorForeground,
            terminalBackground: theme.terminalBackground, terminalForeground: theme.terminalForeground,
            ansi: theme.ansi, status: theme.status, syntax: theme.syntax,
            surfaces: ThemeSurfaces(base: old.base, surface: surface ?? old.surface,
                elevated: elevated ?? old.elevated, sidebar: old.sidebar, inset: old.inset),
            chrome: theme.chrome)
    }
    private func liveColorSample(name: String, window: NSWindow, host: NSView, output: URL,
                                 model: CommandemModel, chat: CommandemChat,
                                 identities: inout [ObjectIdentifier]?,
                                 frozen: inout [String: [NSRect]]?) throws -> LiveColorSample {
        let result = try sample(name: name, window: window, host: host, output: output, model: model, chat: chat)
        let observed = try ready(window: window, host: host, output: output, name: name)
        let all = descendants(host)
        let projectBars = all.compactMap { $0 as? ProjectGroupChipBarView }
        let chatBars = all.compactMap { $0 as? ChatTabBarView }
        guard projectBars.count == 1, chatBars.count == 1,
              let projectBar = projectBars.first, let chatBar = chatBars.first,
              chatBar.selectedID == 0, let unselected = chatBar.chipView(for: 1) else {
            throw InvalidProbe("real mounted toolbar identities/unchanged selection not delivered")
        }
        let chatTracks = descendants(chatBar).compactMap { $0 as? ToolbarGlassTrackView }
        guard chatTracks.count == 1, let chatTrack = chatTracks.first,
              !chatTrack.isHiddenOrHasHiddenAncestor else {
            throw InvalidProbe("unique visible actual chat toolbar track required")
        }
        let currentIDs = [ObjectIdentifier(window), ObjectIdentifier(host),
            ObjectIdentifier(model), ObjectIdentifier(chat), ObjectIdentifier(observed.editor),
            ObjectIdentifier(projectBar), ObjectIdentifier(chatBar), ObjectIdentifier(chatTrack),
            ObjectIdentifier(unselected)]
        if let expected = identities, currentIDs != expected {
            throw InvalidProbe("same-host/native-controller identities changed; remount cannot pass this control")
        }
        if identities == nil { identities = currentIDs }
        guard let receipt = try JSONSerialization.jsonObject(with:
            Data(contentsOf: output.appendingPathComponent(name + ".json"))) as? [String: Any],
              let pairs = receipt["patch_pairs"] as? [[String: Any]], pairs.count == 3,
              let bitmap = NSBitmapImageRep(data: try Data(contentsOf: output.appendingPathComponent(name + ".png"))),
              let annotated = NSBitmapImageRep(data: try Data(contentsOf: output.appendingPathComponent(name + ".png"))) else {
            throw InvalidProbe("valid existing native case receipt/raw PNG required")
        }
        func component(_ pair: [String: Any], _ name: String) throws -> ([Double], NSRect) {
            guard let entry = pair[name] as? [String: Any],
                  let values = entry["median_rgb8"] as? [NSNumber], values.count == 3,
                  let rawRect = entry["window_rect"] as? String else {
                throw InvalidProbe("existing actual composer/health patch receipt malformed")
            }
            let rect = NSRectFromString(rawRect)
            guard finite(rect) else { throw InvalidProbe("existing patch geometry malformed") }
            return (values.map(\.doubleValue), rect)
        }
        var medians: [String: [[Double]]] = ["composer": [], "health": [], "toolbar": [], "base": []]
        var rects: [String: [NSRect]] = ["composer": [], "health": [], "toolbar": [], "base": []]
        for pair in pairs {
            for key in ["composer", "health"] {
                let part = try component(pair, key)
                medians[key, default: []].append(part.0)
                rects[key, default: []].append(part.1)
            }
        }
        let content = host.convert(host.bounds, to: nil)
        let sx = CGFloat(bitmap.pixelsWide) / content.width
        let sy = CGFloat(bitmap.pixelsHigh) / content.height
        let chipRect = unselected.convert(unselected.bounds, to: nil)
        let trackRect = chatTrack.convert(chatTrack.bounds, to: nil)
        let barRect = chatBar.convert(chatBar.bounds, to: nil)
        guard chipRect.height >= 28, chipRect.width > 16,
              trackRect.contains(chipRect), barRect.minY - observed.composer.maxY >= 35 else {
            throw InvalidProbe("predeclared blank actual toolbar/base patch bands not delivered")
        }
        // Actual unselected chip has clear fill/no border; its icon starts at
        // x+8 (production ChatTabChipView.build). This fixed 7pt strip is x+0.5
        // through x+7.5, away from the icon and inside the actual native track.
        // No invented blank toolbar view, arranged spacer or product geometry.
        for offset in [CGFloat(-8), 0, 8] {
            rects["toolbar", default: []].append(NSRect(x: chipRect.minX + 0.5,
                y: chipRect.midY + offset - 3.5, width: 7, height: 7))
        }
        // Actual composition's otherwise-empty Spacer between real chat bar
        // and composer exposes the real .base parent. No test-painted swatch.
        for offset in [CGFloat(30), 55, 80] {
            rects["base", default: []].append(NSRect(x: observed.editorRect.maxX - offset - 3.5,
                y: (barRect.minY + observed.composer.maxY) / 2 - 3.5, width: 7, height: 7))
        }
        if let expected = frozen {
            for key in ["composer", "health", "toolbar", "base"] {
                guard rects[key] == expected[key] else {
                    throw InvalidProbe("frozen actual \(key) patch positions moved; no remapping permitted")
                }
            }
        } else { frozen = rects }
        var extra: [String: [[String: Any]]] = [:], contaminated = false
        for key in ["toolbar", "base"] {
            for rect in rects[key, default: []] {
                guard content.contains(rect),
                      key != "toolbar" || trackRect.insetBy(dx: 1, dy: 1).contains(rect) else {
                    throw InvalidProbe("frozen \(key) patch outside actual region")
                }
                let measured = try patch(rect, content: content, bitmap: bitmap, scaleX: sx, scaleY: sy)
                extra[key, default: []].append(measured.0)
                medians[key, default: []].append(measured.1)
                contaminated = contaminated || !(measured.0["uniform"] as? Bool ?? false)
            }
        }
        let colors: [String: NSColor] = ["composer": .systemRed, "health": .systemBlue,
                                        "toolbar": .systemGreen, "base": .systemOrange]
        for key in ["composer", "health", "toolbar", "base"] {
            for rect in rects[key, default: []] {
                let measured = try patch(rect, content: content, bitmap: bitmap, scaleX: sx, scaleY: sy)
                mark(measured.2, on: annotated, color: colors[key] ?? .white)
            }
        }
        guard let annotatedPNG = annotated.representation(using: .png, properties: [:]) else {
            throw InvalidProbe("cannot encode live-control annotation")
        }
        guard annotatedPNG != (try Data(contentsOf: output.appendingPathComponent(name + ".png"))) else {
            throw InvalidProbe("live patch annotation was not delivered")
        }
        let annotatedURL = output.appendingPathComponent(name + "-live-patches.png")
        try annotatedPNG.write(to: annotatedURL, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: annotatedURL.path)
        try writeJSON([
            "case": name, "classification": contaminated ? "INVALID" : "DELIVERED",
            "identities": currentIDs.map { String(describing: $0) },
            "frozen_window_patches": rects.mapValues { $0.map(NSStringFromRect) },
            "medians_rgb8": medians, "extra_patches": extra,
            "actual_unselected_chip": NSStringFromRect(chipRect),
            "actual_chat_track": NSStringFromRect(trackRect),
            "annotation_sha256": sha(annotatedPNG),
            "scope": "Actual chat toolbar clear leading inset and parent base; project toolbar present/identity checked but its pixels are not sampled.",
            "limits": "No owner app/provider/input. AX wrappers may regenerate; native window/host/model/chat/editor/bars/track/unselected-chip identities must remain exact. Existing per-image static scope is superseded only by the separately delivered same-host sequence."
        ], to: output.appendingPathComponent(name + "-live.json"))
        if contaminated { throw InvalidProbe("frozen actual toolbar/base patch contaminated; full live receipt retained") }
        return LiveColorSample(name: name, bodyDeltas: result.deltas, medians: medians)
    }
    func testActualSameHostRaisedCardAndToolbarThemeChanges() throws {
        let env = ProcessInfo.processInfo.environment
        guard env["COMMANDEM_COMPOSER_COLOR_LIVE"] == "1",
              let path = env["COMMANDEM_COMPOSER_COLOR_DIR"] else {
            throw XCTSkip("explicit admitted same-host private color control required")
        }
        func absolute(_ path: String) -> Bool {
            path.hasPrefix("/") && path != "/" && !path.utf8.contains(0)
                && !path.split(separator: "/").contains(where: { $0 == "." || $0 == ".." })
        }
        guard absolute(path), let home = env["HOME"], absolute(home),
              env["CFFIXED_USER_HOME"] == home,
              let support = env["COMMANDEM_HOME"], absolute(support),
              let tmp = env["TMPDIR"], absolute(tmp) else {
            throw InvalidProbe("explicit fresh private launcher HOME/support/TMP required")
        }
        let output = URL(fileURLWithPath: path, isDirectory: true).appendingPathComponent("same-host", isDirectory: true)
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true,
            attributes: [.posixPermissions: 0o700])
        let priorTheme = ThemeStore.verificationOverride
        ThemeStore.verificationOverride = nil
        defer { ThemeStore.verificationOverride = priorTheme }
        guard ThemeStore.current == nil else { throw InvalidProbe("private fixture unexpectedly has an active theme") }
        // ISOLATION: see testActualComposerMatchesActualRoadmapRaisedCardBaseline.
        let suiteName = "commandem-composer-roadmap-color-same-host-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        let keys = [ThemePrefs.toolbarStyleKey, ThemePrefs.modeKey, ThemePrefs.accentKey,
            ThemeStore.generationKey, TabLayoutPrefs.hiddenKey, TabLayoutPrefs.orderKey,
            "commandem.tabBarIconsOnly", "commandem.tabIconSize"]
        for key in keys { defaults.removeObject(forKey: key) }
        defaults.set("glass", forKey: ThemePrefs.toolbarStyleKey)
        defaults.set("dark", forKey: ThemePrefs.modeKey)
        let a = authoredTheme()
        let b = try withRoles(a, elevated: "#3C604B")
        let c = try withRoles(b, surface: "#355E48")
        ThemeStore.verificationOverride = a
        defaults.set(defaults.integer(forKey: ThemeStore.generationKey) + 1, forKey: ThemeStore.generationKey)
        _ = NSApplication.shared
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let chat = CommandemChat()
        let host = NSHostingView(rootView: ProductionComposition(model: model, chat: chat).defaultAppStorage(defaults))
        host.frame = NSRect(x: 0, y: 0, width: 1141, height: 620)
        let window = NSWindow(contentRect: NSRect(x: 100, y: 120, width: 1141, height: 620),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.hasShadow = false
        window.animationBehavior = .none; window.appearance = NSAppearance(named: .darkAqua)
        window.backgroundColor = .windowBackgroundColor; window.isOpaque = true
        window.contentView = host; window.initialFirstResponder = nil
        defer { window.contentView = nil; window.orderOut(nil); window.close() }
        window.orderFrontRegardless(); _ = window.makeFirstResponder(nil)
        var identities: [ObjectIdentifier]?, frozen: [String: [NSRect]]?
        var samples: [LiveColorSample] = []
        do {
            for (name, theme) in [("A", a), ("B-elevated-only", b), ("C-surface-only", c), ("A-restored", a)] {
                // Only the supported theme store + generation path changes.
                // Never replace rootView, host, model or any native control.
                ThemeStore.verificationOverride = theme
                defaults.set(defaults.integer(forKey: ThemeStore.generationKey) + 1, forKey: ThemeStore.generationKey)
                samples.append(try liveColorSample(name: name, window: window, host: host,
                    output: output, model: model, chat: chat, identities: &identities, frozen: &frozen))
            }
        } catch {
            try writeJSON(["classification": "INVALID", "reason": String(describing: error),
                "completed_cases": samples.map(\.name), "expected_cases": 4],
                to: output.appendingPathComponent("SUMMARY.json"))
            throw InvalidProbe("same-host delivery/mapping/identity gate failed; not a semantic RED")
        }
        var checks: [[String: Any]] = []
        func compare(_ first: LiveColorSample, _ next: LiveColorSample,
                     region: String, changed: Bool) throws {
            guard let old = first.medians[region], let new = next.medians[region],
                  old.count == 3, new.count == 3 else { throw InvalidProbe("three actual region patches required") }
            for index in 0..<3 {
                let delta = zip(old[index], new[index]).map { abs($0.0 - $0.1) }.max() ?? 0
                checks.append(["from": first.name, "to": next.name, "region": region, "patch": index,
                    "must_change": changed, "max_channel_delta_rgb8": delta,
                    "pass": changed ? delta > 12 : delta <= 3])
            }
        }
        for step in samples {
            for (index, delta) in step.bodyDeltas.enumerated() {
                checks.append(["from": step.name, "to": step.name, "region": "composer-vs-health",
                    "patch": index, "max_channel_delta_rgb8": delta, "pass": delta <= 3])
            }
        }
        for region in ["composer", "health", "toolbar", "base"] {
            try compare(samples[0], samples[1], region: region, changed: region == "composer" || region == "health")
            try compare(samples[1], samples[2], region: region, changed: region == "toolbar")
            try compare(samples[0], samples[3], region: region, changed: false)
        }
        let passing = checks.allSatisfy { $0["pass"] as? Bool == true }
        try writeJSON([
            "classification": passing ? "PASS" : "FAIL", "checks": checks,
            "expected_cases": 4, "completed_cases": samples.map(\.name),
            "expected_semantic_comparisons": 48, "actual_semantic_comparisons": checks.count,
            "same_threshold_rgb8": 3, "changed_threshold_rgb8_strictly_greater_than": 12,
            "scope": "Same native host A/elevated-only/surface-only/authored reset actual pixels. Static component fixture only, no interactive pane/provider claim. This resets to authored A, not system-default."
        ], to: output.appendingPathComponent("SUMMARY.json"))
        guard checks.count == 48 else { throw InvalidProbe("comparison count differs from preregistration") }
        // Every case image/control receipt is retained before assertions.
        for check in checks {
            XCTAssertTrue(check["pass"] as? Bool == true, String(describing: check))
        }
    }

}
