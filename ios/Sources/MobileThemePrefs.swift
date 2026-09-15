import Foundation

// Small, persisted theme vocabulary for the native phone shell. The phone can
// keep its native appearance/accent presets or select the display-safe subset
// of any full palette served by its paired Mac. Terminal/editor/syntax tokens
// remain desktop-only.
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

struct MobileThemeStatus: Codable, Equatable {
    let good: String
    let warn: String
    let bad: String
    let info: String
}

struct MobileThemeSurfaces: Codable, Equatable {
    let base: String
    let surface: String
    let elevated: String
    let sidebar: String
    let inset: String
}

struct MobileTheme: Codable, Equatable, Identifiable {
    let id: String
    let name: String
    let appearance: String
    let background: String
    let foreground: String
    let accent: String
    let status: MobileThemeStatus
    let surfaces: MobileThemeSurfaces
    let source: String

    var isDark: Bool { appearance != "light" }
    var isIncluded: Bool { source == "commandem:builtin" }
}

struct MobileThemesResponse: Codable, Equatable {
    let active: String
    let themes: [MobileTheme]
}

enum MobileThemeSelection {
    static let key = "commandem.ios.fullPalette"
    static let followMac = "@follow-mac"
    static let cacheKey = "commandem.ios.themeCatalogCache"

    static func resolve(_ selected: String, in response: MobileThemesResponse) -> MobileTheme? {
        let id = selected == followMac ? response.active : selected
        guard !id.isEmpty else { return nil }
        return response.themes.first { $0.id == id }
    }

    static func cached(defaults: UserDefaults = .standard) -> MobileThemesResponse {
        guard let data = defaults.data(forKey: cacheKey),
              let value = try? JSONDecoder().decode(MobileThemesResponse.self, from: data)
        else { return MobileThemesResponse(active: "", themes: []) }
        return value
    }

    static func cache(_ response: MobileThemesResponse, defaults: UserDefaults = .standard) {
        guard let data = try? JSONEncoder().encode(response) else { return }
        defaults.set(data, forKey: cacheKey)
    }
}
