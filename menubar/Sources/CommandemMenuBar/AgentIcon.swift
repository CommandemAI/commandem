// Provider marks are third-party trademarks, used as small service identifiers.
// Local/custom agents use generic processor/terminal symbols, never vendor marks.
// Source assets, original hashes and outline selection: docs/assets/agent-icons/NOTICE.json.
// Presentation only. No provider discovery, settings mutation, network, filesystem or business logic.
import AppKit
import SwiftUI

/// Finite presentation key; unknown adapters never extend an unbounded image cache.
enum AgentIconKind: String, CaseIterable, Equatable, Sendable {
    case claude, codex, gemini, antigravity, copilot, local, grok, acp, unknown

    static func resolve(_ identifier: String) -> Self {
        // A Character can contain arbitrarily many combining scalars. Inspect
        // at most 97 physical UTF-8 bytes before any case conversion/allocation.
        guard identifier.utf8.prefix(97).count <= 96 else { return .unknown }
        let value = identifier.lowercased()
        switch value {
        case "claude", "acp:claude": return .claude
        case "codex", "acp:codex": return .codex
        case "gemini", "acp:gemini": return .gemini
        case "antigravity", "acp:antigravity": return .antigravity
        case "copilot", "acp:copilot": return .copilot
        case "grok", "acp:grok": return .grok
        case "local", "acp:local": return .local
        default: return value.hasPrefix("acp:") ? .acp : .unknown
        }
    }

    /// Fill semantics belong to the source outline, not the selected theme.
    var fillRule: CGPathFillRule { self == .codex ? .evenOdd : .winding }

    var displayName: String {
        switch self {
        case .claude, .codex, .gemini, .antigravity, .local, .grok:
            return ChatAgentPrefs.label(rawValue)
        case .copilot: return "GitHub Copilot"
        case .acp: return "ACP agent"
        case .unknown: return "Agent"
        }
    }

    var monogram: String {
        switch self {
        case .claude: return "C"
        case .codex: return "CX"
        case .gemini: return "G"
        case .antigravity: return "A"
        case .copilot: return "CP" // text fallback, never an invented official mark
        case .local: return "L"
        case .grok: return "X"
        case .acp: return "AC"
        case .unknown: return "?"
        }
    }
}

/// The SwiftUI entry point wraps the exact same cached AppKit template image.
@MainActor
struct AgentIcon: View {
    private let kind: AgentIconKind
    private let size: CGFloat
    private let decorative: Bool
    private let background: NSColor?
    @Environment(\.colorScheme) private var scheme
    @Environment(\.transcriptLook) private var look
    @Environment(\.transcriptPalette) private var suppliedPalette

    init(agentIdentifier: String, size: CGFloat = 14, decorative: Bool = true, background: NSColor? = nil) {
        self.kind = AgentIconKind.resolve(agentIdentifier)
        self.size = size.isFinite ? min(32, max(8, size)) : 14
        self.decorative = decorative
        self.background = background
    }

    var body: some View {
        let palette = suppliedPalette ?? TranscriptPalette.current(dark: scheme == .dark)
        let ground = background ?? palette.background
        let image = ProviderGlyphPaint.image(for: kind, palette: palette,
            level: look.colour, background: ground)
        Image(nsImage: image)
            .renderingMode(.original)
            .resizable()
            .aspectRatio(contentMode: .fit)
            .frame(width: size, height: size)
            .accessibilityLabel(Text(kind.displayName))
            .accessibilityHidden(decorative)
    }
}

/// Fixed lazy template cache. Fitted gradient images belong to bounded colour tables;
/// neither path changes hover or status layers.
@MainActor
enum AgentIconImages {
#if DEBUG
    // Development probes only; main-actor counters, no production subscription.
    private(set) static var lookupCountForTesting = 0
    private(set) static var creationCountForTesting = 0
    private(set) static var gradientCreationCountForTesting = 0
    private(set) static var rasterCreationCountForTesting = 0
#endif
    static func image(for identifier: String) -> NSImage {
        image(for: AgentIconKind.resolve(identifier))
    }

    /// Only the finite Local/no-model state adds a cache entry. Model names
    /// never become cache keys; identifier-only consumers keep provider identity.
    static func image(for item: ChatTabStrip.Item) -> NSImage {
        let kind = AgentIconKind.resolve(item.agent)
        if kind == .local && !hasKnownModel(item.modelLabel) {
#if DEBUG
            lookupCountForTesting += 1
#endif
            return localNoModel
        }
        return image(for: kind)
    }

    private static func hasKnownModel(_ label: String?) -> Bool {
        guard let label, label.utf8.prefix(513).count <= 512,
              !label.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains) else { return false }
        return !label.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    static func image(for kind: AgentIconKind) -> NSImage {
#if DEBUG
        lookupCountForTesting += 1
#endif
        switch kind {
        case .claude: return claude
        case .codex: return codex
        case .gemini: return gemini
        case .antigravity: return antigravity
        case .copilot: return copilot
        case .grok: return grok
        case .local: return local
        case .acp: return acp
        case .unknown: return unknown
        }
    }

    private static let claude = make(.claude)
    private static let codex = make(.codex)
    private static let gemini = make(.gemini)
    private static let antigravity = make(.antigravity)
    private static let copilot = make(.copilot)
    private static let grok = make(.grok)
    private static let local = make(.local)
    private static let localNoModel = make(.local, noModel: true)
    private static let acp = make(.acp)
    private static let unknown = make(.unknown)

    static func paintedImage(for kind: AgentIconKind, ink: NSColor) -> NSImage {
        let template = image(for: kind)
        let image = NSImage(size: template.size, flipped: false) { rect in
            template.draw(in: rect)
            ink.set()
            rect.fill(using: .sourceAtop)
            return true
        }
        return rasterized(image) ?? template
    }

    /// Resolve drawing handlers once into a fixed raster before cache insertion.
    /// A retained provider image contains one bitmap representation, so repeated
    /// glyph paints only blit pixels rather than executing a gradient handler.
    private static func rasterized(_ drawing: NSImage) -> NSImage? {
        let pixels = 64
        guard let space = CGColorSpace(name: CGColorSpace.sRGB),
              let raster = CGContext(data: nil, width: pixels, height: pixels,
                  bitsPerComponent: 8, bytesPerRow: pixels * 4, space: space,
                  bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return nil }
        let context = NSGraphicsContext(cgContext: raster, flipped: false)
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = context
        let bounds = NSRect(x: 0, y: 0, width: CGFloat(pixels), height: CGFloat(pixels))
        context.cgContext.clear(bounds)
        drawing.draw(in: bounds, from: .zero, operation: .sourceOver, fraction: 1)
        NSGraphicsContext.restoreGraphicsState()
        guard let rendered = raster.makeImage() else { return nil }
        let bitmap = NSBitmapImageRep(cgImage: rendered)
        bitmap.size = drawing.size
        let image = NSImage(size: drawing.size)
        image.addRepresentation(bitmap)
        image.isTemplate = false
#if DEBUG
        rasterCreationCountForTesting += 1
#endif
        return image
    }

    /// Each prepared image belongs to the bounded shared provider paint cache.
    /// The shared template cache is never recoloured or mutated.
    static func gradientImage(for kind: AgentIconKind, stops: [NSColor], background: NSColor? = nil) -> NSImage? {
        guard kind == .gemini, stops.count >= 2,
              let gradient = CGGradient(colorsSpace: CGColorSpace(name: CGColorSpace.sRGB),
                                        colors: stops.map(\.cgColor) as CFArray, locations: nil) else { return nil }
        guard let image = rasterized(make(kind, gradient: gradient)) else { return nil }
        guard let background else { return image } // Popup material is not an invented solid ground.
        return fitOpaqueGradientPixels(image, on: background)
    }

    #if DEBUG
    struct GradientFitSample {
        let elapsedNS: UInt64
        let examined: Int
        let modified: Int
        let succeeded: Bool
    }
    private(set) static var gradientFitSamplesForTesting: [GradientFitSample] = []
    private(set) static var gradientFitOperationCountForTesting = 0
    #endif

    /// ICC-aware decode only at cache creation. colorAt returns a Generic RGB
    /// NSColor even for our sRGB-tagged bitmap, so usingColorSpace on that
    /// value would brighten already-correct bytes and fit the wrong pixels.
    private static func fitOpaqueGradientPixels(_ image: NSImage, on background: NSColor) -> NSImage? {
        #if DEBUG
        gradientFitOperationCountForTesting += 1
        #endif
        let began = DispatchTime.now().uptimeNanoseconds
        var examined = 0, modified = 0, succeeded = false
        defer {
            #if DEBUG
            if gradientFitSamplesForTesting.count >= 64 { gradientFitSamplesForTesting.removeFirst() }
            gradientFitSamplesForTesting.append(.init(elapsedNS: DispatchTime.now().uptimeNanoseconds - began,
                examined: examined, modified: modified, succeeded: succeeded))
            #endif
        }
        guard let bitmap = image.representations.first as? NSBitmapImageRep,
              let source = bitmap.cgImage, source.width == 64, source.height == 64,
              let space = CGColorSpace(name: CGColorSpace.sRGB) else { return nil }
        var bytes = [UInt8](repeating: 0, count: 64 * 64 * 4)
        let decoded = bytes.withUnsafeMutableBytes { raw -> Bool in
            guard let context = CGContext(data: raw.baseAddress, width: 64, height: 64,
                bitsPerComponent: 8, bytesPerRow: 64 * 4, space: space,
                bitmapInfo: CGBitmapInfo.byteOrder32Big.rawValue | CGImageAlphaInfo.premultipliedLast.rawValue) else { return false }
            context.draw(source, in: CGRect(x: 0, y: 0, width: 64, height: 64))
            return true
        }
        guard decoded else { return nil }
        func color(at index: Int) -> NSColor {
            let alpha = CGFloat(bytes[index + 3]) / 255
            return NSColor(srgbRed: min(1, CGFloat(bytes[index]) / 255 / alpha),
                green: min(1, CGFloat(bytes[index + 1]) / 255 / alpha),
                blue: min(1, CGFloat(bytes[index + 2]) / 255 / alpha), alpha: alpha)
        }
        func store(_ color: NSColor, at index: Int) {
            let rgb = TranscriptContrast.rgb(color)
            let alphaByte = CGFloat(bytes[index + 3])
            for (offset, value) in [rgb.r, rgb.g, rgb.b].enumerated() {
                bytes[index + offset] = UInt8(clamping: Int((min(1, max(0, value)) * alphaByte).rounded()))
            }
            // The original alpha byte/mask is never changed.
        }
        for index in stride(from: 0, to: bytes.count, by: 4) {
            guard bytes[index + 3] >= 254 else { continue }
            examined += 1
            let original = color(at: index)
            let ratio = TranscriptContrast.ratio(original, background)
            guard ratio.isFinite else { return nil }
            guard ratio < 3 else { continue }
            var fitted = false
            for target in [CGFloat(3.02), 3.1, 3.5, 4.6] {
                store(legible(original, on: background, min: target), at: index)
                if TranscriptContrast.ratio(color(at: index), background) >= 3 { fitted = true; break }
            }
            if !fitted {
                let extreme = TranscriptContrast.ratio(.black, background) >= TranscriptContrast.ratio(.white, background)
                    ? NSColor.black : NSColor.white
                store(extreme, at: index)
                guard TranscriptContrast.ratio(color(at: index), background) >= 3 else { return nil }
            }
            modified += 1
        }
        succeeded = true
        guard modified > 0 else { return image } // Correct light raster stays byte-for-byte untouched.
        guard let provider = CGDataProvider(data: Data(bytes) as CFData),
              let corrected = CGImage(width: 64, height: 64, bitsPerComponent: 8, bitsPerPixel: 32,
                bytesPerRow: 64 * 4, space: space,
                bitmapInfo: CGBitmapInfo(rawValue: CGBitmapInfo.byteOrder32Big.rawValue | CGImageAlphaInfo.premultipliedLast.rawValue),
                provider: provider, decode: nil, shouldInterpolate: false, intent: .defaultIntent) else {
            succeeded = false; return nil
        }
        let result = NSImage(size: image.size)
        let representation = NSBitmapImageRep(cgImage: corrected)
        representation.size = image.size
        result.addRepresentation(representation)
        result.isTemplate = false
        return result
    }

    private static func make(_ kind: AgentIconKind, noModel: Bool = false, gradient: CGGradient? = nil) -> NSImage {
#if DEBUG
        if gradient == nil { creationCountForTesting += 1 } else { gradientCreationCountForTesting += 1 }
#endif
        let candidate = noModel ? AgentIconGeometry.processor(hollow: true) : AgentIconGeometry.path(for: kind)
        let path = candidate.flatMap { candidate -> CGPath? in
            let bounds = candidate.boundingBoxOfPath
            return bounds.isNull || bounds.isEmpty ? nil : candidate
        }
        // Fit actual vector bounds, not the padded SF-symbol canvas that
        // measured10pt ink in a16pt cache. The existing normal CPU cache stays.
        let image = NSImage(size: NSSize(width: 16, height: 16), flipped: false) { rect in
            guard let context = NSGraphicsContext.current?.cgContext else { return false }
            context.saveGState()
            defer { context.restoreGState() }
            NSColor.black.setFill()
            if let path {
                let bounds = path.boundingBoxOfPath
                guard bounds.width > 0, bounds.height > 0 else { return false }
                let scale = min((rect.width - 2) / bounds.width, (rect.height - 2) / bounds.height)
                let width = bounds.width * scale, height = bounds.height * scale
                context.translateBy(x: rect.minX + (rect.width - width) / 2,
                                    y: rect.minY + (rect.height + height) / 2)
                context.scaleBy(x: scale, y: -scale)
                context.translateBy(x: -bounds.minX, y: -bounds.minY)
                context.addPath(path)
                if let gradient {
                    context.clip(using: kind.fillRule)
                    context.drawLinearGradient(gradient,
                        start: CGPoint(x: bounds.minX, y: bounds.midY),
                        end: CGPoint(x: bounds.maxX, y: bounds.midY),
                        options: [.drawsBeforeStartLocation, .drawsAfterEndLocation])
                } else { context.fillPath(using: kind.fillRule) }
            } else {
                let text = kind.monogram as NSString
                let attributes: [NSAttributedString.Key: Any] = [
                    .font: NSFont.monospacedSystemFont(ofSize: kind.monogram.count > 1 ? 8 : 11, weight: .semibold),
                    .foregroundColor: NSColor.black,
                ]
                let measured = text.size(withAttributes: attributes)
                text.draw(at: NSPoint(x: rect.midX - measured.width / 2,
                                      y: rect.midY - measured.height / 2), withAttributes: attributes)
            }
            return true
        }
        image.isTemplate = gradient == nil
        return image
    }
}

@MainActor
private enum AgentIconGeometry {
    /// Generic processor geometry, shared by the configured and hollow forms.
    /// Pins define the optical footprint; the centre is absent when no model is known.
    static func processor(hollow: Bool) -> CGPath {
        let outline = CGMutablePath()
        outline.addRoundedRect(in: CGRect(x: 3, y: 3, width: 10, height: 10), cornerWidth: 1.2, cornerHeight: 1.2)
        for p in [CGFloat(5), 8, 11] {
            outline.move(to: CGPoint(x: p, y: 1)); outline.addLine(to: CGPoint(x: p, y: 3))
            outline.move(to: CGPoint(x: p, y: 13)); outline.addLine(to: CGPoint(x: p, y: 15))
            outline.move(to: CGPoint(x: 1, y: p)); outline.addLine(to: CGPoint(x: 3, y: p))
            outline.move(to: CGPoint(x: 13, y: p)); outline.addLine(to: CGPoint(x: 15, y: p))
        }
        let result = CGMutablePath()
        result.addPath(outline.copy(strokingWithWidth: 1.3, lineCap: .round, lineJoin: .round, miterLimit: 2))
        if !hollow { result.addRoundedRect(in: CGRect(x: 5.5, y: 5.5, width: 5, height: 5), cornerWidth: 0.7, cornerHeight: 0.7) }
        return result
    }

    private static func terminal() -> CGPath {
        let outline = CGMutablePath()
        outline.addRoundedRect(in: CGRect(x: 1, y: 2, width: 14, height: 12), cornerWidth: 1, cornerHeight: 1)
        outline.move(to: CGPoint(x: 4, y: 6)); outline.addLine(to: CGPoint(x: 6, y: 8)); outline.addLine(to: CGPoint(x: 4, y: 10))
        outline.move(to: CGPoint(x: 8, y: 10)); outline.addLine(to: CGPoint(x: 11, y: 10))
        return outline.copy(strokingWithWidth: 1.3, lineCap: .round, lineJoin: .round, miterLimit: 2)
    }

    private static func questionMark() -> CGPath {
        let hook = CGMutablePath()
        hook.move(to: CGPoint(x: 4, y: 5))
        hook.addCurve(to: CGPoint(x: 8, y: 1), control1: CGPoint(x: 4, y: 2), control2: CGPoint(x: 5.6, y: 1))
        hook.addCurve(to: CGPoint(x: 12, y: 5), control1: CGPoint(x: 10.8, y: 1), control2: CGPoint(x: 12, y: 2.5))
        hook.addCurve(to: CGPoint(x: 9.4, y: 8.5), control1: CGPoint(x: 12, y: 7), control2: CGPoint(x: 10.4, y: 7.4))
        hook.addCurve(to: CGPoint(x: 8, y: 11), control1: CGPoint(x: 8.5, y: 9.3), control2: CGPoint(x: 8, y: 9.5))
        let result = CGMutablePath()
        result.addPath(hook.copy(strokingWithWidth: 1.8, lineCap: .round, lineJoin: .round, miterLimit: 2))
        result.addEllipse(in: CGRect(x: 7.1, y: 13.2, width: 1.8, height: 1.8))
        return result
    }

    static func path(for kind: AgentIconKind) -> CGPath? {
        switch kind {
        case .claude: return claude
        case .codex: return codex
        case .gemini: return gemini
        case .antigravity: return antigravity
        case .copilot: return nil // finite CP monogram, not vendor geometry
        case .grok: return grok
        case .local: return processor(hollow: false)
        case .acp: return terminal()
        case .unknown: return questionMark()
        }
    }

    private static let claude: CGPath = {
        let p = CGMutablePath()
        p.move(to: CGPoint(x: 52.4285, y: 162.873))
        p.addLine(to: CGPoint(x: 98.7844, y: 136.879))
        p.addLine(to: CGPoint(x: 99.5485, y: 134.602))
        p.addLine(to: CGPoint(x: 98.7844, y: 133.334))
        p.addLine(to: CGPoint(x: 96.4921, y: 133.334))
        p.addLine(to: CGPoint(x: 88.7237, y: 132.862))
        p.addLine(to: CGPoint(x: 62.2346, y: 132.153))
        p.addLine(to: CGPoint(x: 39.3113, y: 131.207))
        p.addLine(to: CGPoint(x: 17.0249, y: 130.026))
        p.addLine(to: CGPoint(x: 11.4214, y: 128.844))
        p.addLine(to: CGPoint(x: 6.2, y: 121.873))
        p.addLine(to: CGPoint(x: 6.7094, y: 118.447))
        p.addLine(to: CGPoint(x: 11.4214, y: 115.257))
        p.addLine(to: CGPoint(x: 18.171, y: 115.847))
        p.addLine(to: CGPoint(x: 33.0711, y: 116.911))
        p.addLine(to: CGPoint(x: 55.485, y: 118.447))
        p.addLine(to: CGPoint(x: 71.6586, y: 119.392))
        p.addLine(to: CGPoint(x: 95.728, y: 121.873))
        p.addLine(to: CGPoint(x: 99.5485, y: 121.873))
        p.addLine(to: CGPoint(x: 100.058, y: 120.337))
        p.addLine(to: CGPoint(x: 98.7844, y: 119.392))
        p.addLine(to: CGPoint(x: 97.7656, y: 118.447))
        p.addLine(to: CGPoint(x: 74.5877, y: 102.732))
        p.addLine(to: CGPoint(x: 49.4995, y: 86.1905))
        p.addLine(to: CGPoint(x: 36.3823, y: 76.62))
        p.addLine(to: CGPoint(x: 29.3779, y: 71.7757))
        p.addLine(to: CGPoint(x: 25.8121, y: 67.2858))
        p.addLine(to: CGPoint(x: 24.2839, y: 57.3608))
        p.addLine(to: CGPoint(x: 30.6515, y: 50.2716))
        p.addLine(to: CGPoint(x: 39.3113, y: 50.8623))
        p.addLine(to: CGPoint(x: 41.4763, y: 51.4531))
        p.addLine(to: CGPoint(x: 50.2636, y: 58.1879))
        p.addLine(to: CGPoint(x: 68.9842, y: 72.7209))
        p.addLine(to: CGPoint(x: 93.4357, y: 90.6804))
        p.addLine(to: CGPoint(x: 97.0015, y: 93.6343))
        p.addLine(to: CGPoint(x: 98.4374, y: 92.6652))
        p.addLine(to: CGPoint(x: 98.6571, y: 91.9801))
        p.addLine(to: CGPoint(x: 97.0015, y: 89.2625))
        p.addLine(to: CGPoint(x: 83.757, y: 65.2772))
        p.addLine(to: CGPoint(x: 69.621, y: 40.8192))
        p.addLine(to: CGPoint(x: 63.2534, y: 30.6579))
        p.addLine(to: CGPoint(x: 61.5978, y: 24.632))
        p.addCurve(to: CGPoint(x: 60.579, y: 17.4246), control1: CGPoint(x: 60.9565, y: 22.1032), control2: CGPoint(x: 60.579, y: 20.0111))
        p.addLine(to: CGPoint(x: 67.8381, y: 7.49965))
        p.addLine(to: CGPoint(x: 71.9133, y: 6.19995))
        p.addLine(to: CGPoint(x: 81.7193, y: 7.49965))
        p.addLine(to: CGPoint(x: 85.7946, y: 11.0443))
        p.addLine(to: CGPoint(x: 91.9074, y: 24.9865))
        p.addLine(to: CGPoint(x: 101.714, y: 46.8451))
        p.addLine(to: CGPoint(x: 116.996, y: 76.62))
        p.addLine(to: CGPoint(x: 121.453, y: 85.4816))
        p.addLine(to: CGPoint(x: 123.873, y: 93.6343))
        p.addLine(to: CGPoint(x: 124.764, y: 96.1155))
        p.addLine(to: CGPoint(x: 126.292, y: 96.1155))
        p.addLine(to: CGPoint(x: 126.292, y: 94.6976))
        p.addLine(to: CGPoint(x: 127.566, y: 77.9197))
        p.addLine(to: CGPoint(x: 129.858, y: 57.3608))
        p.addLine(to: CGPoint(x: 132.15, y: 30.8942))
        p.addLine(to: CGPoint(x: 132.915, y: 23.4505))
        p.addLine(to: CGPoint(x: 136.608, y: 14.4708))
        p.addLine(to: CGPoint(x: 143.994, y: 9.62643))
        p.addLine(to: CGPoint(x: 149.725, y: 12.344))
        p.addLine(to: CGPoint(x: 154.437, y: 19.0788))
        p.addLine(to: CGPoint(x: 153.8, y: 23.4505))
        p.addLine(to: CGPoint(x: 150.998, y: 41.6463))
        p.addLine(to: CGPoint(x: 145.522, y: 70.1215))
        p.addLine(to: CGPoint(x: 141.957, y: 89.2625))
        p.addLine(to: CGPoint(x: 143.994, y: 89.2625))
        p.addLine(to: CGPoint(x: 146.414, y: 86.7813))
        p.addLine(to: CGPoint(x: 156.093, y: 74.0206))
        p.addLine(to: CGPoint(x: 172.266, y: 53.698))
        p.addLine(to: CGPoint(x: 179.398, y: 45.6635))
        p.addLine(to: CGPoint(x: 187.803, y: 36.802))
        p.addLine(to: CGPoint(x: 193.152, y: 32.5484))
        p.addLine(to: CGPoint(x: 203.34, y: 32.5484))
        p.addLine(to: CGPoint(x: 210.726, y: 43.6549))
        p.addLine(to: CGPoint(x: 207.415, y: 55.1159))
        p.addLine(to: CGPoint(x: 196.972, y: 68.3492))
        p.addLine(to: CGPoint(x: 188.312, y: 79.5739))
        p.addLine(to: CGPoint(x: 175.896, y: 96.2095))
        p.addLine(to: CGPoint(x: 168.191, y: 109.585))
        p.addLine(to: CGPoint(x: 168.882, y: 110.689))
        p.addLine(to: CGPoint(x: 170.738, y: 110.53))
        p.addLine(to: CGPoint(x: 198.755, y: 104.504))
        p.addLine(to: CGPoint(x: 213.91, y: 101.787))
        p.addLine(to: CGPoint(x: 231.994, y: 98.7149))
        p.addLine(to: CGPoint(x: 240.144, y: 102.496))
        p.addLine(to: CGPoint(x: 241.036, y: 106.395))
        p.addLine(to: CGPoint(x: 237.852, y: 114.311))
        p.addLine(to: CGPoint(x: 218.495, y: 119.037))
        p.addLine(to: CGPoint(x: 195.826, y: 123.645))
        p.addLine(to: CGPoint(x: 162.07, y: 131.592))
        p.addLine(to: CGPoint(x: 161.696, y: 131.893))
        p.addLine(to: CGPoint(x: 162.137, y: 132.547))
        p.addLine(to: CGPoint(x: 177.36, y: 133.925))
        p.addLine(to: CGPoint(x: 183.855, y: 134.279))
        p.addLine(to: CGPoint(x: 199.774, y: 134.279))
        p.addLine(to: CGPoint(x: 229.447, y: 136.524))
        p.addLine(to: CGPoint(x: 237.215, y: 141.605))
        p.addLine(to: CGPoint(x: 241.8, y: 147.867))
        p.addLine(to: CGPoint(x: 241.036, y: 152.711))
        p.addLine(to: CGPoint(x: 229.065, y: 158.737))
        p.addLine(to: CGPoint(x: 213.019, y: 154.956))
        p.addLine(to: CGPoint(x: 175.45, y: 145.977))
        p.addLine(to: CGPoint(x: 162.587, y: 142.787))
        p.addLine(to: CGPoint(x: 160.805, y: 142.787))
        p.addLine(to: CGPoint(x: 160.805, y: 143.85))
        p.addLine(to: CGPoint(x: 171.502, y: 154.366))
        p.addLine(to: CGPoint(x: 191.242, y: 172.089))
        p.addLine(to: CGPoint(x: 215.82, y: 195.011))
        p.addLine(to: CGPoint(x: 217.094, y: 200.682))
        p.addLine(to: CGPoint(x: 213.91, y: 205.172))
        p.addLine(to: CGPoint(x: 210.599, y: 204.699))
        p.addLine(to: CGPoint(x: 188.949, y: 188.394))
        p.addLine(to: CGPoint(x: 180.544, y: 181.069))
        p.addLine(to: CGPoint(x: 161.696, y: 165.118))
        p.addLine(to: CGPoint(x: 160.422, y: 165.118))
        p.addLine(to: CGPoint(x: 160.422, y: 166.772))
        p.addLine(to: CGPoint(x: 164.752, y: 173.152))
        p.addLine(to: CGPoint(x: 187.803, y: 207.771))
        p.addLine(to: CGPoint(x: 188.949, y: 218.405))
        p.addLine(to: CGPoint(x: 187.294, y: 221.832))
        p.addLine(to: CGPoint(x: 181.308, y: 223.959))
        p.addLine(to: CGPoint(x: 174.813, y: 222.777))
        p.addLine(to: CGPoint(x: 161.187, y: 203.754))
        p.addLine(to: CGPoint(x: 147.305, y: 182.486))
        p.addLine(to: CGPoint(x: 136.098, y: 163.345))
        p.addLine(to: CGPoint(x: 134.745, y: 164.2))
        p.addLine(to: CGPoint(x: 128.075, y: 235.42))
        p.addLine(to: CGPoint(x: 125.019, y: 239.082))
        p.addLine(to: CGPoint(x: 117.887, y: 241.8))
        p.addLine(to: CGPoint(x: 111.902, y: 237.31))
        p.addLine(to: CGPoint(x: 108.718, y: 229.984))
        p.addLine(to: CGPoint(x: 111.902, y: 215.452))
        p.addLine(to: CGPoint(x: 115.722, y: 196.547))
        p.addLine(to: CGPoint(x: 118.779, y: 181.541))
        p.addLine(to: CGPoint(x: 121.58, y: 162.873))
        p.addLine(to: CGPoint(x: 123.291, y: 156.636))
        p.addLine(to: CGPoint(x: 123.14, y: 156.219))
        p.addLine(to: CGPoint(x: 121.773, y: 156.449))
        p.addLine(to: CGPoint(x: 107.699, y: 175.752))
        p.addLine(to: CGPoint(x: 86.304, y: 204.699))
        p.addLine(to: CGPoint(x: 69.3663, y: 222.777))
        p.addLine(to: CGPoint(x: 65.291, y: 224.431))
        p.addLine(to: CGPoint(x: 58.2867, y: 220.768))
        p.addLine(to: CGPoint(x: 58.9235, y: 214.27))
        p.addLine(to: CGPoint(x: 62.8713, y: 208.48))
        p.addLine(to: CGPoint(x: 86.304, y: 178.705))
        p.addLine(to: CGPoint(x: 100.44, y: 160.155))
        p.addLine(to: CGPoint(x: 109.551, y: 149.507))
        p.addLine(to: CGPoint(x: 109.462, y: 147.967))
        p.addLine(to: CGPoint(x: 108.959, y: 147.924))
        p.addLine(to: CGPoint(x: 46.6977, y: 188.512))
        p.addLine(to: CGPoint(x: 35.6182, y: 189.93))
        p.addLine(to: CGPoint(x: 30.7788, y: 185.44))
        p.addLine(to: CGPoint(x: 31.4156, y: 178.115))
        p.addLine(to: CGPoint(x: 33.7079, y: 175.752))
        p.addLine(to: CGPoint(x: 52.4285, y: 162.873))
        p.closeSubpath()
        return p
    }()

    private static let codex: CGPath = {
        let p = CGMutablePath()
        p.move(to: CGPoint(x: 252.794, y: 108.802))
        p.addCurve(to: CGPoint(x: 351.148, y: 135.135), control1: CGPoint(x: 289.191, y: 99.0484), control2: CGPoint(x: 326.265, y: 110.305))
        p.addCurve(to: CGPoint(x: 449.492, y: 161.505), control1: CGPoint(x: 385.113, y: 126.072), control2: CGPoint(x: 422.85, y: 134.862))
        p.addCurve(to: CGPoint(x: 475.862, y: 259.85), control1: CGPoint(x: 476.136, y: 188.149), control2: CGPoint(x: 484.925, y: 225.888))
        p.addLine(to: CGPoint(x: 475.862, y: 259.854))
        p.addCurve(to: CGPoint(x: 502.198, y: 358.207), control1: CGPoint(x: 500.696, y: 284.735), control2: CGPoint(x: 511.95, y: 321.81))
        p.addCurve(to: CGPoint(x: 430.215, y: 430.217), control1: CGPoint(x: 492.447, y: 394.602), control2: CGPoint(x: 464.161, y: 421.084))
        p.addCurve(to: CGPoint(x: 358.206, y: 502.199), control1: CGPoint(x: 421.083, y: 464.162), control2: CGPoint(x: 394.603, y: 492.448))
        p.addCurve(to: CGPoint(x: 259.852, y: 475.864), control1: CGPoint(x: 321.812, y: 511.951), control2: CGPoint(x: 284.734, y: 500.693))
        p.addCurve(to: CGPoint(x: 161.507, y: 449.495), control1: CGPoint(x: 225.887, y: 484.927), control2: CGPoint(x: 188.15, y: 476.137))
        p.addCurve(to: CGPoint(x: 135.136, y: 351.149), control1: CGPoint(x: 134.864, y: 422.851), control2: CGPoint(x: 126.073, y: 385.111))
        p.addCurve(to: CGPoint(x: 108.801, y: 252.795), control1: CGPoint(x: 110.304, y: 326.266), control2: CGPoint(x: 99.0496, y: 289.192))
        p.addCurve(to: CGPoint(x: 180.784, y: 180.785), control1: CGPoint(x: 118.552, y: 216.4), control2: CGPoint(x: 146.84, y: 189.918))
        p.addCurve(to: CGPoint(x: 252.794, y: 108.802), control1: CGPoint(x: 189.917, y: 146.841), control2: CGPoint(x: 216.396, y: 118.553))
        p.closeSubpath()
        p.move(to: CGPoint(x: 374.292, y: 407.145))
        p.addCurve(to: CGPoint(x: 368.517, y: 417.148), control1: CGPoint(x: 374.292, y: 411.271), control2: CGPoint(x: 372.092, y: 415.086))
        p.addLine(to: CGPoint(x: 283.723, y: 466.102))
        p.addCurve(to: CGPoint(x: 352.217, y: 479.852), control1: CGPoint(x: 302.487, y: 480.585), control2: CGPoint(x: 327.555, y: 486.459))
        p.addCurve(to: CGPoint(x: 410.555, y: 405.006), control1: CGPoint(x: 386.997, y: 470.532), control2: CGPoint(x: 410.068, y: 439.312))
        p.addLine(to: CGPoint(x: 410.555, y: 317.717))
        p.addCurve(to: CGPoint(x: 406.843, y: 311.303), control1: CGPoint(x: 410.555, y: 315.08), control2: CGPoint(x: 409.125, y: 312.621))
        p.addLine(to: CGPoint(x: 374.292, y: 292.509))
        p.addLine(to: CGPoint(x: 374.292, y: 407.145))
        p.closeSubpath()
        p.move(to: CGPoint(x: 251.868, y: 415.897))
        p.addCurve(to: CGPoint(x: 240.317, y: 415.897), control1: CGPoint(x: 248.296, y: 417.959), control2: CGPoint(x: 243.893, y: 417.959))
        p.addLine(to: CGPoint(x: 155.526, y: 366.942))
        p.addCurve(to: CGPoint(x: 177.866, y: 433.136), control1: CGPoint(x: 152.366, y: 390.436), control2: CGPoint(x: 159.811, y: 415.08))
        p.addLine(to: CGPoint(x: 177.863, y: 433.136))
        p.addCurve(to: CGPoint(x: 271.85, y: 446.232), control1: CGPoint(x: 203.325, y: 458.594), control2: CGPoint(x: 241.896, y: 462.962))
        p.addLine(to: CGPoint(x: 347.449, y: 402.586))
        p.addCurve(to: CGPoint(x: 351.148, y: 396.163), control1: CGPoint(x: 349.735, y: 401.268), control2: CGPoint(x: 351.148, y: 398.8))
        p.addLine(to: CGPoint(x: 351.148, y: 358.579))
        p.addLine(to: CGPoint(x: 251.868, y: 415.897))
        p.closeSubpath()
        p.move(to: CGPoint(x: 368.602, y: 220.628))
        p.addCurve(to: CGPoint(x: 361.191, y: 220.637), control1: CGPoint(x: 366.319, y: 219.309), control2: CGPoint(x: 363.474, y: 219.318))
        p.addLine(to: CGPoint(x: 328.641, y: 239.431))
        p.addLine(to: CGPoint(x: 427.921, y: 296.749))
        p.addCurve(to: CGPoint(x: 433.697, y: 306.752), control1: CGPoint(x: 431.496, y: 298.811), control2: CGPoint(x: 433.697, y: 302.627))
        p.addLine(to: CGPoint(x: 433.697, y: 404.661))
        p.addCurve(to: CGPoint(x: 479.851, y: 352.218), control1: CGPoint(x: 455.622, y: 395.654), control2: CGPoint(x: 473.244, y: 376.881))
        p.addCurve(to: CGPoint(x: 444.201, y: 264.274), control1: CGPoint(x: 489.169, y: 317.442), control2: CGPoint(x: 473.668, y: 281.85))
        p.addLine(to: CGPoint(x: 368.602, y: 220.628))
        p.closeSubpath()
        p.move(to: CGPoint(x: 177.303, y: 206.34))
        p.addCurve(to: CGPoint(x: 131.148, y: 258.783), control1: CGPoint(x: 155.377, y: 215.348), control2: CGPoint(x: 137.756, y: 234.122))
        p.addCurve(to: CGPoint(x: 166.799, y: 346.727), control1: CGPoint(x: 121.832, y: 293.561), control2: CGPoint(x: 137.331, y: 329.153))
        p.addLine(to: CGPoint(x: 242.398, y: 390.373))
        p.addCurve(to: CGPoint(x: 249.807, y: 390.366), control1: CGPoint(x: 244.68, y: 391.692), control2: CGPoint(x: 247.525, y: 391.684))
        p.addLine(to: CGPoint(x: 282.357, y: 371.572))
        p.addLine(to: CGPoint(x: 183.078, y: 314.253))
        p.addCurve(to: CGPoint(x: 177.303, y: 304.251), control1: CGPoint(x: 179.504, y: 312.189), control2: CGPoint(x: 177.303, y: 308.375))
        p.addLine(to: CGPoint(x: 177.303, y: 206.34))
        p.closeSubpath()
        p.move(to: CGPoint(x: 259.849, y: 279.145))
        p.addLine(to: CGPoint(x: 259.849, y: 331.858))
        p.addLine(to: CGPoint(x: 305.5, y: 358.213))
        p.addLine(to: CGPoint(x: 351.15, y: 331.858))
        p.addLine(to: CGPoint(x: 351.15, y: 279.145))
        p.addLine(to: CGPoint(x: 305.5, y: 252.789))
        p.addLine(to: CGPoint(x: 259.849, y: 279.145))
        p.closeSubpath()
        p.move(to: CGPoint(x: 327.276, y: 144.9))
        p.addCurve(to: CGPoint(x: 258.782, y: 131.15), control1: CGPoint(x: 308.512, y: 130.418), control2: CGPoint(x: 283.445, y: 124.543))
        p.addCurve(to: CGPoint(x: 200.445, y: 205.995), control1: CGPoint(x: 224.002, y: 140.471), control2: CGPoint(x: 200.931, y: 171.691))
        p.addLine(to: CGPoint(x: 200.445, y: 293.286))
        p.addCurve(to: CGPoint(x: 204.158, y: 299.7), control1: CGPoint(x: 200.445, y: 295.923), control2: CGPoint(x: 201.875, y: 298.381))
        p.addLine(to: CGPoint(x: 236.707, y: 318.493))
        p.addLine(to: CGPoint(x: 236.707, y: 203.856))
        p.addCurve(to: CGPoint(x: 242.483, y: 193.853), control1: CGPoint(x: 236.707, y: 199.731), control2: CGPoint(x: 238.909, y: 195.916))
        p.addLine(to: CGPoint(x: 327.276, y: 144.9))
        p.closeSubpath()
        p.move(to: CGPoint(x: 433.137, y: 177.867))
        p.addCurve(to: CGPoint(x: 339.149, y: 164.769), control1: CGPoint(x: 407.675, y: 152.407), control2: CGPoint(x: 369.103, y: 148.038))
        p.addLine(to: CGPoint(x: 263.55, y: 208.415))
        p.addCurve(to: CGPoint(x: 259.852, y: 214.838), control1: CGPoint(x: 261.265, y: 209.734), control2: CGPoint(x: 259.852, y: 212.202))
        p.addLine(to: CGPoint(x: 259.852, y: 252.423))
        p.addLine(to: CGPoint(x: 359.132, y: 195.105))
        p.addCurve(to: CGPoint(x: 370.682, y: 195.105), control1: CGPoint(x: 362.703, y: 193.041), control2: CGPoint(x: 367.108, y: 193.041))
        p.addLine(to: CGPoint(x: 455.473, y: 244.06))
        p.addCurve(to: CGPoint(x: 433.135, y: 177.867), control1: CGPoint(x: 458.635, y: 220.567), control2: CGPoint(x: 451.189, y: 195.922))
        p.addLine(to: CGPoint(x: 433.137, y: 177.867))
        p.closeSubpath()
        return p
    }()

    private static let gemini: CGPath = {
        let p = CGMutablePath()
        p.move(to: CGPoint(x: 164.93, y: 86.68))
        p.addCurve(to: CGPoint(x: 129.33, y: 62.67), control1: CGPoint(x: 151.37, y: 80.84), control2: CGPoint(x: 139.51, y: 72.84))
        p.addCurve(to: CGPoint(x: 105.32, y: 27.07), control1: CGPoint(x: 119.16, y: 52.5), control2: CGPoint(x: 111.15, y: 40.63))
        p.addCurve(to: CGPoint(x: 99.9, y: 11.05), control1: CGPoint(x: 103.09, y: 21.88), control2: CGPoint(x: 101.28, y: 16.53))
        p.addCurve(to: CGPoint(x: 96, y: 8), control1: CGPoint(x: 99.45, y: 9.26), control2: CGPoint(x: 97.85, y: 8))
        p.addCurve(to: CGPoint(x: 92.1, y: 11.05), control1: CGPoint(x: 94.15, y: 8), control2: CGPoint(x: 92.55, y: 9.26))
        p.addCurve(to: CGPoint(x: 86.68, y: 27.07), control1: CGPoint(x: 90.72, y: 16.53), control2: CGPoint(x: 88.92, y: 21.86))
        p.addCurve(to: CGPoint(x: 62.67, y: 62.67), control1: CGPoint(x: 80.84, y: 40.63), control2: CGPoint(x: 72.84, y: 52.5))
        p.addCurve(to: CGPoint(x: 27.07, y: 86.68), control1: CGPoint(x: 52.5, y: 72.83), control2: CGPoint(x: 40.63, y: 80.84))
        p.addCurve(to: CGPoint(x: 11.05, y: 92.1), control1: CGPoint(x: 21.88, y: 88.91), control2: CGPoint(x: 16.53, y: 90.72))
        p.addCurve(to: CGPoint(x: 8, y: 96), control1: CGPoint(x: 9.26, y: 92.55), control2: CGPoint(x: 8, y: 94.15))
        p.addCurve(to: CGPoint(x: 11.05, y: 99.9), control1: CGPoint(x: 8, y: 97.85), control2: CGPoint(x: 9.26, y: 99.45))
        p.addCurve(to: CGPoint(x: 27.07, y: 105.32), control1: CGPoint(x: 16.53, y: 101.28), control2: CGPoint(x: 21.86, y: 103.08))
        p.addCurve(to: CGPoint(x: 62.67, y: 129.33), control1: CGPoint(x: 40.63, y: 111.16), control2: CGPoint(x: 52.49, y: 119.16))
        p.addCurve(to: CGPoint(x: 86.68, y: 164.93), control1: CGPoint(x: 72.84, y: 139.5), control2: CGPoint(x: 80.85, y: 151.37))
        p.addCurve(to: CGPoint(x: 92.1, y: 180.95), control1: CGPoint(x: 88.92, y: 170.13), control2: CGPoint(x: 90.72, y: 175.47))
        p.addCurve(to: CGPoint(x: 96, y: 184), control1: CGPoint(x: 92.548626909, y: 182.73950449), control2: CGPoint(x: 94.155121865, y: 183.99586593))
        p.addCurve(to: CGPoint(x: 99.9, y: 180.95), control1: CGPoint(x: 97.85, y: 184), control2: CGPoint(x: 99.45, y: 182.74))
        p.addCurve(to: CGPoint(x: 105.32, y: 164.93), control1: CGPoint(x: 101.28, y: 175.47), control2: CGPoint(x: 103.08, y: 170.14))
        p.addCurve(to: CGPoint(x: 129.33, y: 129.33), control1: CGPoint(x: 111.16, y: 151.37), control2: CGPoint(x: 119.16, y: 139.51))
        p.addCurve(to: CGPoint(x: 164.93, y: 105.32), control1: CGPoint(x: 139.5, y: 119.16), control2: CGPoint(x: 151.37, y: 111.15))
        p.addCurve(to: CGPoint(x: 180.95, y: 99.9), control1: CGPoint(x: 170.13, y: 103.08), control2: CGPoint(x: 175.47, y: 101.28))
        p.addCurve(to: CGPoint(x: 184, y: 96), control1: CGPoint(x: 182.73950449, y: 99.451373091), control2: CGPoint(x: 183.99586593, y: 97.844878135))
        p.addCurve(to: CGPoint(x: 180.95, y: 92.1), control1: CGPoint(x: 184, y: 94.15), control2: CGPoint(x: 182.74, y: 92.55))
        p.addCurve(to: CGPoint(x: 164.93, y: 86.68), control1: CGPoint(x: 175.47, y: 90.72), control2: CGPoint(x: 170.14, y: 88.92))
        return p
    }()

    private static let antigravity: CGPath = {
        let p = CGMutablePath()
        p.move(to: CGPoint(x: 89.6992, y: 93.695))
        p.addCurve(to: CGPoint(x: 94.9492, y: 88.445), control1: CGPoint(x: 94.3659, y: 97.195), control2: CGPoint(x: 101.366, y: 94.8617))
        p.addCurve(to: CGPoint(x: 55.8659, y: 18.445), control1: CGPoint(x: 75.6992, y: 69.7783), control2: CGPoint(x: 79.7825, y: 18.445))
        p.addCurve(to: CGPoint(x: 16.7825, y: 88.445), control1: CGPoint(x: 31.9492, y: 18.445), control2: CGPoint(x: 36.0325, y: 69.7783))
        p.addCurve(to: CGPoint(x: 22.0325, y: 93.695), control1: CGPoint(x: 9.78251, y: 95.445), control2: CGPoint(x: 17.3658, y: 97.195))
        p.addCurve(to: CGPoint(x: 55.8659, y: 59.8617), control1: CGPoint(x: 40.1159, y: 81.445), control2: CGPoint(x: 38.9492, y: 59.8617))
        p.addCurve(to: CGPoint(x: 89.6992, y: 93.695), control1: CGPoint(x: 72.7825, y: 59.8617), control2: CGPoint(x: 71.6159, y: 81.445))
        p.closeSubpath()
        return p
    }()

    private static let grok: CGPath = {
        let p = CGMutablePath()
        p.move(to: CGPoint(x: 210.484, y: 312.759))
        p.addLine(to: CGPoint(x: 343.465, y: 210.383))
        p.addCurve(to: CGPoint(x: 362.408, y: 215.117), control1: CGPoint(x: 349.984, y: 205.364), control2: CGPoint(x: 359.302, y: 207.322))
        p.addCurve(to: CGPoint(x: 338.925, y: 339.563), control1: CGPoint(x: 378.758, y: 256.231), control2: CGPoint(x: 371.454, y: 305.64))
        p.addCurve(to: CGPoint(x: 219.768, y: 363.983), control1: CGPoint(x: 306.397, y: 373.487), control2: CGPoint(x: 261.137, y: 380.927))
        p.addLine(to: CGPoint(x: 174.577, y: 385.803))
        p.addCurve(to: CGPoint(x: 367.289, y: 369.251), control1: CGPoint(x: 239.394, y: 432.008), control2: CGPoint(x: 318.104, y: 420.581))
        p.addCurve(to: CGPoint(x: 407.088, y: 223.091), control1: CGPoint(x: 406.303, y: 328.564), control2: CGPoint(x: 418.386, y: 273.104))
        p.addLine(to: CGPoint(x: 407.19, y: 223.198))
        p.addCurve(to: CGPoint(x: 453.03, y: 60.3072), control1: CGPoint(x: 390.807, y: 149.726), control2: CGPoint(x: 411.218, y: 120.359))
        p.addCurve(to: CGPoint(x: 456, y: 56), control1: CGPoint(x: 454.02, y: 58.8833), control2: CGPoint(x: 455.01, y: 57.4595))
        p.addLine(to: CGPoint(x: 400.978, y: 113.382))
        p.addLine(to: CGPoint(x: 400.978, y: 113.204))
        p.addLine(to: CGPoint(x: 210.45, y: 312.794))
        p.move(to: CGPoint(x: 183.042, y: 337.641))
        p.addCurve(to: CGPoint(x: 184.236, y: 178.203), control1: CGPoint(x: 136.519, y: 291.294), control2: CGPoint(x: 144.54, y: 219.567))
        p.addCurve(to: CGPoint(x: 303.666, y: 153.464), control1: CGPoint(x: 213.59, y: 147.59), control2: CGPoint(x: 261.683, y: 135.096))
        p.addLine(to: CGPoint(x: 348.755, y: 131.75))
        p.addCurve(to: CGPoint(x: 318.275, y: 114.414), control1: CGPoint(x: 340.632, y: 125.627), control2: CGPoint(x: 330.221, y: 119.042))
        p.addCurve(to: CGPoint(x: 155.735, y: 148.516), control1: CGPoint(x: 264.277, y: 91.2407), control2: CGPoint(x: 199.63, y: 102.774))
        p.addCurve(to: CGPoint(x: 123.036, y: 318.027), control1: CGPoint(x: 113.513, y: 192.549), control2: CGPoint(x: 100.236, y: 260.254))
        p.addCurve(to: CGPoint(x: 84.0229, y: 422.575), control1: CGPoint(x: 140.069, y: 361.206), control2: CGPoint(x: 112.148, y: 391.748))
        p.addCurve(to: CGPoint(x: 56, y: 456), control1: CGPoint(x: 74.0561, y: 433.503), control2: CGPoint(x: 64.0553, y: 444.431))
        p.addLine(to: CGPoint(x: 183.007, y: 337.677))
        return p
    }()
}
