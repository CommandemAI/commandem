#if DEBUG
import AppKit
import CryptoKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class GeminiLiveSurfaceReceivingTests: XCTestCase {
    private enum Invalid: Error { case output, controls, delivery }
    private struct RGBA: Equatable {
        let r: UInt8; let g: UInt8; let b: UInt8; let a: UInt8
    }
    private struct Received {
        let image: CGImage
        let ink: Int
        let chromatic: Int
        let hues: Set<Int>
        let chromaticMap: [Int: RGBA]
    }
    private let width: CGFloat = 560
    private let height: CGFloat = 160
    private func render<V: View>(_ leaf: V, dark: Bool, level: ChatColourLevel, agent: String = "Gemini CLI") throws -> Received {
        let palette = TranscriptPalette.current(dark: dark)
        let background = palette.background
        var look = Snapshot.chatLook(for: .console, colour: level); look.colour = level
        let view = leaf.padding(16)
            .environment(\.chatAgentName, agent)
            .environment(\.transcriptLook, look).environment(\.transcriptPalette, palette)
            .environment(\.providerFillGround, background)
            .environment(\.colorScheme, dark ? .dark : .light)
            .frame(width: width, height: height, alignment: .topLeading)
            .background(Color(nsColor: background))
        // Same NSHostingView/cacheDisplay recipe as existing snapshot receivers,
        // but no NSWindow, visibility, focus, screen capture or service host.
        let host = NSHostingView(rootView: AnyView(view))
        host.frame = NSRect(x: 0, y: 0, width: width, height: height)
        host.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        defer { host.rootView = AnyView(EmptyView()); host.layoutSubtreeIfNeeded() }
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.02))
        host.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil,
            pixelsWide: Int(width*2), pixelsHigh: Int(height*2), bitsPerSample: 8,
            samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
            bytesPerRow: 0, bitsPerPixel: 0))
        bitmap.size = NSSize(width: width, height: height)
        try XCTUnwrap(host.appearance).performAsCurrentDrawingAppearance { host.cacheDisplay(in: host.bounds, to: bitmap) }
        let image = try XCTUnwrap(bitmap.cgImage, "INSTRUMENT_INVALID: actual owned host did not paint")
        let pixels = try ProviderRasterReceivingPixels.decode(image)
        guard pixels.width == Int(width * 2), pixels.height == Int(height * 2) else { throw Invalid.delivery }
        let bg = TranscriptContrast.rgb(background)
        var ink = 0, chromatic = 0, hues: Set<Int> = []
        var chromaticMap: [Int: RGBA] = [:]
        for y in 0..<pixels.height { for x in 0..<pixels.width {
            let c = pixels.rgba(x, y)
            guard c.a > 0.995 else { continue }
            if max(abs(c.r-bg.r), max(abs(c.g-bg.g), abs(c.b-bg.b))) > 0.12 { ink += 1 }
            let high = max(c.r,max(c.g,c.b)), low = min(c.r,min(c.g,c.b)), delta = high-low
            guard delta > 0.08 else { continue }
            chromatic += 1
            let index = (y*pixels.width+x)*4
            chromaticMap[y*pixels.width+x] = RGBA(r: pixels.bytes[index], g: pixels.bytes[index+1],
                b: pixels.bytes[index+2], a: pixels.bytes[index+3])
            let n: CGFloat = high == c.r ? (c.g-c.b)/delta : (high == c.g ? (c.b-c.r)/delta+2 : (c.r-c.g)/delta+4)
            let h = (n*60+360).truncatingRemainder(dividingBy: 360)
            if h >= 180 && h < 280 { hues.insert(0) }
            else if h >= 330 || h < 35 { hues.insert(1) }
            else if h < 80 { hues.insert(2) }
            else if h < 180 { hues.insert(3) }
        } }
        return Received(image: image, ink: ink, chromatic: chromatic, hues: hues, chromaticMap: chromaticMap)
    }
    private func providerDelta(_ vivid: Received, from off: Received) -> (pixels: Int, hues: Set<Int>) {
        var count = 0, families: Set<Int> = []
        for (coordinate, color) in vivid.chromaticMap where off.chromaticMap[coordinate] != color {
            count += 1
            let r = CGFloat(color.r)/255, g = CGFloat(color.g)/255, b = CGFloat(color.b)/255
            let high = max(r,max(g,b)), low = min(r,min(g,b)), delta = high-low
            guard delta > 0 else { continue }
            let n: CGFloat = high == r ? (g-b)/delta : (high == g ? (b-r)/delta+2 : (r-g)/delta+4)
            let h = (n*60+360).truncatingRemainder(dividingBy: 360)
            if h >= 180 && h < 280 { families.insert(0) }
            else if h >= 330 || h < 35 { families.insert(1) }
            else if h < 80 { families.insert(2) }
            else if h < 180 { families.insert(3) }
        }
        return (count,families)
    }
    private func theme(dark: Bool) -> LoadedTheme {
        let syntax = SyntaxColors(comment: "#777777", string: "#777777", keyword: "#777777",
            number: "#777777", function: "#777777", type: "#777777", variable: "#777777", constant: "#777777")
        let ground = dark ? "#141414" : "#F8F8F8", ink = dark ? "#ECECEC" : "#181818"
        return LoadedTheme(name: "gemini-live-fixture", appearance: dark ? "dark" : "light",
            background: ground, foreground: ink, accent: "#777777", editorBackground: ground,
            editorForeground: ink, terminalBackground: ground, terminalForeground: ink,
            ansi: Array(repeating: "#777777", count: 16), status: nil, syntax: syntax, surfaces: nil, chrome: nil)
    }
    private func leaf(_ name: String) -> AnyView {
        if name == "stream" {
            return AnyView(ChatStreamingBubble(text: "A synthetic Gemini streaming reply. The source owns this live sender name and dot.",
                fontDesignName: "System", fontSizeName: "100", groupedWithPrevious: false, flat: true))
        }
        var message = CommandemChat.ChatMessage(role: "assistant",
            text: "A synthetic ordinary Gemini row. This legacy SwiftUI route owns the separate three-point rail.")
        message.timestamp = Date(timeIntervalSince1970: 1_600_000_000)
        let actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {}, toggleTool: { _ in }, openFile: { _ in })
        return AnyView(ChatMessageRow(message: message, bubbleColorName: "None", fontDesignName: "System",
            fontSizeName: "100", busy: false, toolExpanded: false, userIndex: nil,
            showSenderHeader: true, docContext: nil, actions: actions))
    }
    private func export(_ result: Received, leaf: String, dark: Bool, off: Received, delta: (pixels: Int, hues: Set<Int>)) throws {
        guard let raw = ProcessInfo.processInfo.environment["COMMANDEM_GEMINI_LIVE_OUTPUT_DIR"] else { return }
        var info = stat()
        guard !raw.isEmpty, lstat(raw, &info) == 0, (info.st_mode & S_IFMT) == S_IFDIR,
              info.st_uid == geteuid(), (info.st_mode & 0o777) == 0o700 else { throw Invalid.output }
        let directory = URL(fileURLWithPath: raw, isDirectory: true)
        let stem = "gemini-\(leaf)-\(dark ? "dark" : "light")"
        let png = try XCTUnwrap(NSBitmapImageRep(cgImage: result.image).representation(using: .png, properties: [:]))
        try png.write(to: directory.appendingPathComponent(stem+".png"), options: .withoutOverwriting)
        let receipt: [String: Any] = ["leaf": leaf, "dark": dark, "colour": "vivid",
            "points": [Double(width),Double(height)], "pixels": [result.image.width,result.image.height],
            "foreground_pixels": result.ink, "full_chromatic_pixels": result.chromatic, "full_hue_families": result.hues.sorted(),
            "off_semantic_chromatic_pixels": off.chromatic, "provider_delta_chromatic_pixels": delta.pixels,
            "provider_delta_hue_families": delta.hues.sorted(),
            "off_control": "actual Local and Gemini Off chromatic maps equal; only neutral sender-label glyphs differ",
            "route": leaf == "stream" ? "actual ChatStreamingBubble; sender dot/name; no rail in this leaf" : "actual ChatMessageRow docContext=nil; legacy SwiftUI sender dot/name/rail",
            "claim": "private pure-leaf owned NSHostingView/cacheDisplay original; no window; not assembled/compositor proof",
            "bridge_admission": "actual DeferredMenu NSButton host path; original PNG inspection required; no completeness claim if a placeholder remains",
            "png_sha256": SHA256.hash(data: png).map { String(format: "%02x",$0) }.joined()]
        try JSONSerialization.data(withJSONObject: receipt, options: [.prettyPrinted,.sortedKeys])
            .write(to: directory.appendingPathComponent(stem+".json"), options: .withoutOverwriting)
    }
    func testActualGeminiStreamingAndLegacyRowProviderSurfacesWithOffOpposites() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        TestPrefsOverride.defaults.set(true, forKey: ChatAppearancePrefs.senderKey)
        TestPrefsOverride.defaults.set(false, forKey: ChatAppearancePrefs.stampKey)
        for dark in [false,true] {
            ThemeStore.verificationOverride = theme(dark: dark)
            let colors = try ["4285F4","EA4335","FBBC04","34A853"].map { Color(nsColor: try XCTUnwrap(NSColor(hex:$0))) }
            let reference = try render(Rectangle().fill(LinearGradient(colors:colors,startPoint:.leading,endPoint:.trailing)), dark:dark, level:.vivid)
            let neutral = try render(Rectangle().fill(Color.gray), dark:dark, level:.off)
            let knownDelta = providerDelta(reference,from:neutral)
            let identicalDelta = providerDelta(reference,from:reference)
            guard reference.hues.count == 4, reference.chromatic >= 24, neutral.chromatic == 0,
                  knownDelta.pixels >= 24, knownDelta.hues.count == 4, identicalDelta.pixels == 0 else {
                XCTFail("INSTRUMENT_INVALID: continuous reference and neutral opposite must discriminate")
                throw Invalid.controls
            }
            for name in ["stream","legacy-row-rail"] {
                let off = try render(leaf(name), dark:dark, level:.off)
                let vivid = try render(leaf(name), dark:dark, level:.vivid)
                guard off.ink >= 50, vivid.ink >= 50 else {
                    XCTFail("INSTRUMENT_INVALID: actual pure leaf text was not delivered: \(name)")
                    throw Invalid.delivery
                }
                let offLocal = try render(leaf(name), dark:dark, level:.off, agent:"local")
                XCTAssertGreaterThanOrEqual(offLocal.ink,50,"Actual Local Off control must paint")
                XCTAssertEqual(off.chromaticMap,offLocal.chromaticMap,
                    "Off Gemini must have exactly the same provider-free chromatic map as actual Local on the same body/frame")
                let stableSemantic = off.chromaticMap.filter { vivid.chromaticMap[$0.key] == $0.value }.count
                XCTAssertEqual(stableSemantic,off.chromaticMap.count,
                    "Unrelated semantic chromatic pixels must be identical across levels before subtraction")
                let delta = providerDelta(vivid,from:off)
                XCTAssertGreaterThanOrEqual(delta.pixels,24,"Vivid must add actual provider chroma beyond Off semantics: \(name)")
                XCTAssertGreaterThanOrEqual(delta.hues.count,3,"Actual provider delta must remain multicolour: \(name)")
                try export(vivid,leaf:name,dark:dark,off:off,delta:delta)
                print("GEMINI_LIVE_RECEIVING leaf=\(name) dark=\(dark) off_full_chroma=\(off.chromatic) vivid_full_chroma=\(vivid.chromatic) provider_delta_chroma=\(delta.pixels) provider_delta_hues=\(delta.hues.sorted())")
            }
        }
    }
}
#endif
