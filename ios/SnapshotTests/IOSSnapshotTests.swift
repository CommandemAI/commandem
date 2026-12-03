import SwiftUI
import UIKit
import Vision
import XCTest
@testable import Commandem

// The iOS visual snapshot harness (`make ios-snapshots`). It renders each main
// screen from DemoData, in a hosting controller inside a real UIWindow of the
// hosted app, to PNGs: Needs you, Chats, Fleet, Bridge, and a project page with
// its Plan, Queue, Review and Diff pages; dark (Midnight) and light (Paper).
// Everything runs inside the headless simulator process: no Simulator window,
// no activation, no input events.
//
// Like the macOS harness, every PNG must pass a non-blank floor, and the floor
// is content-based, not opacity-only: a view that renders nothing still paints
// an opaque background, so the check also demands that enough pixels differ
// from the dominant (background) color. COMMANDEM_IOS_SNAPSHOT_BREAK=<screen>
// renders that screen empty on purpose; the run must then fail (the planted
// control that proves the floor can go red).
//
// Environment (pass to xcodebuild as TEST_RUNNER_<NAME>):
//   COMMANDEM_IOS_SNAPSHOT_DIR    output directory (required)
//   COMMANDEM_IOS_SNAPSHOT_BREAK  screen name to render empty (control); the
//                                 name "chat_format" instead renders the chat
//                                 fixture as one plain Text, the fallback the
//                                 chat-format case must reject
//   COMMANDEM_IOS_SNAPSHOT_TAG      file/manifest prefix instead of iphone|ipad
//   COMMANDEM_IOS_SNAPSHOT_SCHEMES  comma list, default "dark,light" (store mode: "dark")
//   COMMANDEM_IOS_SNAPSHOT_SCREENS  comma list, default every screen (store mode: five scenes)
final class IOSSnapshotTests: XCTestCase {
    static let screens = ["needs_you", "chats", "fleet", "bridge",
                          "bots", "project", "project_plan", "project_queue", "project_review", "project_diff"]

    /// Floors. Opaque: the window must not be transparent. Content: share of
    /// pixels that differ from the dominant color. Colors: distinct 4-bit
    /// colors. A real screen clears all three by a wide margin; an empty one
    /// (background only) fails content and colors.
    static let opaqueFloor = 0.99
    static let contentFloor = 0.001
    static let colorFloor = 20
    /// Dark Bridge: share of near-black pixels must stay under this.
    static let nearBlackCeiling = 0.01
    /// Dark project page: share of system-gray pixels must stay under this,
    /// and share of Midnight surface pixels must clear the floor.
    static let systemGrayCeiling = 0.02
    static let surfaceFloor = 0.15

    struct Entry: Codable {
        let file: String
        let screen: String
        let scheme: String
        let device: String
        let width: Int
        let height: Int
        let opaque: Double
        let content: Double
        let colors: Int
        let nearBlack: Double
        let passed: Bool
        var cardGray: Double? = nil
        var cardSurface: Double? = nil
        /// Time from showing the screen to its `<route>.loaded` readiness signal
        /// (SnapshotReadiness), in milliseconds. nil for the planted-empty control.
        var readyMs: Int? = nil
    }

    /// How long a screen may take to show its readiness signal before the run fails.
    static let readyTimeout: TimeInterval = 20

    @MainActor
    func testRenderAllScreens() throws {
        let env = ProcessInfo.processInfo.environment
        let dirPath = try XCTUnwrap(env["COMMANDEM_IOS_SNAPSHOT_DIR"], "COMMANDEM_IOS_SNAPSHOT_DIR not set")
        let broken = env["COMMANDEM_IOS_SNAPSHOT_BREAK"] ?? ""
        let dir = URL(fileURLWithPath: dirPath, isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let device = env["COMMANDEM_IOS_SNAPSHOT_TAG"] ?? (UIDevice.current.userInterfaceIdiom == .pad ? "ipad" : "iphone")
        let schemes = (env["COMMANDEM_IOS_SNAPSHOT_SCHEMES"] ?? "dark,light").split(separator: ",").map(String.init)
        let screens = env["COMMANDEM_IOS_SNAPSHOT_SCREENS"].map { $0.split(separator: ",").map(String.init) } ?? Self.screens

        var entries: [Entry] = []
        for scheme in schemes {
            for screen in screens {
                let (image, readiness) = render(screen: screen, scheme: scheme, empty: screen == broken)
                let name = "\(device)-\(scheme)-\(screen).png"
                let m = Self.measure(image)
                // Themed dark screens have no pure-black regions: the Bridge
                // search field once rendered solid black (a bare roundedBorder
                // TextField ignoring the theme). Midnight's darkest surface is
                // #0a0f1e, so any max-channel < 8 pixel is an unthemed one.
                let themed = scheme == "dark" && screen == "bridge"
                // The project page cards must use the Midnight surface (#171c2d),
                // not the system grouped gray (#1c1c1e): neutral-gray pixels must be
                // rare and surface-colored pixels common. Dark project page only.
                let cards = (scheme == "dark" && screen == "project") ? Self.cardSurfaces(image) : nil
                let cardsOK = cards.map { $0.gray < Self.systemGrayCeiling && $0.surface > Self.surfaceFloor } ?? true
                let ok = cardsOK && m.opaque >= Self.opaqueFloor && m.content >= Self.contentFloor && m.colors >= Self.colorFloor
                    && (!themed || m.nearBlack < Self.nearBlackCeiling)
                if let data = image.pngData() { try data.write(to: dir.appendingPathComponent(name)) }
                entries.append(Entry(file: name, screen: screen, scheme: scheme, device: device,
                                     width: Int(image.size.width * image.scale), height: Int(image.size.height * image.scale),
                                     opaque: m.opaque, content: m.content, colors: m.colors, nearBlack: m.nearBlack, passed: ok,
                                     cardGray: cards?.gray, cardSurface: cards?.surface,
                                     readyMs: readiness.map { Int(($0.elapsed * 1000).rounded()) }))
                if let readiness {
                    print("SNAPSHOT-READY \(device) \(scheme) \(screen): \(readiness.isReady ? "ready" : "TIMED OUT") after \(Int((readiness.elapsed * 1000).rounded())) ms")
                    XCTAssertTrue(readiness.isReady, "\(name): the \(SnapshotReadiness.identifier(for: screen) ?? screen) readiness signal never appeared within \(Self.readyTimeout) s")
                }
                XCTAssertTrue(ok, "\(name) looks blank or unthemed (cards: gray \(cards?.gray ?? -1), surface \(cards?.surface ?? -1)): opaque \(m.opaque), content \(m.content), colors \(m.colors), near-black \(m.nearBlack)")
            }
        }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        try encoder.encode(entries).write(to: dir.appendingPathComponent("manifest-\(device).json"))
    }

    // MARK: chat bubble formatting (contract/chat-format-fixture.md)

    /// Renders the shared formatting fixture in a real chat bubble and reads
    /// the PIXELS back with Vision text recognition, so the check sees what the
    /// owner sees and cannot be satisfied by a model that is right while the
    /// view is wrong. A bubble that fell back to plain Text shows the raw
    /// markup (`**`, `|---|`, fences) and fails `forbidden_in_rendered_text`.
    /// COMMANDEM_IOS_SNAPSHOT_BREAK=chat_format renders the fallback on purpose;
    /// the run must then fail (the planted control).
    @MainActor
    func testChatBubbleRendersFixtureAsMarkdown() throws {
        let env = ProcessInfo.processInfo.environment
        let dirPath = try XCTUnwrap(env["COMMANDEM_IOS_SNAPSHOT_DIR"], "COMMANDEM_IOS_SNAPSHOT_DIR not set")
        let fallback = (env["COMMANDEM_IOS_SNAPSHOT_BREAK"] ?? "") == "chat_format"
        let dir = URL(fileURLWithPath: dirPath, isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let device = UIDevice.current.userInterfaceIdiom == .pad ? "ipad" : "iphone"

        // The simulator shares the host file system; locate the repo from this file.
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let markdown = try String(contentsOf: root.appendingPathComponent("contract/chat-format-fixture.md"), encoding: .utf8)
        let spec = try JSONSerialization.jsonObject(with: Data(contentsOf: root.appendingPathComponent("contract/chat-format-fixture.json"))) as? [String: Any]
        let elements = try XCTUnwrap(spec?["elements"] as? [[String: Any]])
        let forbidden = try XCTUnwrap(spec?["forbidden_in_rendered_text"] as? [String])

        for scheme in ["dark", "light"] {
            let dark = scheme == "dark"
            let theme = MobileThemeSelection.resolve(dark ? "commandem-midnight" : "commandem-paper", in: DemoData.themes)
            let message = ChatMessage(role: "assistant", text: markdown, ts: nil, provider: "claude")
            let bubble: AnyView = fallback
                ? AnyView(Text(markdown).padding(12))
                : AnyView(MessageBubble(message: message, fallbackProvider: "claude"))
            let root = ScrollView { bubble.padding(8) }
                .mobileThemeRoot(theme)
                .preferredColorScheme(dark ? .dark : .light)
            let image = renderWindow(AnyView(root), dark: dark)
            if let data = image.pngData() { try data.write(to: dir.appendingPathComponent("\(device)-\(scheme)-chat_format.png")) }

            let seen = try Self.recognizeText(image)
            let flat = Self.squash(seen)
            var missing: [String] = []
            for e in elements {
                var wanted: [String] = []
                if let t = e["text"] as? String { wanted.append(t) }
                wanted += (e["items"] as? [String]) ?? []
                wanted += (e["header"] as? [String]) ?? []
                // A code line scrolls sideways in the bubble by design, so only
                // its visible head can be read from one still image.
                let isCode = (e["kind"] as? String) == "code_block"
                for w in wanted {
                    let need = isCode ? String(Self.squash(w).prefix(24)) : Self.squash(w)
                    if !flat.contains(need) { missing.append(w) }
                }
            }
            XCTAssertTrue(missing.isEmpty, "\(scheme) bubble is missing fixture text \(missing); read: \(seen)")
            let leaked = forbidden.filter { seen.contains($0) }
            XCTAssertTrue(leaked.isEmpty, "\(scheme) bubble shows raw markup \(leaked); read: \(seen)")
        }
    }

    /// Lowercased letters and digits only, so OCR spacing and punctuation drift
    /// cannot fail a text match.
    private static func squash(_ s: String) -> String {
        String(s.lowercased().unicodeScalars.filter { CharacterSet.alphanumerics.contains($0) })
    }

    private static func recognizeText(_ image: UIImage) throws -> String {
        guard let cg = image.cgImage else { return "" }
        let request = VNRecognizeTextRequest()
        request.recognitionLevel = .accurate
        request.usesLanguageCorrection = false
        try VNImageRequestHandler(cgImage: cg, options: [:]).perform([request])
        return (request.results ?? []).compactMap { $0.topCandidates(1).first?.string }.joined(separator: "\n")
    }

    @MainActor
    private func renderWindow(_ root: AnyView, dark: Bool) -> UIImage {
        let scene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first
        let window = scene.map { UIWindow(windowScene: $0) } ?? UIWindow()
        window.frame = scene?.screen.bounds ?? UIScreen.main.bounds
        window.overrideUserInterfaceStyle = dark ? .dark : .light
        window.rootViewController = UIHostingController(rootView: root)
        window.isHidden = false
        defer { window.isHidden = true }
        pump(seconds: 1.0)
        window.layoutIfNeeded()
        return UIGraphicsImageRenderer(bounds: window.bounds).image { _ in
            window.drawHierarchy(in: window.bounds, afterScreenUpdates: true)
        }
    }

    // MARK: rendering

    @MainActor
    private func render(screen: String, scheme: String, empty: Bool) -> (UIImage, SnapshotReadiness.Outcome?) {
        SnapshotReadiness.shared.reset()
        let dark = scheme == "dark"
        let api = CommandemAPI(baseURL: "http://127.0.0.1:1", token: "snapshot", demo: true)
        let theme = MobileThemeSelection.resolve(dark ? "commandem-midnight" : "commandem-paper", in: DemoData.themes)
        let project = DemoData.status.attention[0]
        let reach = ReachabilityModel()
        let reviews = MobileReviewModel()

        // RootView reads the requested tab from the environment in its init.
        let tab = ["needs_you", "chats", "fleet", "bridge"].contains(screen) ? screen : "needs_you"
        setenv("COMMANDEM_IOS_TAB", tab, 1)

        // RootView starts these for itself; the standalone pages need them
        // started here, or they stay on "Checking your Mac" / "Loading".
        reach.start(api)
        let pollTask = Task { await reviews.poll(api) }
        defer { reach.stop(); pollTask.cancel() }

        let content: AnyView
        if empty {
            content = AnyView(Color.clear)
        } else {
            switch screen {
            case "needs_you", "chats", "fleet", "bridge":
                content = AnyView(RootView())
            case "bots":
                content = AnyView(NavigationStack { MobileBotsView() })
            case "project":
                content = AnyView(NavigationStack { ProjectDetailView(project: project) })
            case "project_plan":
                content = AnyView(NavigationStack { ProjectPlanView(project: project.name) })
            case "project_queue":
                content = AnyView(NavigationStack { ProjectQueueView(project: project.name) })
            case "project_review":
                content = AnyView(NavigationStack { ApprovalsView(project: project.name) })
            default:
                content = AnyView(NavigationStack { ProjectDiffsView(project: project.name) })
            }
        }
        let root = content
            .environmentObject(api)
            .environmentObject(reach)
            .environmentObject(reviews)
            .mobileThemeRoot(theme)
            .preferredColorScheme(dark ? .dark : .light)
            .tint(theme.map { Color(hex: $0.accent) } ?? .blue)

        let scene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first
        let window = scene.map { UIWindow(windowScene: $0) } ?? UIWindow()
        window.frame = scene?.screen.bounds ?? UIScreen.main.bounds
        window.overrideUserInterfaceStyle = dark ? .dark : .light
        window.rootViewController = UIHostingController(rootView: root)
        window.isHidden = false
        defer { window.isHidden = true }

        // Wait for the route's own readiness signal (<route>.loaded) instead of a
        // fixed sleep, then let layout settle for a moment. The planted-empty
        // control has no content to load, so it is not waited on.
        var readiness: SnapshotReadiness.Outcome?
        if !empty, let id = SnapshotReadiness.identifier(for: screen) {
            readiness = SnapshotReadiness.wait(for: id, timeout: Self.readyTimeout) { pump(seconds: $0) }
        }
        pump(seconds: 0.15)
        window.layoutIfNeeded()
        let renderer = UIGraphicsImageRenderer(bounds: window.bounds)
        let image = renderer.image { _ in window.drawHierarchy(in: window.bounds, afterScreenUpdates: true) }
        return (image, readiness)
    }

    private func pump(seconds: TimeInterval) {
        let end = Date().addingTimeInterval(seconds)
        while Date() < end { RunLoop.current.run(until: Date().addingTimeInterval(0.05)) }
    }

    // MARK: pixel floors

    /// Share of pixels that are neutral system gray (r, g, b within 3 of each
    /// other, 24...40) versus close to Midnight's surface #171c2d (23, 28, 45).
    static func cardSurfaces(_ image: UIImage) -> (gray: Double, surface: Double) {
        guard let cg = image.cgImage else { return (1, 0) }
        let w = cg.width, h = cg.height
        var buf = [UInt8](repeating: 0, count: w * h * 4)
        guard let ctx = CGContext(data: &buf, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
                                  space: CGColorSpaceCreateDeviceRGB(),
                                  bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return (1, 0) }
        ctx.draw(cg, in: CGRect(x: 0, y: 0, width: w, height: h))
        var gray = 0, surface = 0, total = 0
        for y in Swift.stride(from: 0, to: h, by: 3) {
            for x in Swift.stride(from: 0, to: w, by: 3) {
                let i = (y * w + x) * 4
                let r = Int(buf[i]), g = Int(buf[i + 1]), b = Int(buf[i + 2])
                total += 1
                if abs(r - g) <= 3 && abs(g - b) <= 3 && (24...40).contains(g) { gray += 1 }
                if abs(r - 23) <= 3 && abs(g - 28) <= 3 && abs(b - 45) <= 3 { surface += 1 }
            }
        }
        guard total > 0 else { return (1, 0) }
        return (Double(gray) / Double(total), Double(surface) / Double(total))
    }

    static func measure(_ image: UIImage) -> (opaque: Double, content: Double, colors: Int, nearBlack: Double) {
        guard let cg = image.cgImage else { return (0, 0, 0, 0) }
        let w = cg.width, h = cg.height
        var buf = [UInt8](repeating: 0, count: w * h * 4)
        let space = CGColorSpaceCreateDeviceRGB()
        let info = CGImageAlphaInfo.premultipliedLast.rawValue
        guard let ctx = CGContext(data: &buf, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4,
                                  space: space, bitmapInfo: info) else { return (0, 0, 0, 0) }
        ctx.draw(cg, in: CGRect(x: 0, y: 0, width: w, height: h))
        var opaque = 0, total = 0, nearBlack = 0
        var counts: [UInt32: Int] = [:]
        var samples: [(UInt8, UInt8, UInt8)] = []
        let stride = 3
        for y in Swift.stride(from: 0, to: h, by: stride) {
            for x in Swift.stride(from: 0, to: w, by: stride) {
                let i = (y * w + x) * 4
                total += 1
                if buf[i] < 8 && buf[i + 1] < 8 && buf[i + 2] < 8 { nearBlack += 1 }
                if buf[i + 3] == 255 { opaque += 1 }
                let key = UInt32(buf[i] >> 4) << 8 | UInt32(buf[i + 1] >> 4) << 4 | UInt32(buf[i + 2] >> 4)
                counts[key, default: 0] += 1
                samples.append((buf[i], buf[i + 1], buf[i + 2]))
            }
        }
        guard total > 0, let dominantKey = counts.max(by: { $0.value < $1.value })?.key else { return (0, 0, 0, 0) }
        let dr = Int((dominantKey >> 8) & 0xF) << 4, dg = Int((dominantKey >> 4) & 0xF) << 4, db = Int(dominantKey & 0xF) << 4
        let differing = samples.filter {
            abs(Int($0.0) - dr) > 24 || abs(Int($0.1) - dg) > 24 || abs(Int($0.2) - db) > 24
        }.count
        return (Double(opaque) / Double(total), Double(differing) / Double(total), counts.count, Double(nearBlack) / Double(total))
    }
}
