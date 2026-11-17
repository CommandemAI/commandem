import AppKit
import SwiftUI

#if DEBUG
// Editor language snapshot cases (COMMANDEM_SNAPSHOT_ONLY=editor-lang): the
// themed source editor on the fixtures that matter for the language swap, in
// light and dark. Fixed text, pinned appearance, scratch defaults: nothing is
// read from or written to the real preferences or support directory.
extension Snapshot {
    private struct EditorLangHost: View {
        @State var text: String
        var hint: String?
        var url: URL?
        @State var jump: Int?
        init(text: String, hint: String? = nil, url: URL? = nil, jump: Int? = nil) {
            _text = State(initialValue: text)
            self.hint = hint
            self.url = url
            _jump = State(initialValue: jump)
        }
        var body: some View {
            CommandemSourceEditor(text: $text, fileURL: url, jumpLine: url == nil ? nil : $jump, languageHint: hint)
        }
    }

    static let editorLangToml = """
    # Commandem project manifest
    [project]
    name = "api-gateway"
    version = "2.4.1"
    active = true
    retries = 3
    ratio = 0.75
    released = 2026-11-16T09:30:00Z

    [checks]
    commands = ["go build ./...", "go test ./..."]
    "quoted key" = 'literal string'

    [[agents]]
    id = "claude"
    inline = { model = "sonnet", budget = 12 }
    """

    static let editorLangMarkdown = """
    # Release notes

    Some *emphasis*, some **strong** text and `inline code`.

    - First item with a [link](https://example.com)
    - Second item

    > A quoted line.

    ```go
    func main() { println("hi") }
    ```

    ## Next steps

    1. Ship the editor
    2. Review the colours
    """

    static let editorLangJson = """
    {
      "name": "commandem",
      "version": "1.0.0",
      "private": true,
      "retries": 3,
      "ratio": 0.5,
      "tags": ["editor", "tree-sitter", null],
      "nested": { "enabled": false, "path": "C:\\\\tmp\\n" }
    }
    """

    static let editorLangGo = """
    package main

    import "fmt"

    // greet prints a greeting for the named user.
    func greet(who string) string {
    \treturn fmt.Sprintf("hello, %s", who)
    }

    func main() {
    \tfor i := 0; i < 3; i++ {
    \t\tfmt.Println(greet("commandem"), i)
    \t}
    }
    """

    /// 120 lines, so a jump to line 100 must scroll to land on it.
    static let editorLangLongGo: String = (1...120).map { n in
        n % 10 == 0 ? "// marker \(n)" : "func line\(n)() { println(\"line \(n)\") }"
    }.joined(separator: "\n")

    static func renderEditorLanguageSamples(into dir: String) {
        let priorTheme = ThemeStore.verificationOverride, priorPrefs = TestPrefsOverride.active
        defer { ThemeStore.verificationOverride = priorTheme; TestPrefsOverride.active = priorPrefs }
        ThemeStore.verificationOverride = nil
        let cases: [(String, () -> EditorLangHost)] = [
            ("toml", { EditorLangHost(text: editorLangToml, hint: "toml") }),
            ("markdown", { EditorLangHost(text: editorLangMarkdown, hint: "md") }),
            ("json", { EditorLangHost(text: editorLangJson, hint: "json") }),
            // A code file opened at a line, as the Files pane does from a link.
            ("code-at-line", { EditorLangHost(text: editorLangGo,
                                              url: URL(fileURLWithPath: "/tmp/commandem-fixture/main.go"), jump: 10) }),
            // Plain-text fallback (no grammar for .go yet) must still land on the line.
            ("code-far-line", { EditorLangHost(text: editorLangLongGo,
                                               url: URL(fileURLWithPath: "/tmp/commandem-fixture/long.go"), jump: 100) }),
        ]
        for dark in [false, true] {
            let suite = "editor-lang-snapshot-" + UUID().uuidString
            guard let defaults = ScratchDefaults(suiteName: suite) else { continue }
            defaults.set(dark ? "dark" : "light", forKey: ThemePrefs.modeKey)
            defaults.set("system", forKey: ThemePrefs.accentKey)
            TestPrefsOverride.active = defaults
            for (name, make) in cases {
                shot("editor-lang-\(name)-\(dark ? "dark" : "light")", into: dir,
                     size: CGSize(width: 640, height: name == "markdown" ? 380 : 340)) {
                    make()
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        .defaultAppStorage(defaults)
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
            defaults.removePersistentDomain(forName: suite)
        }
    }
}
#endif
