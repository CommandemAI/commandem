// Presence probe, not compiled into anything.
//
// Several tree-sitter grammar packages (python, javascript, yaml, css) decide
// whether they have an external scanner with
//   FileManager.default.fileExists(atPath: "src/scanner.c")
// in their Package.swift. That path is relative to the directory SwiftPM was
// started in, not to the grammar's checkout, so from here it is false and the
// scanner is silently left out (an undefined-symbol link error follows).
// This file makes the probe true. The scanner that gets compiled is always the
// one inside the grammar's own checkout. Keep one next to every package that
// depends on those grammars (menubar/ and menubar/LanguageSupport/).
typedef int commandem_grammar_scanner_probe;
