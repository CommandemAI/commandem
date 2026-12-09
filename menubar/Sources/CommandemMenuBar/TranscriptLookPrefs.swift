import AppKit
import SwiftUI

/// U2 of the approved context-menu design (docs/design-context-menus.md,
/// "U2: canonical global transcript values"): four NEW global transcript
/// display preferences. They are read lazily, written only by an explicit
/// user selection, and absent keys resolve to the documented defaults without
/// any write. Wrong types or unknown enum values resolve to the default and
/// leave the raw stored value alone.
///
/// Scope note (U3): these keys are the canonical app-level values. A later
/// sparse overlay resolves app -> project -> chat over exactly these fields,
/// so `Values` is the one typed shape both the app level and an overlay can
/// produce; nothing here infers or stores a local scope.
enum TranscriptLookPrefs {
    static let familyKey = "commandem.chatFontFamily"
    static let lineSpacingKey = "commandem.chatLineSpacing"
    static let wrapCodeKey = "commandem.chatWrapCode"
    static let densityKey = "commandem.chatTranscriptDensity"
    // Design review 11: the structural look. Four keys the style presets
    // (Page, Conversation, Console) set, plus the colour level (review 14).
    static let userFillKey = "commandem.chatUserFill"
    static let agentFillKey = "commandem.chatAgentFill"
    static let measureKey = "commandem.chatMeasure"
    static let columnKey = "commandem.chatColumn"
    static let colourKey = "commandem.chatColourLevel"

    /// How the user's turn is filled. `solid` is today's saturated bubble
    /// (the default, so nothing changes until a preset is applied).
    enum UserFill: String, CaseIterable, Equatable {
        case solid, tint, stripe
        static let `default`: UserFill = .solid
        /// What a chat with no stored preference uses: the Conversation look.
        static let chatDefault: UserFill = .tint
    }
    /// `none` is the settled document's long-standing agent look (no fill);
    /// `soft` is a quiet neutral bubble.
    enum AgentFill: String, CaseIterable, Equatable {
        case none, soft
        static let `default`: AgentFill = .none
        static let chatDefault: AgentFill = .soft
    }
    enum Column: String, CaseIterable, Equatable {
        case leading, centered
        static let `default`: Column = .leading
        static let chatDefault: Column = .centered
    }
    /// Conversation's text lane, the chat default (0 stays "automatic").
    static let chatDefaultMeasure: Double = 680

    /// The text-lane width rule, ONE function for both renderers (review 11
    /// item 6/7): the settled document's TextKit container and the live
    /// SwiftUI rows call it with the same pane width. `measure` of 0 keeps the
    /// established rule (78% of the pane, capped at 840, never under 220).
    static func maximumTextWidth(pane: CGFloat, measure: CGFloat) -> CGFloat {
        let auto = min(840, max(220, pane * 0.78))
        let want = measure > 0 ? min(measure, 1200) : auto
        return max(1, min(pane - 24, want))
    }

    /// Distinct from `ControlDensityPrefs` (compact/regular/large, app-wide
    /// control hit areas). This one only scales transcript message gaps.
    enum Density: String, CaseIterable, Equatable {
        case compact, regular, relaxed
        static let `default`: Density = .relaxed
        var scale: CGFloat {
            switch self {
            case .compact: return 0.75
            case .regular: return 1.0
            case .relaxed: return 1.25
            }
        }
        var label: String { rawValue.capitalized }
    }

    enum LineSpacing: String, CaseIterable, Equatable {
        case standard, comfortable, spacious
        static let `default`: LineSpacing = .standard
        /// Extra inter-line points, identical in the native document and the
        /// SwiftUI renderer (the approved parity target).
        var points: CGFloat {
            switch self {
            case .standard: return 2
            case .comfortable: return 4
            case .spacious: return 6
            }
        }
        var label: String { rawValue.capitalized }
    }

    /// One trimmed nonempty family, at most 128 Unicode scalars, no control
    /// characters. Anything else is not a usable family and is treated as absent.
    static func validFamily(_ raw: String?) -> String? {
        guard let trimmed = raw?.trimmingCharacters(in: .whitespacesAndNewlines),
              !trimmed.isEmpty, trimmed.unicodeScalars.count <= 128,
              !trimmed.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) })
        else { return nil }
        return trimmed
    }

    /// The typed, hashable value the renderers consume. Plain data: it is
    /// threaded as an Environment value and folded into native fragment keys.
    struct Values: Hashable {
        var family: String? = nil
        var lineSpacing: LineSpacing = .default
        var wrapCode: Bool = false
        var density: Density = .default
        var userFill: UserFill = .default
        var agentFill: AgentFill = .default
        /// Text-lane width in points; 0 = the automatic rule.
        var measure: CGFloat = 0
        var column: Column = .default
        /// `off` for every non-chat surface; chat reads the stored level.
        var colour: ChatColourLevel = .off

        /// The pre-U2 look: used by surfaces that are not the chat transcript
        /// (Files viewer markdown, roadmap documents) so they never change.
        static let neutral = Values(family: nil, lineSpacing: .default, wrapCode: false, density: .regular,
                                    neutralSpacing: true)
        /// True when the chat is read with an explicit look value (not neutral).
        /// True only for `neutral`: no extra line spacing at all.
        fileprivate(set) var neutralSpacing = false

        init(family: String? = nil, lineSpacing: LineSpacing = .default, wrapCode: Bool = false,
             density: Density = .default, neutralSpacing: Bool = false) {
            self.family = family
            self.lineSpacing = lineSpacing
            self.wrapCode = wrapCode
            self.density = density
            self.neutralSpacing = neutralSpacing
        }

        /// Build from raw stored values (what `@AppStorage` hands the pane).
        init(familyRaw: String, lineSpacingRaw: String, wrapCode: Bool, densityRaw: String,
             userFillRaw: String = "", agentFillRaw: String = "", measure: Double = 0,
             columnRaw: String = "", colourRaw: String = "") {
            self.init(family: TranscriptLookPrefs.validFamily(familyRaw.isEmpty ? nil : familyRaw),
                      lineSpacing: LineSpacing(rawValue: lineSpacingRaw) ?? .default,
                      wrapCode: wrapCode,
                      density: Density(rawValue: densityRaw) ?? .default)
            self.userFill = UserFill(rawValue: userFillRaw) ?? .chatDefault
            self.agentFill = AgentFill(rawValue: agentFillRaw) ?? .chatDefault
            self.measure = measure.isFinite ? CGFloat(min(max(measure, 0), 1200)) : 0
            self.column = Column(rawValue: columnRaw) ?? .chatDefault
            self.colour = ChatColourLevel.parse(colourRaw.isEmpty ? nil : colourRaw)
        }

        static func read(from defaults: UserDefaults = TestPrefsOverride.defaults) -> Values {
            // Legacy preset users keep their old structural look (see ChatLookMigration).
            let legacy = ChatLookMigration.needsLegacyLook(defaults)
            return Values(familyRaw: defaults.string(forKey: familyKey) ?? "",
                   lineSpacingRaw: defaults.string(forKey: lineSpacingKey) ?? "",
                   wrapCode: defaults.object(forKey: wrapCodeKey) as? Bool ?? false,
                   densityRaw: defaults.string(forKey: densityKey) ?? "",
                   userFillRaw: defaults.string(forKey: userFillKey) ?? (legacy ? "solid" : ""),
                   agentFillRaw: defaults.string(forKey: agentFillKey) ?? (legacy ? "none" : ""),
                   measure: (defaults.object(forKey: measureKey) as? NSNumber)?.doubleValue ?? (legacy ? 0 : chatDefaultMeasure),
                   columnRaw: defaults.string(forKey: columnKey) ?? (legacy ? "leading" : ""),
                   colourRaw: defaults.string(forKey: colourKey) ?? "")
        }

        /// Extra points between lines (0 for the neutral look).
        var lineSpacingPoints: CGFloat { neutralSpacing ? 0 : lineSpacing.points }
        var densityScale: CGFloat { density.scale }

        /// SwiftUI font for transcript prose. A selected, available family
        /// supersedes the font design; otherwise the design at the same size.
        func font(size: CGFloat, design: Font.Design) -> Font {
            if let family, FamilyResolver.isAvailable(family) {
                return .custom(family, fixedSize: size)
            }
            return .system(size: size, design: design)
        }
    }

    /// Selected-family availability. One cached per-family lookup (never an
    /// installed-family enumeration); a missing family keeps the stored
    /// selection and the renderers fall back to the font design.
    enum FamilyResolver {
        private static let lock = NSLock()
        private static var cache: [String: Bool] = [:]
        static func isAvailable(_ family: String) -> Bool {
            lock.lock(); defer { lock.unlock() }
            if let hit = cache[family] { return hit }
            let ok = !(NSFontManager.shared.availableMembers(ofFontFamily: family) ?? []).isEmpty
            if cache.count > 64 { cache.removeAll() }
            cache[family] = ok
            return ok
        }
        /// A font in `family` at the requested size/weight, or nil when the
        /// family is not installed.
        static func nsFont(family: String, size: CGFloat, bold: Bool) -> NSFont? {
            guard isAvailable(family) else { return nil }
            return NSFontManager.shared.font(withFamily: family, traits: bold ? .boldFontMask : [],
                                             weight: bold ? 9 : 5, size: size)
        }
        static func forgetCache() { lock.lock(); cache.removeAll(); lock.unlock() }
    }

    /// Keys removed by "reset to defaults" (Settings classifies these).
    static let allKeys = [familyKey, lineSpacingKey, wrapCodeKey, densityKey,
                          userFillKey, agentFillKey, measureKey, columnKey, colourKey]
}

private struct TranscriptLookKey: EnvironmentKey {
    static let defaultValue: TranscriptLookPrefs.Values = .neutral
}

private struct TranscriptPaletteKey: EnvironmentKey {
    static let defaultValue: TranscriptPalette? = nil
}

extension EnvironmentValues {
    /// Colour tokens for the live SwiftUI rows, supplied by the chat pane so
    /// they draw the same colours as the settled document. nil elsewhere.
    var transcriptPalette: TranscriptPalette? {
        get { self[TranscriptPaletteKey.self] }
        set { self[TranscriptPaletteKey.self] = newValue }
    }

    /// Supplied by the chat pane. Everything else sees the neutral (pre-U2) look.
    var transcriptLook: TranscriptLookPrefs.Values {
        get { self[TranscriptLookKey.self] }
        set { self[TranscriptLookKey.self] = newValue }
    }
}

/// The font panel route for "Choose Font…". The panel is shown only when the
/// user invokes it; a panel that is closed without a selection writes nothing.
/// Only the family name is persisted: panel size/traits are ignored so the
/// current zoom and semantic bold/italic stay authoritative.
@MainActor
final class TranscriptFontPanelCoordinator: NSObject {
    static let shared = TranscriptFontPanelCoordinator()
    var defaults: UserDefaults = TestPrefsOverride.defaults
    /// Test seam: records the family a panel selection would persist.
    var onSelect: ((String) -> Void)?

    func present() {
        let manager = NSFontManager.shared
        manager.target = self
        manager.action = #selector(changeFont(_:))
        if let family = TranscriptLookPrefs.validFamily(defaults.string(forKey: TranscriptLookPrefs.familyKey)),
           let current = TranscriptLookPrefs.FamilyResolver.nsFont(family: family, size: 14, bold: false) {
            manager.setSelectedFont(current, isMultiple: false)
        }
        manager.orderFrontFontPanel(self)
    }

    @objc func changeFont(_ sender: NSFontManager?) {
        guard let sender else { return }
        let converted = sender.convert(NSFont.systemFont(ofSize: 14))
        guard let family = TranscriptLookPrefs.validFamily(converted.familyName) else { return }
        select(family)
    }

    func select(_ family: String) {
        guard let valid = TranscriptLookPrefs.validFamily(family) else { return }
        if defaults.string(forKey: TranscriptLookPrefs.familyKey) != valid {
            defaults.set(valid, forKey: TranscriptLookPrefs.familyKey)
        }
        onSelect?(valid)
    }
}

/// Settings counterpart of the Font Family submenu: the same coordinator and
/// the same canonical key, so the menu and Settings can never disagree.
struct TranscriptFamilySettingsRow: View {
    @Binding var familyRaw: String
    let design: String

    var body: some View {
        let family = TranscriptLookPrefs.validFamily(familyRaw.isEmpty ? nil : familyRaw)
        LabeledContent("Font family") {
            HStack(spacing: 8) {
                Text(label(family))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                Button("Choose\u{2026}") { TranscriptFontPanelCoordinator.shared.present() }
                Button("Use Font Design") {
                    TestPrefsOverride.defaults.removeObject(forKey: TranscriptLookPrefs.familyKey)
                }
                    .disabled(family == nil)
            }
        }
    }

    private func label(_ family: String?) -> String {
        guard let family else { return "Using font design (\(design))" }
        return TranscriptLookPrefs.FamilyResolver.isAvailable(family)
            ? family : "\(family) (unavailable; using \(design))"
    }
}
