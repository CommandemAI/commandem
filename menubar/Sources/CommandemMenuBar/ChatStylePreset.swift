import Foundation
import SwiftUI

/// One-shot appearance bundles. The underlying preferences remain the source
/// of truth; adjusting a control never causes a preset to reassert itself.
enum ChatStylePreset: String, CaseIterable, Identifiable {
    case bubbles, vsCode, compact

    var id: String { rawValue }
    var name: String {
        switch self {
        case .bubbles: return "Bubbles"
        case .vsCode: return "VS Code"
        case .compact: return "Compact"
        }
    }

    var summary: String {
        switch self {
        case .bubbles: return "Blue bubbles with the standard font and size."
        case .vsCode: return "Flat, left-aligned text with sender labels and a monospaced font."
        case .compact: return "90% text, fast animation and condensed steps."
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

        static func read(from defaults: UserDefaults) -> Self {
            .init(color: defaults.string(forKey: ChatAppearancePrefs.colorKey) ?? "Blue",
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
                  longUserStyle: defaults.string(forKey: ChatAppearancePrefs.longUserStyleKey) ?? "block")
        }
    }

    var values: Values {
        var v = Values()
        switch self {
        case .bubbles: break // Exact current defaults, including the long-message block.
        case .vsCode:
            v.color = "None"
            v.design = "Monospaced"
            v.radius = 0
            v.longUserStyle = "document"
        case .compact:
            v.size = "90" // A supported zoom choice; step folding is already on by default.
            v.speed = "Fast"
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
            HStack {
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
