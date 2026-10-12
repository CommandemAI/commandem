import AppKit
import SwiftUI

/// Accessibility appearance controls for the native on-screen feedback shown
/// while a desktop mouse gesture is drawn (DesktopGestureOverlay in
/// DesktopGestures.swift) and, for size only, while practicing
/// (DesktopGesturePractice's hint text in DesktopGestureSettings.swift).
/// Three bounded controls, matching DesktopGestureSettings' own doctrine:
/// a settings section is a fixed small set of rows, never an unbounded
/// scrolled collection. None of this affects recognition or dispatch --
/// only what gets painted.
enum DesktopGestureFeedbackSize: String, CaseIterable, Identifiable {
    case small, medium, large
    var id: String { rawValue }
    var label: String {
        switch self {
        case .small: return "Small"
        case .medium: return "Medium"
        case .large: return "Large"
        }
    }
    var scale: CGFloat {
        switch self {
        case .small: return 0.85
        case .medium: return 1.0
        case .large: return 1.3
        }
    }
}

/// Pure appearance values the overlay (and the practice canvas, for scale)
/// read at draw time. Kept separate from the UserDefaults-backed prefs below
/// so a test can construct one directly without touching any defaults
/// domain, and so the drawing code never reads UserDefaults itself.
struct DesktopGestureFeedbackAppearance: Equatable {
    var visible = true
    var size: DesktopGestureFeedbackSize = .medium
    var highContrast = false

    var scale: CGFloat { size.scale }
    var labelFontSize: CGFloat { 13 * scale }
    var boxSize: CGSize { CGSize(width: 330 * scale, height: 44 * scale) }
    var strokeWidth: CGFloat { highContrast ? 5 : 3 }
    var backgroundAlpha: CGFloat { highContrast ? 1 : 0.96 }
    var borderWidth: CGFloat { highContrast ? 2 : 0 }

    static let `default` = DesktopGestureFeedbackAppearance()
}

enum DesktopGestureFeedbackPrefs {
    static let visibleKey = "commandem.desktopGestureFeedbackVisible"
    static let sizeKey = "commandem.desktopGestureFeedbackSize"
    static let highContrastKey = "commandem.desktopGestureFeedbackHighContrast"

    /// Injectable so a test can read an isolated suite instead of the
    /// shared `.standard` domain every `swift test` process on the machine
    /// contends on (the same hazard ChatAppearancePrefs.showThinking(in:)
    /// documents).
    static func appearance(defaults: UserDefaults = .standard) -> DesktopGestureFeedbackAppearance {
        let visible = (defaults.object(forKey: visibleKey) as? NSNumber)?.boolValue ?? true
        let size = DesktopGestureFeedbackSize(rawValue: defaults.string(forKey: sizeKey) ?? "") ?? .medium
        let highContrast = defaults.bool(forKey: highContrastKey)
        return DesktopGestureFeedbackAppearance(visible: visible, size: size, highContrast: highContrast)
    }
}

/// Mounted in Settings → Input, between "Mouse gestures" and "Gesture
/// binding files" (SettingsWindow.swift).
struct DesktopGestureFeedbackSettings: View {
    @AppStorage(DesktopGestureFeedbackPrefs.visibleKey) private var visible = true
    @AppStorage(DesktopGestureFeedbackPrefs.sizeKey) private var sizeRaw = DesktopGestureFeedbackSize.medium.rawValue
    @AppStorage(DesktopGestureFeedbackPrefs.highContrastKey) private var highContrast = false

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Toggle("Show on-screen feedback while gesturing", isOn: $visible)
                .accessibilityIdentifier("desktop-gesture-feedback-visible")
            Picker("Feedback size", selection: $sizeRaw) {
                ForEach(DesktopGestureFeedbackSize.allCases) { size in
                    Text(size.label).tag(size.rawValue)
                }
            }
            .pickerStyle(.segmented)
            .disabled(!visible)
            .accessibilityIdentifier("desktop-gesture-feedback-size")
            Toggle("High-contrast feedback background", isOn: $highContrast)
                .disabled(!visible)
                .accessibilityIdentifier("desktop-gesture-feedback-contrast")
            Text("The brief label that names the action while you draw a gesture. Off leaves the gesture itself unaffected -- only what is painted. Size also scales the practice canvas' hint text below.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}
