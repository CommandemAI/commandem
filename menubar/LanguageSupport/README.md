# LanguageSupport (module CommandemLanguages)

The editor's language layer: the small type surface the vendored editor needs
(`CodeLanguage`, `TreeSitterLanguage`, `TreeSitterModel`), backed by
SwiftTreeSitter and one grammar package per language. Every dependency is pinned
to an exact release in `Package.swift`; licenses and commits are in
`THIRD_PARTY_LICENSES.md`. Highlight queries are the grammars' own, embedded as
constants (`Tools/embed_queries.py` regenerates them from the pinned tags) and
passed through `CaptureAliases` so the editor colors them.

## The scanner probe files (src/scanner.c here and in menubar/)

The grammar packages for Python, JavaScript, YAML and CSS (upstream, including
their main branches) begin their `Package.swift` with

    var sources = ["src/parser.c"]
    if FileManager.default.fileExists(atPath: "src/scanner.c") { sources.append("src/scanner.c") }

That path is relative to the directory SwiftPM was started in, not to the
grammar's checkout. From `menubar/` it is false, the external scanner is left
out, and the link fails with `_tree_sitter_python_external_scanner_*` undefined.
`menubar/src/scanner.c` and `menubar/LanguageSupport/src/scanner.c` are empty
presence probes that make the check true; the scanner that is compiled is always
the one in the grammar's own checkout. They are never compiled themselves.

Rules that keep this working:
- Run SwiftPM from `menubar/` (or `menubar/LanguageSupport/` for the bench). Every
  script goes through `menubar/swiftpm.sh`, which now changes into its package
  directory first. A raw `swift build --package-path ...` from another directory
  fails loudly at link time.
- `scripts/check_grammar_probe_files.py` (pre-commit hook, `make licence-guard`)
  fails if either probe file or that `cd` goes missing.
- If this ever cannot fit an entry point, vendor those four grammars instead.
