import SwiftUI

/// Brand-only leaf; project names and plain prose never pass through it.
/// One Text over one AttributedString; the inherited font is kept.
struct MobileWordmarkView: View {
    @EnvironmentObject private var api: CommandemAPI
    @AppStorage(MobileAccent.key) private var accent = MobileAccent.blue.rawValue
    @AppStorage(MobileThemeSelection.key) private var fullPalette = ""

    var body: some View {
        let theme = api.mobileTheme(selection: fullPalette)
        var value = AttributedString(MobileWordmark.text)
        if let hex = MobileWordmark.prefixHex(theme: theme) {
            value.foregroundColor = Color(hex: hex)
        } else {
            value.foregroundColor = .primary
        }
        let start = value.characters.index(value.endIndex, offsetBy: -MobileWordmark.suffix.count)
        value[start..<value.endIndex].foregroundColor =
            Color(hex: MobileWordmark.suffixHex(accent: MobileAccent.resolve(accent), theme: theme))
        return Text(value)
            .font(.headline.weight(.bold))
            .accessibilityLabel(MobileWordmark.text)
            .accessibilityAddTraits(.isHeader)
    }
}
