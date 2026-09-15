import SwiftUI

private struct MobileThemeEnvironmentKey: EnvironmentKey {
    static let defaultValue: MobileTheme? = nil
}

extension EnvironmentValues {
    var mobileTheme: MobileTheme? {
        get { self[MobileThemeEnvironmentKey.self] }
        set { self[MobileThemeEnvironmentKey.self] = newValue }
    }
}

private struct MobileThemeRootModifier: ViewModifier {
    let theme: MobileTheme?

    @ViewBuilder
    func body(content: Content) -> some View {
        if let theme {
            content
                .environment(\.mobileTheme, theme)
                .foregroundStyle(Color(hex: theme.foreground))
                .background(Color(hex: theme.background).ignoresSafeArea())
                .toolbarBackground(Color(hex: theme.surfaces.surface), for: .navigationBar, .tabBar)
                .toolbarBackground(.visible, for: .navigationBar, .tabBar)
        } else {
            content.environment(\.mobileTheme, nil)
        }
    }
}

private struct MobileThemeScrollableModifier: ViewModifier {
    @Environment(\.mobileTheme) private var theme

    @ViewBuilder
    func body(content: Content) -> some View {
        if let theme {
            content
                .scrollContentBackground(.hidden)
                .listRowBackground(Color(hex: theme.surfaces.surface))
                .background(Color(hex: theme.background))
        } else {
            content
        }
    }
}

private struct MobileThemeRowModifier: ViewModifier {
    @Environment(\.mobileTheme) private var theme

    @ViewBuilder
    func body(content: Content) -> some View {
        if let theme {
            content.listRowBackground(Color(hex: theme.surfaces.surface))
        } else {
            content
        }
    }
}

extension View {
    func mobileThemeRoot(_ theme: MobileTheme?) -> some View {
        modifier(MobileThemeRootModifier(theme: theme))
    }

    func mobileThemedScrollableBackground() -> some View {
        modifier(MobileThemeScrollableModifier())
    }

    func mobileThemedRowBackground() -> some View {
        modifier(MobileThemeRowModifier())
    }
}

extension Color {
    // 6-hex-digit ("RRGGBB") init. Invalid input falls back to gray rather
    // than crashing, so a malformed imported palette cannot take down iOS.
    init(hex: String) {
        let s = hex.trimmingCharacters(in: CharacterSet(charactersIn: "#"))
        var v: UInt64 = 0
        guard s.count == 6, Scanner(string: s).scanHexInt64(&v) else {
            self = .gray
            return
        }
        self = Color(.sRGB,
                     red: Double((v >> 16) & 0xFF) / 255,
                     green: Double((v >> 8) & 0xFF) / 255,
                     blue: Double(v & 0xFF) / 255)
    }
}
