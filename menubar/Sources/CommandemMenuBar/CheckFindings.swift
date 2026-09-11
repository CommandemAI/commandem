import SwiftUI

// CheckFindings (phase 153, the minor-edit-parity remainder): map the last
// check run's failure output onto file:line so a failing test is one click
// from its line in the editor -- without leaving for VS Code. The data comes
// from `commandem check <proj> --last --json` (a READ of the stored report;
// it never re-runs the check), whose per-result msgs + raw_output carry the
// compiler/test locations. Parsing is pure and probe-tested; the bar reuses
// the editor's existing go-to-line jump rather than forking the dependency's
// gutter (CodeEditSourceEditor has no diagnostics API -- audited 2026-09-11;
// route-never-rebuild says annotate in OUR chrome, not their gutter).
enum CheckFindings {
    struct Finding: Equatable, Identifiable {
        let file: String // as printed by the tool (often repo-relative)
        let line: Int
        let message: String
        var id: String { "\(file):\(line):\(message.prefix(40))" }
    }

    /// Matches the compiler/test location grammar shared by Go, clang, swiftc,
    /// ruff, tsc: `path/file.ext:LINE[:COL][:] message`. Anchored to a word
    /// boundary so a stray colon inside prose does not become a finding.
    private static let locPattern = try! NSRegularExpression(
        pattern: #"([\w@./+-]+\.[A-Za-z]{1,10}):(\d+)(?::\d+)?:?\s*(.*)"#)

    /// parse extracts findings from the `check --last --json` report body:
    /// every failing result's msg plus raw_output, line by line, deduped.
    static func parse(reportJSON data: Data) -> [Finding] {
        struct Rep: Decodable {
            struct Res: Decodable {
                let ok: Bool
                let msg: String?
            }
            let results: [Res]?
            let raw_output: String?
        }
        struct Wrapped: Decodable { let report: Rep }
        guard let w = decodeJSON(Wrapped.self, from: data, context: "check-last") else { return [] }
        var text = ""
        for r in w.report.results ?? [] where !r.ok {
            text += (r.msg ?? "") + "\n"
        }
        text += w.report.raw_output ?? ""
        return parseText(text)
    }

    /// parseText is the line scanner (split out so probes feed raw text).
    static func parseText(_ text: String) -> [Finding] {
        var out: [Finding] = []
        var seen = Set<String>()
        for lineStr in text.split(separator: "\n", omittingEmptySubsequences: true) {
            let s = String(lineStr)
            let range = NSRange(s.startIndex..., in: s)
            guard let m = locPattern.firstMatch(in: s, range: range),
                  let fr = Range(m.range(at: 1), in: s),
                  let lr = Range(m.range(at: 2), in: s),
                  let line = Int(s[lr]) else { continue }
            let file = String(s[fr])
            var msg = ""
            if let mr = Range(m.range(at: 3), in: s) {
                msg = String(s[mr]).trimmingCharacters(in: .whitespaces)
            }
            let f = Finding(file: file, line: line, message: msg)
            if seen.insert(f.id).inserted { out.append(f) }
        }
        return out
    }

    /// matching filters findings to the OPEN file: the tool prints paths
    /// relative to wherever it ran, so match by path SUFFIX components
    /// (basename at minimum), never by exact equality.
    static func matching(_ findings: [Finding], openRelativePath: String) -> [Finding] {
        let open = openRelativePath.split(separator: "/").map(String.init)
        guard let openBase = open.last else { return [] }
        return findings.filter { f in
            let parts = f.file.split(separator: "/").map(String.init)
            guard parts.last == openBase else { return false }
            // Every component the finding DOES carry must match the open
            // path's tail, so pkg/a/util.go never matches pkg/b/util.go.
            let tail = open.suffix(parts.count)
            return Array(tail) == parts
        }
    }
}

// CheckFindingsBar: the compact clickable strip above the editor. SHORT AND
// SHALLOW by design (capped at maxShown flat buttons -- the composed-rows
// exception), each jumping via the editor's existing go-to-line.
struct CheckFindingsBar: View {
    let findings: [CheckFindings.Finding]
    let onJump: (Int) -> Void
    static let maxShown = 4

    var body: some View {
        if !findings.isEmpty {
            VStack(alignment: .leading, spacing: 2) {
                ForEach(findings.prefix(Self.maxShown)) { f in
                    Button {
                        onJump(f.line)
                    } label: {
                        HStack(spacing: 6) {
                            Image(systemName: "exclamationmark.triangle.fill")
                                .foregroundStyle(StatusPalette.bad).font(.caption2)
                            Text("L\(f.line)")
                                .font(.system(.caption2, design: .monospaced).weight(.semibold))
                            Text(f.message.isEmpty ? "check failure" : f.message)
                                .font(.caption2).lineLimit(1).truncationMode(.tail)
                                .foregroundStyle(.secondary)
                        }
                    }
                    .buttonStyle(.borderless)
                }
                if findings.count > Self.maxShown {
                    Text("+\(findings.count - Self.maxShown) more findings in this file")
                        .font(.caption2).foregroundStyle(.secondary)
                }
            }
            .padding(.horizontal, Space.md).padding(.vertical, 4)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(StatusPalette.bad.opacity(0.07))
        }
    }
}
