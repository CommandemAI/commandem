import AppKit
import SwiftUI

/// Overview-only presentation inputs. Source counts, trust and routes remain in
/// the existing model. The colour solver is fitted to the card actually drawn.
struct OverviewAppearance {
    let palette: TranscriptPalette
    let level: ChatColourLevel
    let card: NSColor
    let primary: Color
    let secondary: Color
    let heading: Color
    private let states: [TranscriptPalette.Token: Color]
    private let capsuleInks: [TranscriptPalette.Token: Color]
    var key: String { palette.key + "/overview/" + level.rawValue }
    init(palette: TranscriptPalette, level: ChatColourLevel) {
        self.palette = palette; self.level = level; self.card = palette.cardBackground
        let ground = palette.cardBackground
        primary = Color(nsColor: legible(palette.color(.ink), on: ground))
        let secondaryInk = Color(nsColor: legible(palette.color(.meta), on: ground))
        secondary = secondaryInk
        heading = Color(nsColor: legible(palette.color(level.atLeast(.balanced) ? .heading : .ink), on: ground))
        var fitted: [TranscriptPalette.Token: Color] = [:]
        for token in [TranscriptPalette.Token.good, .bad, .warn, .info] {
            fitted[token] = Color(nsColor: legible(palette.color(level.atLeast(.balanced) ? token : .meta), on: ground))
        }
        states = fitted
        // Fit caption ink to its actual old tint-on-card ground, once in the
        // cached appearance. The tint itself stays the state/secondary ink.
        var capsule: [TranscriptPalette.Token: Color] = [:]
        for token in [TranscriptPalette.Token.meta, .warn, .bad, .good] {
            let base = token == .meta ? secondaryInk : (fitted[token] ?? secondaryInk)
            let baseInk = NSColor(base)
            let alpha: CGFloat = token == .meta ? 0.12 : 0.16
            let capsuleGround = TranscriptContrast.blend(baseInk, over: ground, alpha: alpha)
            capsule[token] = Color(nsColor: legible(baseInk, on: capsuleGround))
        }
        capsuleInks = capsule
    }
    func state(_ token: TranscriptPalette.Token) -> Color { states[token] ?? secondary }
    func tone(_ tone: HomeTone) -> Color {
        switch tone {
        case .needsYou: return state(.warn)
        case .failed: return state(.bad)
        case .good: return state(.good)
        case .neutral: return secondary
        }
    }
    /// Opaque caption ink for a capsule; the capsule tint remains tone(_).
    func capsuleInk(_ tone: HomeTone) -> Color {
        switch tone {
        case .needsYou: return capsuleInks[.warn] ?? secondary
        case .failed: return capsuleInks[.bad] ?? secondary
        case .good: return capsuleInks[.good] ?? secondary
        case .neutral: return capsuleInks[.meta] ?? secondary
        }
    }
    func agentState(_ row: OverviewAgentRow) -> Color {
        // Finite existing presentation labels only; no new liveness or outcome inference.
        if row.stateLabel == "Running" || row.stateLabel == "Working" { return state(.info) }
        return tone(row.stateTone)
    }
    @MainActor private static var cache: [String: OverviewAppearance] = [:]
    @MainActor static func cached(palette: TranscriptPalette, level: ChatColourLevel) -> OverviewAppearance {
        let key = palette.key + "/overview/" + level.rawValue
        if let found = cache[key] { return found }
        let value = OverviewAppearance(palette: palette, level: level)
        if cache.count >= 16 { cache.removeAll(keepingCapacity: true) }
        cache[key] = value
        return value
    }
    private init() {
        palette = TranscriptPalette(.init(dark: false, accent: .systemPurple, status: .standard, theme: nil))
        level = .off; card = .windowBackgroundColor
        primary = .primary; secondary = .secondary; heading = .primary
        states = [.good: .secondary, .bad: .secondary, .warn: .secondary, .info: .secondary]
        capsuleInks = [.meta: .secondary, .warn: .secondary, .bad: .secondary, .good: .secondary]
    }
    // A standalone component without the boundary keeps dynamic system ink.
    static let neutral = OverviewAppearance()
}

private struct OverviewAppearanceKey: EnvironmentKey {
    static let defaultValue = OverviewAppearance.neutral
}
extension EnvironmentValues {
    var overviewAppearance: OverviewAppearance {
        get { self[OverviewAppearanceKey.self] }
        set { self[OverviewAppearanceKey.self] = newValue }
    }
}

/// Preference and theme delivery stays in this small leaf, not the window or
/// model. A typed override is for synthetic/legacy Off fixtures only.
struct OverviewAppearanceBoundary<Content: View>: View {
    let appearanceOverride: OverviewAppearance?
    let content: Content
    @Environment(\.colorScheme) private var scheme
    @AppStorage(TranscriptLookPrefs.colourKey) private var storedLevel = ""
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @ThemeGeneration private var themeGeneration
    init(appearanceOverride: OverviewAppearance?, @ViewBuilder content: () -> Content) {
        self.appearanceOverride = appearanceOverride; self.content = content()
    }
    var body: some View {
        let _ = themeGeneration
        let appearance = appearanceOverride ?? OverviewAppearance.cached(palette: .current(dark: scheme == .dark, accentName: accentName),
                                                                  level: ChatColourLevel.parse(storedLevel))
        content.environment(\.overviewAppearance, appearance)
            .coordinateSpace(name: "overview.sections")
            .modifier(OverviewFrameObserver())
    }
}

struct OverviewHeadingInk: ViewModifier {
    @Environment(\.overviewAppearance) private var appearance
    func body(content: Content) -> some View { content.foregroundStyle(appearance.heading) }
}
struct OverviewStateIcon: View {
    let systemImage: String
    let tone: HomeTone
    let size: CGFloat
    @Environment(\.overviewAppearance) private var appearance
    var body: some View {
        Image(systemName: systemImage).font(.system(size: size))
            .foregroundStyle(appearance.tone(tone)).accessibilityHidden(true)
    }
}

/// Local styling only: shared HomeCard/HomeSurface are deliberately unchanged.
struct OverviewCardSurface: ViewModifier {
    let tone: HomeTone
    @Environment(\.overviewAppearance) private var appearance
    func body(content: Content) -> some View {
        content.padding(Space.md)
            .background(Color(nsColor: appearance.card), in: RoundedRectangle(cornerRadius: Radius.md))
            .overlay(RoundedRectangle(cornerRadius: Radius.md)
                .strokeBorder(appearance.secondary.opacity(0.18), lineWidth: 1))
            .overlay(alignment: .leading) {
                if tone == .needsYou || tone == .failed {
                    RoundedRectangle(cornerRadius: 1).fill(appearance.tone(tone)).frame(width: 2)
                        .padding(.vertical, Radius.md)
                }
            }
    }
}
extension View {
    func overviewCardSurface(tone: HomeTone = .neutral) -> some View {
        modifier(OverviewCardSurface(tone: tone))
    }
    func overviewSection(_ id: String) -> some View {
        accessibilityIdentifier("overview.section." + id).modifier(OverviewSectionFrame(id: id))
    }
}

struct OverviewSectionCard<Accessory: View, Content: View>: View {
    let title: String
    let systemImage: String?
    let count: Int?
    let tone: HomeTone
    let prominentCount: Bool
    let accessory: Accessory
    let content: Content
    @Environment(\.overviewAppearance) private var appearance
    init(_ title: String, systemImage: String? = nil, count: Int? = nil,
         tone: HomeTone = .neutral, prominentCount: Bool = false,
         @ViewBuilder accessory: () -> Accessory, @ViewBuilder content: () -> Content) {
        self.title = title; self.systemImage = systemImage; self.count = count
        self.tone = tone; self.prominentCount = prominentCount
        self.accessory = accessory(); self.content = content()
    }
    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: Space.sm) {
                if let systemImage {
                    Image(systemName: systemImage).font(.system(size: 12))
                        .foregroundStyle(tone == .neutral ? appearance.secondary : appearance.tone(tone))
                        .accessibilityHidden(true)
                }
                Text(title).font(.subheadline.weight(.semibold)).foregroundStyle(appearance.heading)
                if let count {
                    Text("\(count)").font(.system(size: prominentCount ? 28 : 12, weight: .semibold).monospacedDigit())
                        .foregroundStyle(appearance.tone(tone)).accessibilityLabel("\(count)")
                }
                Spacer(minLength: Space.sm)
                accessory
            }
            content
        }
        .overviewCardSurface(tone: tone)
        .accessibilityElement(children: .contain)
    }
}
extension OverviewSectionCard where Accessory == EmptyView {
    init(_ title: String, systemImage: String? = nil, count: Int? = nil,
         tone: HomeTone = .neutral, prominentCount: Bool = false, @ViewBuilder content: () -> Content) {
        self.init(title, systemImage: systemImage, count: count, tone: tone, prominentCount: prominentCount,
                  accessory: { EmptyView() }, content: content)
    }
}

/// Pure view projection. Complete original fine print remains in help and AX.
enum OverviewTilePresentation {
    static func isQuiet(_ tile: OverviewTile) -> Bool {
        tile.unknown || (["uncommitted", "sync", "missions", "runs", "tokens", "waiting", "running", "queued", "failed24", "failing", "unknown"].contains(tile.id) && ["0", "None", "0 / 0"].contains(tile.value))
    }
    static func support(_ tile: OverviewTile) -> String {
        // One support field; the token tile may wrap to two lines. Full qualifications stay in help/AX.
        (tile.detail ?? "").replacingOccurrences(of: "\n", with: " · ")
    }
    static func fullHelp(_ tile: OverviewTile) -> String {
        var parts: [String] = []
        for text in [tile.detail, tile.help].compactMap({ $0 }) where !text.isEmpty && !parts.contains(text) { parts.append(text) }
        return parts.joined(separator: "\n")
    }
}

#if DEBUG
/// Passive instance-owned geometry receiver, never a source/model installer.
struct OverviewFramesKey: PreferenceKey {
    static let defaultValue: [String: CGRect] = [:]
    static func reduce(value: inout [String: CGRect], nextValue: () -> [String: CGRect]) {
        value.merge(nextValue(), uniquingKeysWith: { _, next in next })
    }
}
private struct OverviewFrameReceiverKey: EnvironmentKey {
    static let defaultValue: (([String: CGRect]) -> Void)? = nil
}
extension EnvironmentValues {
    var overviewFrameReceiver: (([String: CGRect]) -> Void)? {
        get { self[OverviewFrameReceiverKey.self] }
        set { self[OverviewFrameReceiverKey.self] = newValue }
    }
}
struct OverviewSectionFrame: ViewModifier {
    let id: String
    @Environment(\.overviewFrameReceiver) private var receive
    @ViewBuilder func body(content: Content) -> some View {
        if receive != nil {
            content.background(GeometryReader { proxy in
                Color.clear.preference(key: OverviewFramesKey.self,
                    value: [id: proxy.frame(in: .named("overview.sections"))])
            })
        } else { content }
    }
}
struct OverviewFrameObserver: ViewModifier {
    @Environment(\.overviewFrameReceiver) private var receive
    @ViewBuilder func body(content: Content) -> some View {
        if let receive { content.onPreferenceChange(OverviewFramesKey.self) { receive($0) } }
        else { content }
    }
}
#else
struct OverviewSectionFrame: ViewModifier {
    let id: String
    func body(content: Content) -> some View { content }
}
struct OverviewFrameObserver: ViewModifier {
    func body(content: Content) -> some View { content }
}
#endif
