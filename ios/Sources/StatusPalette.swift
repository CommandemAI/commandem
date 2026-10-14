import Foundation
import SwiftUI

// StatusPalette is the iOS app's semantic status-color set: the good/bad/warn/
// info hues used for PROJECT + AGENT-RUN status (attention, active/live, pass,
// fail). It mirrors the macOS menubar's StatusPalette so the two shells agree
// on what a status color MEANS -- and, like the Mac app, it can swap the
// green/red pair (which red-green CVD confuses) for the Okabe-Ito CVD-safe
// blue/vermilion set. The phone deliberately needs only two styles (standard
// vs color-blind-safe), not the Mac's 3-way enum; the choice is a single Bool
// in UserDefaults, toggled from Settings.
//
// The color-blind-safe values come from the generated DesignTokens
// (DesignTokens.generated.swift, from contract/tokens.json) rather than a
// hand-copied hex literal -- this file used to duplicate the Mac's
// AppTheme.swift StatusPalette hex by hand (good #0072B2, bad #D55E00,
// warn #E69F00, info #56B4E9); Mission 817 (one shared design-token source
// for Swift/CSS/Kotlin/C#) replaces that duplication. Standard still maps to
// the native system green/red/orange/blue, unchanged.
enum StatusPalette {
    // colorBlindKey is the UserDefaults key the Settings toggle writes and the
    // palette reads. Kept distinct from the Mac's key -- this is the phone's
    // own preference (UserDefaults doesn't sync between the two shells).
    static let colorBlindKey = "commandem.ios.colorBlindSafe"

    static var colorBlind: Bool { UserDefaults.standard.bool(forKey: colorBlindKey) }

    static var good: Color { colorBlind ? DesignTokens.Status.ColorBlind.good : .green }  // pass / up / done
    static var bad:  Color { colorBlind ? DesignTokens.Status.ColorBlind.bad : .red }    // fail / down
    static var warn: Color { colorBlind ? DesignTokens.Status.ColorBlind.warn : .orange } // mixed / attention
    static var info: Color { colorBlind ? DesignTokens.Status.ColorBlind.info : .blue }   // active / live / running

    // A full palette supplies semantic status hues. The explicit accessibility
    // preference still wins, matching the Mac rule that user-selected CVD
    // colors override theme-provided status colors.
    static func good(theme: MobileTheme?) -> Color {
        colorBlind ? DesignTokens.Status.ColorBlind.good : theme.map { Color(hex: $0.status.good) } ?? .green
    }
    static func bad(theme: MobileTheme?) -> Color {
        colorBlind ? DesignTokens.Status.ColorBlind.bad : theme.map { Color(hex: $0.status.bad) } ?? .red
    }
    static func warn(theme: MobileTheme?) -> Color {
        colorBlind ? DesignTokens.Status.ColorBlind.warn : theme.map { Color(hex: $0.status.warn) } ?? .orange
    }
    static func info(theme: MobileTheme?) -> Color {
        colorBlind ? DesignTokens.Status.ColorBlind.info : theme.map { Color(hex: $0.status.info) } ?? .blue
    }

    // color maps a semantic status bucket to its palette color, so a caller
    // never re-derives semantics from a raw hue (the `if color == .orange`
    // anti-pattern that silently breaks when the palette swaps for CVD mode).
    enum State { case good, bad, warn, info, neutral }
    static func color(_ s: State) -> Color {
        switch s {
        case .good: return good
        case .bad: return bad
        case .warn: return warn
        case .info: return info
        case .neutral: return .secondary
        }
    }
}
