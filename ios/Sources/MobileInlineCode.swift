import Foundation

/// Inline-markdown for short one-line strings from the core (a suggested next
/// action such as "review the PR, then `commandem next x`"). Backticks become
/// a code run (`inlinePresentationIntent` .code, which SwiftUI Text draws
/// monospaced) and the backticks themselves are removed. Only inline syntax is
/// parsed; anything unparseable falls back to the plain string.
enum MobileInlineCode {
    static func attributed(_ source: String) -> AttributedString {
        (try? AttributedString(markdown: source,
                               options: .init(interpretedSyntax: .inlineOnly,
                                              failurePolicy: .returnPartiallyParsedIfPossible)))
            ?? AttributedString(source)
    }
}
