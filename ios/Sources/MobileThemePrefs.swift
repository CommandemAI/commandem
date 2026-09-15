import Foundation

// Small, persisted theme vocabulary for the native phone shell. The Mac's
// imported VS Code palettes contain desktop-only terminal/editor tokens and
// are not sent over the mobile API, so the phone owns appearance + accent
// choices while sharing semantic status colors through StatusPalette.
enum MobileAppearance: String, CaseIterable, Identifiable {
    static let key = "commandem.ios.appearance"

    case system, light, dark

    var id: String { rawValue }
    var label: String { rawValue.capitalized }

    static func resolve(_ raw: String) -> MobileAppearance {
        MobileAppearance(rawValue: raw) ?? .system
    }
}

enum MobileAccent: String, CaseIterable, Identifiable {
    static let key = "commandem.ios.accent"

    case blue, indigo, purple, teal, orange, pink

    var id: String { rawValue }
    var label: String { rawValue.capitalized }

    static func resolve(_ raw: String) -> MobileAccent {
        MobileAccent(rawValue: raw) ?? .blue
    }
}
