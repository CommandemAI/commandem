import Foundation
import SwiftTreeSitter
import TreeSitterGo
import TreeSitterJSON
import TreeSitterMarkdown
import TreeSitterPython
import TreeSitterSwift
import TreeSitterTOML

/// Identifier of a language layer. `rawValue` is the name tree-sitter injection
/// queries use (`injection.language`), so `TreeSitterLanguage(rawValue:)` maps
/// an injected name to a layer.
///
/// Cases with no grammar here are identifiers the vendored editor refers to by
/// name (its tag filter, Python and Ruby indenters, JSDoc capture handling); they
/// stay plain text until their grammars are added.
public enum TreeSitterLanguage: String, Sendable, CaseIterable {
    case json
    case toml
    case markdown
    case markdownInline = "markdown_inline"
    case go
    case swift
    case python
    case javascript
    case typescript
    case tsx
    case yaml
    case html
    case rust
    case bash
    case css
    case jsx
    case ruby
    case jsdoc
    case plainText
}

/// What the editor needs to know about one language.
public struct CodeLanguage: Hashable, Sendable {
    public let id: TreeSitterLanguage
    public let tsName: String
    /// Lowercased file extensions that select this language.
    public let extensions: Set<String>
    /// Leading string of a line comment; empty when the language has none.
    public let lineCommentString: String
    /// Opening and closing strings of a block comment; empty when none.
    public let rangeCommentStrings: (String, String)
    /// Extra query sets to load with the highlights ("injections").
    public let additionalHighlights: Set<String>?

    public static func == (lhs: CodeLanguage, rhs: CodeLanguage) -> Bool { lhs.id == rhs.id }
    public func hash(into hasher: inout Hasher) { hasher.combine(id) }

    /// The tree-sitter grammar, or nil for plain text (no highlighting).
    public var language: Language? {
        switch id {
        case .json: return Language(tree_sitter_json())
        case .toml: return Language(tree_sitter_toml())
        case .markdown: return Language(tree_sitter_markdown())
        case .go: return Language(tree_sitter_go())
        case .swift: return Language(tree_sitter_swift())
        case .python: return Language(tree_sitter_python())
        case .markdownInline, .javascript, .typescript, .tsx, .yaml, .html, .rust, .bash, .css, .jsx, .ruby, .jsdoc, .plainText:
            return nil
        }
    }

    init(id: TreeSitterLanguage, tsName: String, extensions: Set<String> = [],
         lineComment: String = "", rangeComment: (String, String) = ("", ""),
         additionalHighlights: Set<String>? = nil) {
        self.id = id
        self.tsName = tsName
        self.extensions = extensions
        self.lineCommentString = lineComment
        self.rangeCommentStrings = rangeComment
        self.additionalHighlights = additionalHighlights
    }
}

public extension CodeLanguage {
    /// Plain text: no grammar, no highlighting. The editor still edits, jumps
    /// to a line, finds and applies line operations.
    static let `default` = CodeLanguage(id: .plainText, tsName: "PlainText", extensions: ["txt"])

    static let json = CodeLanguage(id: .json, tsName: "json", extensions: ["json"],
                                   lineComment: "//", rangeComment: ("/*", "*/"))
    static let toml = CodeLanguage(id: .toml, tsName: "toml", extensions: ["toml"], lineComment: "#")
    static let markdown = CodeLanguage(
        id: .markdown, tsName: "markdown",
        extensions: ["md", "mkd", "mkdn", "mdwn", "mdown", "markdown"],
        lineComment: "[comment]: #", additionalHighlights: ["injections"])
    static let go = CodeLanguage(id: .go, tsName: "go", extensions: ["go"], lineComment: "//", rangeComment: ("/*", "*/"))
    static let swift = CodeLanguage(id: .swift, tsName: "swift", extensions: ["swift"], lineComment: "//", rangeComment: ("/*", "*/"))
    static let python = CodeLanguage(id: .python, tsName: "python", extensions: ["py", "pyi", "pyw"], lineComment: "#")
    static let html = CodeLanguage(id: .html, tsName: "html")  // identifier only; no grammar yet
    static let javascript = CodeLanguage(id: .javascript, tsName: "javascript")  // identifier only; no grammar yet
    static let jsx = CodeLanguage(id: .jsx, tsName: "jsx")  // identifier only; no grammar yet
    static let typescript = CodeLanguage(id: .typescript, tsName: "typescript")  // identifier only; no grammar yet
    static let tsx = CodeLanguage(id: .tsx, tsName: "tsx")  // identifier only; no grammar yet

    /// Languages that have a grammar.
    static let allLanguages: [CodeLanguage] = [.json, .toml, .markdown, .go, .swift, .python]

    /// The language for a file URL, chosen by extension. Unknown extensions get
    /// plain text. (Shebang and modeline sniffing are not done; the parameters
    /// exist so call sites that pass buffers keep compiling.)
    static func detectLanguageFrom(url: URL, prefixBuffer: String? = nil,
                                   suffixBuffer: String? = nil) -> CodeLanguage {
        let ext = url.pathExtension.lowercased()
        guard !ext.isEmpty else { return .default }
        return allLanguages.first { $0.extensions.contains(ext) } ?? .default
    }
}
