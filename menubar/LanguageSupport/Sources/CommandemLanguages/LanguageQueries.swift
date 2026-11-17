import Foundation

// Highlight queries. The text of each is the upstream grammar repository's
// `queries/` file at the pinned tag (all MIT, copyright lines in
// THIRD_PARTY_LICENSES.md), embedded as string constants so the editor loads
// them with no resource bundle, no file read and no Bundle lookup on the first
// render. Edits are listed per query.
enum LanguageQueries {
    static func text(for id: TreeSitterLanguage) -> String? {
        switch id {
        case .json: return json
        case .toml: return toml
        case .markdown: return markdown + "\n" + markdownInjections
        case .go: return CaptureAliases.normalize(goHighlights)
        case .swift: return CaptureAliases.normalize(swiftHighlights)
        case .python: return CaptureAliases.normalize(pythonHighlights)
        case .javascript: return CaptureAliases.normalize(javascriptHighlights)
        case .jsx: return CaptureAliases.normalize(javascriptHighlights)
        case .typescript: return CaptureAliases.normalize(javascriptHighlights + "\n" + typescriptHighlights)
        case .tsx: return CaptureAliases.normalize(javascriptHighlights + "\n" + typescriptHighlights)
        case .yaml: return CaptureAliases.normalize(yamlHighlights)
        case .html: return CaptureAliases.normalize(htmlHighlights)
        case .rust: return CaptureAliases.normalize(rustHighlights)
        case .bash: return CaptureAliases.normalize(bashHighlights)
        case .css: return CaptureAliases.normalize(cssHighlights)
        case .markdownInline, .ruby, .jsdoc, .plainText:
            return nil
        }
    }

    // tree-sitter-json v0.24.8, queries/highlights.scm, unmodified.
    static let json = #"""
(pair
  key: (_) @string.special.key)

(string) @string

(number) @number

[
  (null)
  (true)
  (false)
] @constant.builtin

(escape_sequence) @escape

(comment) @comment
"""#

    // tree-sitter-toml v0.7.0, queries/highlights.scm, with three edits that keep
    // the editor's existing colours (the editor colours only the capture names
    // keyword, string, comment, number, property, type, boolean and a few more):
    //   - `(bare_key) @type` is `@property` (keys stay the property colour; upstream
    //     now uses the type colour);
    //   - the two `(pair ...) @property` patterns are dropped (they would tint the
    //     whole `key = value` pair);
    //   - `(boolean) @boolean` is `@constant.builtin` (booleans stay uncoloured, as
    //     before; upstream would colour them).
    static let toml = #"""
; Properties
;-----------

(bare_key) @property

(quoted_key) @string

; Literals
;---------

(boolean) @constant.builtin

(comment) @comment

(string) @string

[
  (integer)
  (float)
] @number

[
  (offset_date_time)
  (local_date_time)
  (local_date)
  (local_time)
] @string.special

; Punctuation
;------------

[
  "."
  ","
] @punctuation.delimiter

"=" @operator

[
  "["
  "]"
  "[["
  "]]"
  "{"
  "}"
] @punctuation.bracket
"""#

    // tree-sitter-markdown v0.5.4, tree-sitter-markdown/queries/highlights.scm,
    // unmodified. The editor recognises none of its `text.*` capture names, so
    // Markdown itself stays uncoloured, as it was; only injected code is coloured.
    static let markdown = #"""
;From nvim-treesitter/nvim-treesitter
(atx_heading
  (inline) @text.title)

(setext_heading
  (paragraph) @text.title)

[
  (atx_h1_marker)
  (atx_h2_marker)
  (atx_h3_marker)
  (atx_h4_marker)
  (atx_h5_marker)
  (atx_h6_marker)
  (setext_h1_underline)
  (setext_h2_underline)
] @punctuation.special

[
  (link_title)
  (indented_code_block)
  (fenced_code_block)
] @text.literal

(fenced_code_block_delimiter) @punctuation.delimiter

(code_fence_content) @none

(link_destination) @text.uri

(link_label) @text.reference

[
  (list_marker_plus)
  (list_marker_minus)
  (list_marker_star)
  (list_marker_dot)
  (list_marker_parenthesis)
  (thematic_break)
] @punctuation.special

[
  (block_continuation)
  (block_quote_marker)
] @punctuation.special

(backslash_escape) @string.escape
"""#

    // tree-sitter-markdown v0.5.4, tree-sitter-markdown/queries/injections.scm,
    // unmodified. Fenced code in a language with a grammar here is highlighted;
    // other fences stay plain until their grammars are added.
    static let markdownInjections = #"""
(fenced_code_block
  (info_string
    (language) @injection.language)
  (code_fence_content) @injection.content)

((html_block) @injection.content
  (#set! injection.language "html"))

(document
  .
  (section
    .
    (thematic_break)
    (_) @injection.content
    (thematic_break))
  (#set! injection.language "yaml"))

((minus_metadata) @injection.content
  (#set! injection.language "yaml"))

((plus_metadata) @injection.content
  (#set! injection.language "toml"))

((inline) @injection.content
  (#set! injection.language "markdown_inline"))
"""#
}
