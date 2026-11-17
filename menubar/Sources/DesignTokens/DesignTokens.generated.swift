// GENERATED FILE -- DO NOT EDIT.
// Source: contract/tokens.json
// Regenerate: go generate ./internal/designtokens/... (from the repo root)
// Drift gate: internal/designtokens's TestGeneratedArtifactsInSync

// DesignTokens is Commandem's generated cross-medium design-token set,
// shared by the menubar and iOS app targets as one SwiftPM product (no
// per-target copies) -- see contract/tokens.json for the source of truth.
public enum DesignTokens {
    public enum Status {
        public enum Stoplight {
            public static let goodHex = "21BA45"
            public static let badHex = "DB2828"
            public static let warnHex = "FBBD08"
            public static let infoHex = "2185D0"
        }

        public enum ColorBlind {
            public static let goodHex = "0072B2"
            public static let badHex = "D55E00"
            public static let warnHex = "E69F00"
            public static let infoHex = "56B4E9"
        }

    }

    public enum Provider {
        public enum Claude {
            public static let lightHex = "9F5034"
            public static let darkHex = "D89573"
        }
        public enum Codex {
            public static let lightHex = "10A37F"
            public static let darkHex = "10A37F"
        }
        public enum Gemini {
            public static let lightHex = "4285F4"
            public static let darkHex = "4285F4"
        }
        public enum Antigravity {
            public static let lightHex = "537FC4"
            public static let darkHex = "537FC4"
        }
        public enum Copilot {
            public static let lightHex = "8534F3"
            public static let darkHex = "8534F3"
        }
        public enum Other {
            public static let lightHex = "A6A49E"
            public static let darkHex = "6B6963"
        }
    }

    public enum ProviderGradient {
        public enum Gemini {
            public static let stopHexes = ["4285F4", "EA4335", "FBBC04", "34A853"]
        }
    }

    public enum Accent {
        public static let blueHex = "0A84FF"
        public static let indigoHex = "5E5CE6"
        public static let purpleHex = "BF5AF2"
        public static let pinkHex = "FF375F"
        public static let redHex = "FF453A"
        public static let orangeHex = "FF9F0A"
        public static let yellowHex = "FFD60A"
        public static let greenHex = "30D158"
        public static let tealHex = "40C8E0"
        public static let graphiteHex = "98989D"
        public static let cbBlueHex = "0072B2"
        public static let cbSkyHex = "56B4E9"
        public static let cbGreenHex = "009E73"
        public static let cbVermilionHex = "D55E00"
        public static let cbPurpleHex = "CC79A7"
    }
}
