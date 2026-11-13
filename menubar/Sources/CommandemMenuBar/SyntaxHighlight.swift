import Darwin
import SwiftUI

// SyntaxHighlight provides regex-based syntax coloring for code blocks.
// Deliberately minimal: a small set of token categories (keyword, string,
// comment, number, type) with hard-coded dark-palette colors, one static
// pattern dict per language. Falls back to plain text for unknown/nil
// languages. Process-wide FIFO cache (500 entries) keyed by (code, lang).

enum SyntaxHighlight {

    // MARK: - Public API

    static func highlight(code: String, language: String?) -> AttributedString {
        let isDark = NSApp.effectiveAppearance.bestMatch(
            from: [.darkAqua, .aqua]) == .darkAqua
        return highlight(code: code, language: language, isDark: isDark)
    }

    // Internal overload: tests call this directly to bypass NSApp
    // (the xctest runner has no NSApplication; accessing
    // effectiveAppearance would crash).
    static func highlight(code: String, language: String?, isDark: Bool) -> AttributedString {
        // Fingerprint key + entry byte cap (memory audit, 2026-08-09): the
        // key retained the full code string, and a highlighted
        // AttributedString runs 5-15x the raw bytes -- 500 chat-sized
        // entries plausibly reached tens of MB. Oversized blocks render
        // uncached (rare; re-highlighting beats retaining them).
        let key = CacheKey(len: code.count, hash: code.hashValue,
                           lang: language ?? "", dark: isDark)
        let cacheable = code.count <= 32_768
        if cacheable {
            os_unfair_lock_lock(&cacheLock)
            if let hit = cache[key] { os_unfair_lock_unlock(&cacheLock); return hit }
            os_unfair_lock_unlock(&cacheLock)
        }

        let result = run(code: code, language: language, isDark: isDark)

        if cacheable {
            os_unfair_lock_lock(&cacheLock)
            cache[key] = result
            cacheOrder.append(key)
            if cache.count > cacheLimit {
                let drop = cacheOrder.removeFirst()
                cache.removeValue(forKey: drop)
            }
            os_unfair_lock_unlock(&cacheLock)
        }
        return result
    }

    // MARK: - Token categories + colors (dark palette)

    enum Token {
        case keyword, string, comment, number, type
    }

    private static let darkColors: [Token: Color] = [
        .keyword: Color(red: 0.78, green: 0.56, blue: 0.93),  // purple
        .string:  Color(red: 0.56, green: 0.83, blue: 0.49),   // green
        .comment: Color.secondary,
        .number:  Color(red: 0.85, green: 0.65, blue: 0.33),   // orange
        .type:    Color(red: 0.40, green: 0.78, blue: 0.78),    // teal
    ]

    private static let lightColors: [Token: Color] = [
        .keyword: Color(red: 0.55, green: 0.20, blue: 0.75),  // deep purple
        // AA on white (review 14, defect 2): the old string/number/type
        // values were 4.32 / 4.35 / 4.43:1, and lower on the grey code card.
        .string:  Color(red: 0.14, green: 0.52, blue: 0.14),   // forest green 4.8:1
        .comment: Color.secondary,
        .number:  Color(red: 0.67, green: 0.38, blue: 0.10),   // brown-orange 4.7:1
        .type:    Color(red: 0.10, green: 0.50, blue: 0.50),    // dark teal 4.7:1
    ]

    private static var colors: [Token: Color] {
        let isDark = NSApp.effectiveAppearance.bestMatch(
            from: [.darkAqua, .aqua]) == .darkAqua
        return isDark ? darkColors : lightColors
    }

    // MARK: - Language patterns

    private struct Rule {
        let token: Token
        let regex: NSRegularExpression
    }

    private static let languages: [String: [Rule]] = {
        var m = [String: [Rule]]()

        func rules(_ pairs: [(Token, String)]) -> [Rule] {
            pairs.compactMap { tok, pat in
                guard let r = try? NSRegularExpression(pattern: pat, options: []) else { return nil }
                return Rule(token: tok, regex: r)
            }
        }

        let goKW = "\\b(func|var|const|type|struct|interface|map|chan|go|defer|return|if|else|for|range|switch|case|default|break|continue|select|package|import|nil|true|false|err|make|len|append|cap|new|panic|recover)\\b"
        let goTypes = "\\b(string|int|int8|int16|int32|int64|uint|uint8|uint16|uint32|uint64|float32|float64|bool|byte|rune|error|any|context\\.Context)\\b"
        m["go"] = rules([
            (.comment, "//[^\n]*"), (.comment, "/\\*[\\s\\S]*?\\*/"),
            (.string, "\"(?:[^\"\\\\]|\\\\.)*\""), (.string, "`[^`]*`"),
            (.keyword, goKW), (.type, goTypes),
            (.number, "\\b\\d[\\d_.]*\\b"),
        ])

        let swiftKW = "\\b(func|var|let|struct|class|enum|protocol|import|return|if|else|guard|for|while|switch|case|default|break|continue|nil|true|false|self|Self|init|deinit|throws|throw|try|catch|async|await|some|any|where|in|is|as|private|public|internal|static|override|final|weak|lazy|mutating|typealias|extension|subscript|defer|do|repeat)\\b"
        let swiftTypes = "\\b(String|Int|Double|Float|Bool|Array|Dictionary|Set|Optional|Void|Error|Result|Task|URL|Data|Date|UUID)\\b"
        m["swift"] = rules([
            (.comment, "//[^\n]*"), (.comment, "/\\*[\\s\\S]*?\\*/"),
            (.string, "\"(?:[^\"\\\\]|\\\\.)*\""),
            (.keyword, swiftKW), (.type, swiftTypes),
            (.number, "\\b\\d[\\d_.]*\\b"),
        ])

        let pyKW = "\\b(def|class|return|if|elif|else|for|while|break|continue|import|from|as|with|try|except|finally|raise|pass|yield|lambda|and|or|not|in|is|None|True|False|self|async|await|global|nonlocal)\\b"
        let pyTypes = "\\b(str|int|float|bool|list|dict|set|tuple|bytes|type|object|Exception)\\b"
        m["python"] = rules([
            (.comment, "#[^\n]*"),
            (.string, "\"\"\"[\\s\\S]*?\"\"\""), (.string, "'''[\\s\\S]*?'''"),
            (.string, "\"(?:[^\"\\\\]|\\\\.)*\""), (.string, "'(?:[^'\\\\]|\\\\.)*'"),
            (.keyword, pyKW), (.type, pyTypes),
            (.number, "\\b\\d[\\d_.]*\\b"),
        ])
        m["py"] = m["python"]!

        let jsKW = "\\b(function|const|let|var|return|if|else|for|while|do|switch|case|default|break|continue|new|this|class|extends|import|export|from|async|await|try|catch|finally|throw|typeof|instanceof|in|of|null|undefined|true|false|yield|delete|void|super)\\b"
        let jsTypes = "\\b(Array|Object|String|Number|Boolean|Promise|Map|Set|RegExp|Error|Date|JSON|Math|console|window|document|Buffer|Response|Request)\\b"
        let jsRules = rules([
            (.comment, "//[^\n]*"), (.comment, "/\\*[\\s\\S]*?\\*/"),
            (.string, "`(?:[^`\\\\]|\\\\.)*`"),
            (.string, "\"(?:[^\"\\\\]|\\\\.)*\""), (.string, "'(?:[^'\\\\]|\\\\.)*'"),
            (.keyword, jsKW), (.type, jsTypes),
            (.number, "\\b\\d[\\d_.]*\\b"),
        ])
        for lang in ["javascript", "js", "typescript", "ts", "jsx", "tsx"] {
            m[lang] = jsRules
        }

        let bashKW = "\\b(if|then|else|elif|fi|for|while|do|done|case|esac|function|return|exit|export|local|readonly|declare|set|unset|shift|trap|source|eval|exec|true|false|in)\\b"
        let bashRules = rules([
            (.comment, "#[^\n]*"),
            (.string, "\"(?:[^\"\\\\]|\\\\.)*\""), (.string, "'[^']*'"),
            (.keyword, bashKW),
            (.number, "\\b\\d+\\b"),
        ])
        for lang in ["bash", "sh", "shell", "zsh"] {
            m[lang] = bashRules
        }

        m["json"] = rules([
            (.string, "\"(?:[^\"\\\\]|\\\\.)*\""),
            (.keyword, "\\b(true|false|null)\\b"),
            (.number, "-?\\b\\d[\\d.eE+-]*\\b"),
        ])

        m["sql"] = rules([
            (.comment, "--[^\n]*"), (.comment, "/\\*[\\s\\S]*?\\*/"),
            (.string, "'(?:[^'\\\\]|\\\\.)*'"),
            (.keyword, "(?i)\\b(SELECT|FROM|WHERE|INSERT|UPDATE|DELETE|CREATE|DROP|ALTER|TABLE|INDEX|JOIN|LEFT|RIGHT|INNER|OUTER|ON|AND|OR|NOT|IN|IS|NULL|AS|ORDER|BY|GROUP|HAVING|LIMIT|OFFSET|UNION|SET|INTO|VALUES|BEGIN|COMMIT|ROLLBACK|DISTINCT|COUNT|SUM|AVG|MIN|MAX|EXISTS|BETWEEN|LIKE|CASE|WHEN|THEN|ELSE|END)\\b"),
            (.number, "\\b\\d+\\b"),
        ])

        m["toml"] = rules([
            (.comment, "#[^\n]*"),
            (.string, "\"\"\"[\\s\\S]*?\"\"\""), (.string, "\"(?:[^\"\\\\]|\\\\.)*\""),
            (.keyword, "\\b(true|false)\\b"),
            (.number, "\\b\\d[\\d_.:-]*\\b"),
            (.type, "\\[[^\\]]+\\]"),
        ])

        m["yaml"] = rules([
            (.comment, "#[^\n]*"),
            (.string, "\"(?:[^\"\\\\]|\\\\.)*\""), (.string, "'[^']*'"),
            (.keyword, "\\b(true|false|null|yes|no)\\b"),
            (.number, "\\b\\d[\\d.]*\\b"),
            (.type, "^[\\w.-]+(?=:)"),
        ])
        m["yml"] = m["yaml"]!

        return m
    }()

    // MARK: - Highlighter core

    /// The token runs for `code`, independent of any palette. The chat
    /// transcript colours these with its own theme-aware tokens
    /// (TranscriptPalette), so it never bakes this file's fixed palettes.
    static func tokenRuns(code: String, language: String?) -> [(range: NSRange, token: Token)] {
        collect(code: code, language: language).map { ($0.key, $0.value) }.sorted { $0.range.location < $1.range.location }
    }

    private static func collect(code: String, language: String?) -> [NSRange: Token] {
        guard let lang = language, let langRules = languages[lang] else { return [:] }
        let nsCode = code as NSString
        let fullRange = NSRange(location: 0, length: nsCode.length)
        // Collect all matches; earlier rules win (a range claimed by a
        // comment won't be re-colored by a keyword match inside it).
        // Uses a boolean array indexed by character position so the
        // overlap check is O(1) per position instead of O(matches).
        var colored = [NSRange: Token]()
        var claimed = [Bool](repeating: false, count: nsCode.length)
        func isOverlapping(_ r: NSRange) -> Bool {
            for i in r.location ..< (r.location + r.length) {
                if claimed[i] { return true }
            }
            return false
        }
        func markClaimed(_ r: NSRange) {
            for i in r.location ..< (r.location + r.length) {
                claimed[i] = true
            }
        }
        for rule in langRules {
            let matches = rule.regex.matches(in: code, options: [], range: fullRange)
            for m in matches {
                let r = m.range
                guard r.length > 0, !isOverlapping(r) else { continue }
                colored[r] = rule.token
                markClaimed(r)
            }
        }

        return colored
    }

    private static func run(code: String, language: String?, isDark: Bool) -> AttributedString {
        guard language.flatMap({ languages[$0] }) != nil else {
            return AttributedString(code)
        }
        let palette = isDark ? darkColors : lightColors
        let colored = collect(code: code, language: language)
        // Build AttributedString with colored runs.
        var attr = AttributedString(code)
        for (nsRange, token) in colored {
            guard let range = Range(nsRange, in: code) else { continue }
            let lo = AttributedString.Index(range.lowerBound, within: attr)
            let hi = AttributedString.Index(range.upperBound, within: attr)
            guard let lo, let hi else { continue }
            if let c = palette[token] {
                attr[lo..<hi].foregroundColor = c
            }
        }
        return attr
    }

    // MARK: - Cache

    // Fingerprint, not the code itself: retaining the code string in the key
    // doubled every entry's footprint (memory audit, 2026-08-09). len+hash
    // collisions are astronomically unlikely in-process; the worst case is
    // one mis-colored block.
    private struct CacheKey: Hashable {
        let len: Int
        let hash: Int
        let lang: String
        let dark: Bool
    }

    private static var cache = [CacheKey: AttributedString]()
    private static var cacheOrder = [CacheKey]()
    private static var cacheLock = os_unfair_lock()
    private static let cacheLimit = 500
}
