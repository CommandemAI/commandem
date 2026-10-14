// GENERATED FILE -- DO NOT EDIT.
// Source: contract/tokens.json
// Regenerate: go generate ./internal/designtokens/... (from the repo root)
// Drift gate: internal/designtokens's TestGeneratedArtifactsInSync

import SwiftUI

// DesignTokens is Commandem's generated cross-medium design-token set.
// It replaces the hex literals that used to be hand-copied separately
// between menubar/Sources/CommandemMenuBar/AppTheme.swift (macOS) and
// ios/Sources/StatusPalette.swift (iOS). This file is identical in both
// targets -- see contract/tokens.json for the source of truth.
enum DesignTokens {
    enum Status {
        enum Stoplight {
            static let goodHex = "21BA45"
            static let badHex = "DB2828"
            static let warnHex = "FBBD08"
            static let infoHex = "2185D0"
            static var good: Color { Color(hex: goodHex) }
            static var bad: Color { Color(hex: badHex) }
            static var warn: Color { Color(hex: warnHex) }
            static var info: Color { Color(hex: infoHex) }
        }

        enum ColorBlind {
            static let goodHex = "0072B2"
            static let badHex = "D55E00"
            static let warnHex = "E69F00"
            static let infoHex = "56B4E9"
            static var good: Color { Color(hex: goodHex) }
            static var bad: Color { Color(hex: badHex) }
            static var warn: Color { Color(hex: warnHex) }
            static var info: Color { Color(hex: infoHex) }
        }

    }

    enum Accent {
        static let blueHex = "0A84FF"
        static let indigoHex = "5E5CE6"
        static let purpleHex = "BF5AF2"
        static let pinkHex = "FF375F"
        static let redHex = "FF453A"
        static let orangeHex = "FF9F0A"
        static let yellowHex = "FFD60A"
        static let greenHex = "30D158"
        static let tealHex = "40C8E0"
        static let graphiteHex = "98989D"
        static let cbBlueHex = "0072B2"
        static let cbSkyHex = "56B4E9"
        static let cbGreenHex = "009E73"
        static let cbVermilionHex = "D55E00"
        static let cbPurpleHex = "CC79A7"

        static var blue: Color { Color(hex: blueHex) }
        static var indigo: Color { Color(hex: indigoHex) }
        static var purple: Color { Color(hex: purpleHex) }
        static var pink: Color { Color(hex: pinkHex) }
        static var red: Color { Color(hex: redHex) }
        static var orange: Color { Color(hex: orangeHex) }
        static var yellow: Color { Color(hex: yellowHex) }
        static var green: Color { Color(hex: greenHex) }
        static var teal: Color { Color(hex: tealHex) }
        static var graphite: Color { Color(hex: graphiteHex) }
        static var cbBlue: Color { Color(hex: cbBlueHex) }
        static var cbSky: Color { Color(hex: cbSkyHex) }
        static var cbGreen: Color { Color(hex: cbGreenHex) }
        static var cbVermilion: Color { Color(hex: cbVermilionHex) }
        static var cbPurple: Color { Color(hex: cbPurpleHex) }
    }
}
