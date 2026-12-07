import Foundation

enum FirstRunDependency {
    static let commandLineToolsGuide = URL(string: "https://developer.apple.com/documentation/xcode/installing-the-command-line-tools")!

    static func gitNeedsCommandLineTools(_ diagnostic: String) -> Bool {
        diagnostic.split(whereSeparator: \.isNewline).contains { line in
            let lower = line.lowercased()
            guard lower.hasPrefix("commandem: install merge driver: ") ||
                lower.hasPrefix("commandem: git is missing") else { return false }
            return lower.contains("git is missing") ||
                lower.contains("no trusted git binary found") ||
                lower.contains("no developer tools were found") ||
                lower.contains("invalid active developer path")
        }
    }

    static func nodeInstaller(_ diagnostic: String) -> URL? {
        guard diagnostic.hasPrefix("commandem: npm not found on PATH.") else { return nil }
        return URL(string: "https://nodejs.org/en/download/")
    }
}
