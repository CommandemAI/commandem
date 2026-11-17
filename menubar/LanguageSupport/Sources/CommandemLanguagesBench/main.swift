import CommandemLanguages
import Foundation
import SwiftTreeSitter

// Release-mode timing: parse a ~1 MB document and run its highlight query over
// the whole tree, on a background thread (never the main thread), the work the
// editor does for a fully visible 1 MB file. Prints one line per language.
//   swift run -c release --package-path menubar/LanguageSupport commandem-languages-bench

func sample(_ language: CodeLanguage) -> String {
    switch language.id {
    case .markdown:
        return "# Heading\n\nSome *emphasis*, **strong** and `code` with a [link](https://example.com).\n\n- item one\n- item two\n\n> quote\n\n```json\n{\"a\": 1}\n```\n\n"
    case .toml:
        return "[section]\nname = \"value\"\ncount = 3\nflag = true\n# comment\nlist = [\"a\", \"b\"]\n\n"
    default:
        return "{\"key\": \"value\", \"n\": 1, \"ok\": true, \"list\": [1, 2, null]}\n"
    }
}

func run(_ language: CodeLanguage) {
    var text = ""
    let unit = sample(language)
    while text.utf8.count < 1_000_000 { text += unit }
    let ns = text as NSString
    precondition(!Thread.isMainThread)
    let parser = Parser()
    try! parser.setLanguage(language.language!)
    let t0 = DispatchTime.now()
    let tree = parser.parse(text)!
    let t1 = DispatchTime.now()
    let query = TreeSitterModel.shared.query(for: language.id)!
    let cursor = query.execute(node: tree.rootNode!, in: tree)
    let captures = cursor
        .resolve(with: .init(textProvider: { range, _ in
            range.upperBound <= ns.length ? ns.substring(with: range) : nil
        }))
        .flatMap { $0.captures }
        .count
    let t2 = DispatchTime.now()
    func ms(_ a: DispatchTime, _ b: DispatchTime) -> Double { Double(b.uptimeNanoseconds - a.uptimeNanoseconds) / 1e6 }
    print(String(format: "%@ bytes=%d parse_ms=%.1f query_ms=%.1f total_ms=%.1f captures=%d",
                 language.tsName, text.utf8.count, ms(t0, t1), ms(t1, t2), ms(t0, t2), captures))
}

let done = DispatchSemaphore(value: 0)
Thread.detachNewThread {
    for language in [CodeLanguage.markdown, .toml, .json] {
        run(language)  // first pass warms caches
        run(language)
    }
    done.signal()
}
done.wait()
