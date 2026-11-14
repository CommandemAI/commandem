import AppKit
import SwiftUI

/// State inputs are value projections of the existing project/chat policy.
/// Unread board counts remain a separate existing numeric badge.
/// Preserve the sidebar's attention > waiting > active priority, separately
/// from the three geometric states (attention/waiting are both solid at Off).
enum IconStatusBadgeSignal: CaseIterable, Hashable {
    case idle, working, waiting, attention
    static func project(attention: Bool, waiting: Bool, active: Bool) -> Self {
        attention ? .attention : waiting ? .waiting : active ? .working : .idle
    }
    static func chat(busy: Bool, pendingConfirm: Bool, pendingPlan: Bool) -> Self {
        project(attention: pendingConfirm || pendingPlan, waiting: false, active: busy)
    }
    var state: IconStatusBadgeState {
        switch self { case .idle: return .idle; case .working: return .working; case .waiting, .attention: return .needsYou }
    }
}

enum IconStatusBadgeState: Equatable {
    case idle, working, needsYou
    /// Compatibility for existing row callers; production supplies typed state.
    static func projectLabel(_ text: String) -> Self {
        switch text {
        case "idle": return .idle
        case "active": return .working
        default: return .needsYou
        }
    }
    static func project(attention: Bool, waiting: Bool, active: Bool) -> Self {
        IconStatusBadgeSignal.project(attention: attention, waiting: waiting, active: active).state
    }
    static func chat(busy: Bool, pendingConfirm: Bool, pendingPlan: Bool) -> Self {
        IconStatusBadgeSignal.chat(busy: busy, pendingConfirm: pendingConfirm, pendingPlan: pendingPlan).state
    }
}
enum IconStatusBadgeForm: Equatable { case solid, ring }
enum IconStatusBadgeAppearance {
    /// ONE existing sidebar status rule, reused by native tabs. Standard
    /// waiting keeps yellow; CVD/stoplight waiting uses their warn role.
    static func statusColour(signal: IconStatusBadgeSignal, style: StatusPaletteStyle,
                             theme: LoadedTheme?) -> Color {
        switch signal {
        case .idle: return .secondary
        case .attention: return StatusPalette.color(style == .stoplight ? .bad : .warn, style: style, theme: theme)
        case .waiting: return style == .standard ? .yellow : StatusPalette.color(.warn, style: style, theme: theme)
        case .working: return StatusPalette.color(style == .stoplight ? .good : .info, style: style, theme: theme)
        }
    }

    private struct InkKey: Hashable { let red: CGFloat; let green: CGFloat; let blue: CGFloat }
    @MainActor private static var neutralInks: [InkKey: NSColor] = [:]

    /// The explicit, resolved row/chip ground is the complete cache key. A
    /// neutral seed stays achromatic even for an imported, chromatic theme.
    @MainActor static func ink(colour: NSColor, ground: NSColor, level: ChatColourLevel) -> NSColor {
        guard level == .off else { return colour }
        let rgb = TranscriptContrast.rgb(ground)
        let key = InkKey(red: rgb.r, green: rgb.g, blue: rgb.b)
        if let hit = neutralInks[key] { return hit }
        let ink = legible(NSColor(srgbRed: 0.5, green: 0.5, blue: 0.5, alpha: 1), on: ground, min: 3)
        if neutralInks.count >= 16 { neutralInks.removeAll(keepingCapacity: true) }
        neutralInks[key] = ink
        return ink
    }
    /// Off communicates existing state without hue; other levels retain the solid mark.
    static func form(state: IconStatusBadgeState, level: ChatColourLevel) -> IconStatusBadgeForm? {
        state == .idle ? nil : level == .off && state == .working ? .ring : .solid
    }
}

/// Ratios of the owner's existing collapsed28pt-avatar treatment.
enum IconStatusBadgeGeometry {
    static let referenceSide: CGFloat = 28
    struct Metrics: Equatable {
        let diameter: CGFloat
        let ringWidth: CGFloat
        let offset: CGFloat
    }
    static func metrics(for iconSide: CGFloat) -> Metrics {
        let scale = iconSide / referenceSide
        return Metrics(diameter: 9 * scale, ringWidth: 1.5 * scale, offset: 2 * scale)
    }
    static func frame(on icon: CGRect, flipped: Bool) -> CGRect {
        let m = metrics(for: min(icon.width, icon.height))
        return CGRect(x: icon.maxX - m.diameter + m.offset,
                      y: flipped ? icon.maxY - m.diameter + m.offset : icon.minY - m.offset,
                      width: m.diameter, height: m.diameter)
    }
}

struct IconStatusBadge: View {
    let colour: Color
    let ground: Color
    let iconSide: CGFloat
    var state: IconStatusBadgeState = .working
    @AppStorage(TranscriptLookPrefs.colourKey) private var storedColourLevel = ChatColourLevel.chatDefault.rawValue
    @Environment(\.colorScheme) private var colourScheme

    private var colourLevel: ChatColourLevel {
        ChatColourLevel(rawValue: storedColourLevel) ?? .chatDefault
    }
    private var ink: Color {
        var value = NSColor(colour)
        var background = NSColor(ground)
        NSAppearance(named: colourScheme == .dark ? .darkAqua : .aqua)?.performAsCurrentDrawingAppearance {
            value = value.usingColorSpace(.sRGB) ?? value
            background = background.usingColorSpace(.sRGB) ?? background
        }
        return Color(nsColor: IconStatusBadgeAppearance.ink(colour: value, ground: background, level: colourLevel))
    }
    var body: some View {
        let m = IconStatusBadgeGeometry.metrics(for: iconSide)
        let form = IconStatusBadgeAppearance.form(state: state, level: colourLevel)
        ZStack {
            if form == .solid {
                Circle().fill(ink)
                    .overlay(Circle().stroke(ground, lineWidth: m.ringWidth))
            } else if form == .ring {
                // Ground cut-out keeps the one existing geometry readable over
                // any avatar, without filling the hollow centre.
                Circle().stroke(ground, lineWidth: m.ringWidth)
                Circle().stroke(ink, lineWidth: m.ringWidth * 0.6)
            }
        }
        .frame(width: m.diameter, height: m.diameter)
        .offset(x: m.offset, y: m.offset)
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

/// The same centred, ratio-scaled stroke as the actual SwiftUI badge.
@MainActor
final class NativeIconStatusBadge: NSView {
    private let cutout = CAShapeLayer()
    private let disc = CAShapeLayer()
    private var form: IconStatusBadgeForm? = .solid
    private let iconSide: CGFloat
    init(iconSide: CGFloat) {
        self.iconSide = iconSide
        super.init(frame: .zero)
        wantsLayer = true
        layer?.masksToBounds = false
        layer?.addSublayer(cutout)
        layer?.addSublayer(disc)
        setAccessibilityElement(false)
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
    override func layout() {
        super.layout()
        cutout.frame = bounds
        disc.frame = bounds
        let metrics = IconStatusBadgeGeometry.metrics(for: iconSide)
        // Keep the physical circle exact when Auto Layout pixel-snaps its view.
        let circle = CGRect(x: bounds.midX - metrics.diameter / 2,
                            y: bounds.midY - metrics.diameter / 2,
                            width: metrics.diameter, height: metrics.diameter)
        disc.path = CGPath(ellipseIn: circle, transform: nil)
        cutout.path = disc.path
        cutout.lineWidth = metrics.ringWidth
        disc.lineWidth = metrics.ringWidth * (form == .ring ? 0.6 : 1)
    }
    func update(colour: NSColor, ground: NSColor, state: IconStatusBadgeState = .working,
                level: ChatColourLevel = .calm) {
        form = IconStatusBadgeAppearance.form(state: state, level: level)
        let ink = IconStatusBadgeAppearance.ink(colour: colour, ground: ground, level: level)
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        cutout.isHidden = form != .ring
        cutout.fillColor = NSColor.clear.cgColor
        cutout.strokeColor = ground.cgColor
        disc.isHidden = form == nil
        disc.fillColor = (form == .ring ? NSColor.clear : ink).cgColor
        disc.strokeColor = (form == .ring ? ink : ground).cgColor
        disc.lineWidth = IconStatusBadgeGeometry.metrics(for: iconSide).ringWidth * (form == .ring ? 0.6 : 1)
        CATransaction.commit()
    }
    // Passive reads of the actual layer, for native geometry/legacy-test ports.
    var fillColorForTesting: CGColor? { disc.fillColor }
    var ringWidthForTesting: CGFloat { disc.lineWidth }
    var strokeColorForTesting: CGColor? { disc.strokeColor }
#if DEBUG
    /// Actual configured shape-layer path, expressed in this view's coordinates.
    /// This does not recalculate the intended geometry or force a layout pass.
    var drawnPathBoundsForTesting: CGRect? {
        guard let path = disc.path, let layer else { return nil }
        return disc.convert(path.boundingBoxOfPath, to: layer)
    }
#endif
}

/// The bar resolves this value table once per apply. Its exact resolved RGBA
/// key also follows imported status tokens and native appearance changes.
@MainActor
final class NativeIconStatusColours {
    private struct Key: Hashable { let style: String; let dark: Bool; let rgba: [CGFloat] }
    private static var cache: [Key: NativeIconStatusColours] = [:]
    private let colours: [IconStatusBadgeSignal: NSColor]
    private init(_ colours: [IconStatusBadgeSignal: NSColor]) { self.colours = colours }
    func ink(_ signal: IconStatusBadgeSignal) -> NSColor { colours[signal] ?? .secondaryLabelColor }
    static func resolve(style: StatusPaletteStyle, theme: LoadedTheme?, dark: Bool) -> NativeIconStatusColours {
        var colours: [IconStatusBadgeSignal: NSColor] = [:]
        NSAppearance(named: dark ? .darkAqua : .aqua)?.performAsCurrentDrawingAppearance {
            for signal in IconStatusBadgeSignal.allCases {
                let value = NSColor(IconStatusBadgeAppearance.statusColour(signal: signal, style: style, theme: theme))
                colours[signal] = value.usingColorSpace(.sRGB) ?? value
            }
        }
        let components = IconStatusBadgeSignal.allCases.flatMap { signal -> [CGFloat] in
            let value = colours[signal] ?? .secondaryLabelColor
            let rgb = TranscriptContrast.rgb(value)
            return [rgb.r, rgb.g, rgb.b, value.alphaComponent]
        }
        let key = Key(style: style.rawValue, dark: dark, rgba: components)
        if let hit = cache[key] { return hit }
        let value = NativeIconStatusColours(colours)
        if cache.count >= 16 { cache.removeAll(keepingCapacity: true) }
        cache[key] = value
        return value
    }
}
