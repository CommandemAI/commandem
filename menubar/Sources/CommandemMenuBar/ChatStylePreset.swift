import Foundation
import SwiftUI

/// One-shot appearance bundles. The underlying preferences remain the source
/// of truth; adjusting a control never causes a preset to reassert itself.
enum ChatStylePreset: String, CaseIterable, Identifiable {
    case bubbles, vsCode, compact
    /// Design review 11: three looks, selectable (the default is unchanged).
    case page, conversation, console

    var id: String { rawValue }
    var name: String {
        switch self {
        case .bubbles: return "Bubbles"
        case .vsCode: return "VS Code"
        case .compact: return "Compact"
        case .page: return "Page"
        case .conversation: return "Conversation"
        case .console: return "Console"
        }
    }

    var summary: String {
        switch self {
        case .bubbles: return "Blue bubbles with the standard font and size."
        case .vsCode: return "Flat, left-aligned text with sender labels and a monospaced font."
        case .compact: return "90% text, fast animation and condensed steps."
        case .page: return "No bubbles: a centered 640pt column that reads like a document, your turns as a tinted block with a stripe."
        case .conversation: return "Soft bubbles: your turns tinted on the right, replies on a quiet neutral bubble on the left."
        case .console: return "A log: monospaced, left-anchored, no fills, a stripe marks your turns."
        }
    }

    struct Values: Equatable {
        var color = "Blue"
        var design = "System"
        var size = "100"
        var speed = "Normal"
        var showSender = true
        var showTimestamp = true
        var showThinking = true
        var foldSteps = true
        var radius = 14.0
        var inlineActions = false
        var thinkingIcon = ""
        var longUserStyle = "block"
        // Review 11: the structural look. Presets own these too, so applying
        // one cannot leave a stale line spacing or measure behind.
        // Defaults are the Conversation look, the chat default; Bubbles,
        // VS Code and Compact set the old structural values explicitly.
        var userFill = "tint"
        var agentFill = "soft"
        var measure = 680.0
        var column = "centered"
        var lineSpacing = ""
        var density = ""

        static func read(from defaults: UserDefaults) -> Self {
            let legacy = ChatLookMigration.needsLegacyLook(defaults)
            return .init(color: defaults.string(forKey: ChatAppearancePrefs.colorKey) ?? "Blue",
                  design: defaults.string(forKey: ChatAppearancePrefs.designKey) ?? "System",
                  size: defaults.string(forKey: ChatAppearancePrefs.sizeKey) ?? "100",
                  speed: defaults.string(forKey: ChatAppearancePrefs.speedKey) ?? "Normal",
                  showSender: defaults.object(forKey: ChatAppearancePrefs.senderKey) as? Bool ?? true,
                  showTimestamp: defaults.object(forKey: ChatAppearancePrefs.stampKey) as? Bool ?? true,
                  showThinking: defaults.object(forKey: ChatAppearancePrefs.showThinkingKey) as? Bool ?? true,
                  foldSteps: defaults.object(forKey: ChatAppearancePrefs.foldStepsKey) as? Bool ?? true,
                  radius: defaults.object(forKey: ChatAppearancePrefs.bubbleRadiusKey) as? Double ?? 14,
                  inlineActions: defaults.object(forKey: ChatAppearancePrefs.inlineActionsKey) as? Bool ?? false,
                  thinkingIcon: defaults.string(forKey: ChatAppearancePrefs.thinkingIconKey) ?? "",
                  longUserStyle: defaults.string(forKey: ChatAppearancePrefs.longUserStyleKey) ?? "block",
                  userFill: defaults.string(forKey: TranscriptLookPrefs.userFillKey) ?? (legacy ? "solid" : "tint"),
                  agentFill: defaults.string(forKey: TranscriptLookPrefs.agentFillKey) ?? (legacy ? "none" : "soft"),
                  measure: (defaults.object(forKey: TranscriptLookPrefs.measureKey) as? NSNumber)?.doubleValue ?? (legacy ? 0 : 680),
                  column: defaults.string(forKey: TranscriptLookPrefs.columnKey) ?? (legacy ? "leading" : "centered"),
                  lineSpacing: defaults.string(forKey: TranscriptLookPrefs.lineSpacingKey) ?? "",
                  density: defaults.string(forKey: TranscriptLookPrefs.densityKey) ?? "")
        }
    }

    var values: Values {
        var v = Values()
        switch self {
        case .bubbles:
            // The original solid bubbles, now explicit (the default is Conversation).
            v.userFill = "solid"; v.agentFill = "none"; v.measure = 0; v.column = "leading"
        case .conversation: break
        case .vsCode:
            v.userFill = "solid"; v.agentFill = "none"; v.measure = 0; v.column = "leading"
            v.color = "None"
            v.design = "Monospaced"
            v.radius = 0
            v.longUserStyle = "document"
        case .compact:
            v.userFill = "solid"; v.agentFill = "none"; v.measure = 0; v.column = "leading"
            v.size = "90" // A supported zoom choice; step folding is already on by default.
            v.speed = "Fast"
        case .page:
            v.agentFill = "none"
            v.userFill = "stripe"; v.measure = 640; v.column = "centered"
            v.lineSpacing = "comfortable"
        case .console:
            v.color = "None"; v.design = "Monospaced"; v.radius = 0; v.longUserStyle = "document"
            // 90% zoom of the 14pt body gives 12.6pt mono, the nearest zoom step to the spec's 13pt.
            v.size = "90"
            v.agentFill = "none"
            v.userFill = "stripe"; v.measure = 780; v.column = "leading"
            v.density = "compact"
        }
        return v
    }

    static let managedKeys = [
        ChatAppearancePrefs.colorKey, ChatAppearancePrefs.designKey,
        ChatAppearancePrefs.sizeKey, ChatAppearancePrefs.speedKey,
        ChatAppearancePrefs.senderKey, ChatAppearancePrefs.stampKey,
        ChatAppearancePrefs.showThinkingKey, ChatAppearancePrefs.foldStepsKey,
        ChatAppearancePrefs.bubbleRadiusKey, ChatAppearancePrefs.inlineActionsKey,
        ChatAppearancePrefs.thinkingIconKey, ChatAppearancePrefs.longUserStyleKey,
        TranscriptLookPrefs.userFillKey, TranscriptLookPrefs.agentFillKey,
        TranscriptLookPrefs.measureKey, TranscriptLookPrefs.columnKey,
        TranscriptLookPrefs.lineSpacingKey, TranscriptLookPrefs.densityKey,
    ]

    static func current(in defaults: UserDefaults = TestPrefsOverride.defaults) -> Self? {
        matching(Values.read(from: defaults))
    }

    static func matching(_ values: Values) -> Self? {
        allCases.first { $0.values == values }
    }

    func apply(to defaults: UserDefaults = TestPrefsOverride.defaults) {
        let v = values
        defaults.set(v.color, forKey: ChatAppearancePrefs.colorKey)
        defaults.set(v.design, forKey: ChatAppearancePrefs.designKey)
        defaults.set(v.size, forKey: ChatAppearancePrefs.sizeKey)
        defaults.set(v.speed, forKey: ChatAppearancePrefs.speedKey)
        defaults.set(v.showSender, forKey: ChatAppearancePrefs.senderKey)
        defaults.set(v.showTimestamp, forKey: ChatAppearancePrefs.stampKey)
        defaults.set(v.showThinking, forKey: ChatAppearancePrefs.showThinkingKey)
        defaults.set(v.foldSteps, forKey: ChatAppearancePrefs.foldStepsKey)
        defaults.set(v.radius, forKey: ChatAppearancePrefs.bubbleRadiusKey)
        defaults.set(v.inlineActions, forKey: ChatAppearancePrefs.inlineActionsKey)
        defaults.set(v.thinkingIcon, forKey: ChatAppearancePrefs.thinkingIconKey)
        defaults.set(v.longUserStyle, forKey: ChatAppearancePrefs.longUserStyleKey)
        defaults.set(v.userFill, forKey: TranscriptLookPrefs.userFillKey)
        defaults.set(v.agentFill, forKey: TranscriptLookPrefs.agentFillKey)
        defaults.set(v.measure, forKey: TranscriptLookPrefs.measureKey)
        defaults.set(v.column, forKey: TranscriptLookPrefs.columnKey)
        // Empty means "the default": remove the key so the file stays minimal.
        for (key, value) in [(TranscriptLookPrefs.lineSpacingKey, v.lineSpacing),
                             (TranscriptLookPrefs.densityKey, v.density)] {
            if value.isEmpty { defaults.removeObject(forKey: key) } else { defaults.set(value, forKey: key) }
        }
    }
}

@MainActor
struct ChatStylePresetControls: View {
    let current: ChatStylePreset?
    private let onApply: (@MainActor (ChatStylePreset) -> Void)?

    init(current: ChatStylePreset?, onApply: (@MainActor (ChatStylePreset) -> Void)? = nil) {
        self.current = current
        self.onApply = onApply
    }

    // Shared action boundary; omitted callback keeps every existing caller's
    // original store behavior. Settings supplies its serialized icon owner.
    func applyPreset(_ preset: ChatStylePreset) {
        if let onApply { onApply(preset) } else { preset.apply() }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack {
                Text("Style")
                Spacer()
                Text(current?.name ?? "Custom")
                    .font(.caption).foregroundStyle(.secondary)
                    .accessibilityLabel("Current conversation style: \(current?.name ?? "Custom")")
            }
            // Six presets do not fit one row: wrap.
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 96), spacing: Space.sm)],
                      alignment: .leading, spacing: Space.sm) {
                ForEach(ChatStylePreset.allCases) { preset in
                    Button(preset.name) { applyPreset(preset) }
                        .buttonStyle(.bordered)
                        .tint(current == preset ? Color.accentColor : Color.secondary)
                        .help(preset.summary)
                        .accessibilityLabel("Apply \(preset.name) conversation style")
                        .background {
                            if AutoScrollLiveProbe.settingsAcceptanceEnabled {
                                ChatStylePresetButtonProbe(preset: preset)
                            }
                        }
                }
            }
            Text("Apply a style, then adjust it below. Custom appears when you change its font, bubbles or message details.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}

/// Users who applied the OLD VS Code / Compact / Bubbles preset (or set any
/// preset-managed key) have legacy keys stored but none of the structural ones
/// (fill, measure, column), because those did not exist. Reading them as unset
/// would silently restyle those users with the new Conversation default (and
/// show "Custom"). So: when a legacy managed key is explicitly stored and no
/// structural key is, the look resolves to the legacy values (solid user fill,
/// no agent fill, automatic width, leading column), and the app writes those
/// values once at launch so every reader, including @AppStorage, agrees.
enum ChatLookMigration {
    static let structuralKeys = [TranscriptLookPrefs.userFillKey, TranscriptLookPrefs.agentFillKey,
                                 TranscriptLookPrefs.measureKey, TranscriptLookPrefs.columnKey]
    /// The preset-managed keys that existed before the structural ones.
    static let legacyKeys: [String] = [
        ChatAppearancePrefs.colorKey, ChatAppearancePrefs.designKey, ChatAppearancePrefs.sizeKey,
        ChatAppearancePrefs.speedKey, ChatAppearancePrefs.senderKey, ChatAppearancePrefs.stampKey,
        ChatAppearancePrefs.showThinkingKey, ChatAppearancePrefs.foldStepsKey,
        ChatAppearancePrefs.bubbleRadiusKey, ChatAppearancePrefs.inlineActionsKey,
        ChatAppearancePrefs.thinkingIconKey, ChatAppearancePrefs.longUserStyleKey,
    ]

    /// Pure: legacy keys present and no structural key present.
    static func needsLegacyLook(_ defaults: UserDefaults) -> Bool {
        !structuralKeys.contains { defaults.object(forKey: $0) != nil }
            && legacyKeys.contains { defaults.object(forKey: $0) != nil }
    }

    /// Write the legacy structural values once. Returns whether it wrote.
    @discardableResult static func migrateIfNeeded(_ defaults: UserDefaults) -> Bool {
        guard needsLegacyLook(defaults) else { return false }
        defaults.set("solid", forKey: TranscriptLookPrefs.userFillKey)
        defaults.set("none", forKey: TranscriptLookPrefs.agentFillKey)
        defaults.set(0.0, forKey: TranscriptLookPrefs.measureKey)
        defaults.set("leading", forKey: TranscriptLookPrefs.columnKey)
        return true
    }
}
