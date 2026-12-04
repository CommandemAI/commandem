import Foundation

enum FirstRunDependency {
    static let commandLineToolsGuide = URL(string: "https://developer.apple.com/documentation/xcode/installing-the-command-line-tools")!

    static func gitNeedsCommandLineTools(_ diagnostic: String) -> Bool {
        diagnostic.split(whereSeparator: \.isNewline).contains { line in
            guard line.hasPrefix("commandem: install merge driver: ") else { return false }
            return line.contains("no trusted git binary found") ||
                line.contains("xcode-select: note: No developer tools were found") ||
                line.contains("xcrun: error: invalid active developer path")
        }
    }

    static func nodeInstaller(_ diagnostic: String) -> URL? {
        guard diagnostic.hasPrefix("commandem: npm not found on PATH.") else { return nil }
        return URL(string: "https://nodejs.org/en/download/")
    }
}
