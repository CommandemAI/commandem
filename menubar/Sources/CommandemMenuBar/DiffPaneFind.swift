import AppKit
import Foundation

/// Read projection only. Quoted Git names are decoded for matching and file
/// actions; the original patch header is never rewritten.
enum GitDiffPath {
    static func decode(_ spelling: String) -> String? {
        guard spelling.hasPrefix("\"") else { return spelling }
        let input = Array(spelling.utf8)
        guard input.count >= 2, input.last == 34 else { return nil }
        var bytes: [UInt8] = [], i = 1
        while i < input.count - 1 {
            let byte = input[i]; i += 1
            if byte == 34 { return nil }
            if byte != 92 { bytes.append(byte); continue }
            guard i < input.count - 1 else { return nil }
            let escaped = input[i]; i += 1
            if (48...55).contains(escaped) {
                var value = Int(escaped - 48), digits = 1
                while digits < 3, i < input.count - 1, (48...55).contains(input[i]) {
                    value = value * 8 + Int(input[i] - 48); i += 1; digits += 1
                }
                guard value <= 255 else { return nil }
                bytes.append(UInt8(value))
            } else {
                let controls: [UInt8: UInt8] = [97: 7, 98: 8, 102: 12,
                    110: 10, 114: 13, 116: 9, 118: 11, 34: 34, 92: 92]
                guard let decoded = controls[escaped] else { return nil }
                bytes.append(decoded)
            }
        }
        return String(bytes: bytes, encoding: .utf8)
    }

    /// +++/--- carries an unambiguous full name even when an unquoted path
    /// contains spaces or " b/". The optional tab introduces Git's timestamp.
    static func metadataPath(_ line: String) -> String? {
        let spelling = String(line.dropFirst(4)).components(separatedBy: "\t")[0]
        guard let path = decode(spelling), path != "/dev/null" else { return nil }
        return path.hasPrefix("a/") || path.hasPrefix("b/") ? String(path.dropFirst(2)) : path
    }

    static func headerPath(_ line: String) -> String? {
        guard line.hasPrefix("diff --git ") else { return nil }
        let body = String(line.dropFirst(11))
        if body.hasPrefix("\"") {
            var escaped = false
            for index in body.indices.dropFirst() {
                let character = body[index]
                if escaped { escaped = false; continue }
                if character == "\\" { escaped = true; continue }
                if character == "\"" {
                    let remainder = body[body.index(after: index)...]
                    guard remainder.hasPrefix(" ") else { return nil }
                    return stripDestination(decode(String(remainder.dropFirst())))
                }
            }
            return nil
        }
        if let separator = body.range(of: " \"b/", options: .backwards) {
            return stripDestination(decode(String(body[body.index(after: separator.lowerBound)...])))
        }
        var candidates: [(old: String, destination: String)] = [], start = body.startIndex
        while start < body.endIndex, let separator = body.range(of: " b/", range: start..<body.endIndex) {
            let old = String(body[..<separator.lowerBound])
            let destination = String(body[body.index(after: separator.lowerBound)...])
            if old.hasPrefix("a/"), let path = stripDestination(destination) {
                candidates.append((old: String(old.dropFirst(2)), destination: path))
            }
            start = separator.upperBound
        }
        if candidates.count == 1 { return candidates[0].destination }
        let identical = candidates.filter { $0.old.utf16.elementsEqual($0.destination.utf16) }
        return identical.count == 1 ? identical[0].destination : nil
    }

    private static func stripDestination(_ path: String?) -> String? {
        guard let path, path.hasPrefix("b/") else { return nil }
        return String(path.dropFirst(2))
    }

    static func sections(_ source: String) -> [(path: String, text: String)] {
        var result: [(path: String, text: String)] = []
        var lines: [String] = [], path: String?
        var inHeader = true, modeMarker = ""
        func flush() {
            if !lines.isEmpty {
                result.append((path: path ?? "", text: lines.joined(separator: "\n")))
            }
            lines = []; path = nil
        }
        for line in source.split(separator: "\n", omittingEmptySubsequences: false).map(String.init) {
            if line == "==== STAGED ====" || line == "==== UNSTAGED ====" {
                flush(); modeMarker = line
            } else if line.hasPrefix("diff --git ") {
                flush(); path = headerPath(line)
                lines = modeMarker.isEmpty ? [line] : [modeMarker, line]; inHeader = true
            } else if !lines.isEmpty {
                lines.append(line)
                if line.hasPrefix("@@") { inHeader = false }
                if inHeader, line.hasPrefix("+++ "), let admitted = metadataPath(line) { path = admitted }
                else if inHeader, line.hasPrefix("--- "), path == nil { path = metadataPath(line) }
                else if inHeader, line.hasPrefix("rename to ") { path = decode(String(line.dropFirst(10))) }
            }
        }
        flush()
        return result
    }
}

enum DiffPaneFind {
    /// Per mounted pane, never shared across projects. Parsing depends only on
    /// redacted source changes; query changes reuse the section admission.
    final class Memo {
        private var display: String? = nil
        private var sections: [(path: String, text: String)] = []
        private var untracked: [String] = []
        private var files: [CommandemDiff.DiffFile] = []
        private var query: String? = nil
        private var lens: [String] = []
        private var result: Projection?
        func project(display: String, untracked: [String], files: [CommandemDiff.DiffFile],
                     query: String, lens: [String]) -> Projection {
            let changed = self.display.map { !DiffPaneFind.exact($0, display) } ?? true
            if !changed, DiffPaneFind.exactList(self.untracked, untracked),
               self.files.count == files.count, zip(self.files, files).allSatisfy({ pair in
                   DiffPaneFind.exact(pair.0.id, pair.1.id) && DiffPaneFind.exact(pair.0.path, pair.1.path)
                       && pair.0.staged == pair.1.staged && pair.0.status == pair.1.status
               }), self.query.map({ DiffPaneFind.exact($0, query) }) == true,
               DiffPaneFind.exactList(self.lens, lens), let result { return result }
            if changed { sections = GitDiffPath.sections(display); self.display = display }
            self.untracked = untracked; self.files = files; self.query = query; self.lens = lens
            let result = DiffPaneFind.project(display: display, sections: sections,
                untracked: untracked, files: files, query: query, lens: lens)
            self.result = result
            return result
        }
    }

    private static func exact(_ a: String, _ b: String) -> Bool { a.utf16.elementsEqual(b.utf16) }
    private static func exactList(_ a: [String], _ b: [String]) -> Bool {
        a.count == b.count && zip(a, b).allSatisfy { exact($0.0, $0.1) }
    }

    struct Projection {
        let diff: String
        let untracked: [String]
        let files: [CommandemDiff.DiffFile]
        let filtering: Bool
        let unknownSections: Int
        var hasContent: Bool { !diff.isEmpty || !untracked.isEmpty || !files.isEmpty }
    }

    static func includes(path: String, query: String, lens: [String]) -> Bool {
        !path.isEmpty && (query.isEmpty || path.range(of: query, options: .caseInsensitive) != nil)
            && (lens.isEmpty || lens.contains { DiffLens.matches(diffPath: path, claimed: $0) })
    }

    /// Only the displayed redacted diff enters the search projection. Raw
    /// content is supplied separately, after path selection, for exact patches.
    static func project(display: String, untracked: [String], files: [CommandemDiff.DiffFile],
                        query: String, lens: [String]) -> Projection {
        project(display: display, sections: GitDiffPath.sections(display),
                untracked: untracked, files: files, query: query, lens: lens)
    }

    private static func project(display: String, sections: [(path: String, text: String)],
                                untracked: [String], files: [CommandemDiff.DiffFile],
                                query: String, lens: [String]) -> Projection {
        let filtering = !query.isEmpty || !lens.isEmpty
        let selected = filtering
            ? sections.filter { includes(path: $0.path, query: query, lens: lens) }
                .map(\.text).joined(separator: "\n")
            : display
        return Projection(diff: selected,
            untracked: untracked.filter { includes(path: $0, query: query, lens: lens) },
            files: files.filter { includes(path: $0.path, query: query, lens: lens) },
            filtering: filtering, unknownSections: sections.filter { $0.path.isEmpty }.count)
    }

    struct HunkSelection {
        let display: [CommandemDiff.Hunk]
        let raw: [CommandemDiff.Hunk]
        let aligned: Bool
        func patch(at index: Int) -> CommandemDiff.Hunk? {
            guard aligned, index >= 0, index < raw.count else { return nil }
            return raw[index]
        }
    }

    /// One rendered observation and the mode that actually produced its bytes.
    /// Equality deliberately uses exact UTF-16, including canonically distinct
    /// path spellings. A current picker value alone is not action provenance.
    struct PresentationIdentity: Equatable {
        let mode: CommandemDiff.Mode
        let loadedMode: CommandemDiff.Mode?
        let loading: Bool
        let display: String
        let raw: String
        let query: String
        let lens: [String]
        let untracked: [String]

        static func == (lhs: Self, rhs: Self) -> Bool {
            lhs.mode == rhs.mode && lhs.loadedMode == rhs.loadedMode && lhs.loading == rhs.loading
                && DiffPaneFind.exact(lhs.display, rhs.display) && DiffPaneFind.exact(lhs.raw, rhs.raw)
                && DiffPaneFind.exact(lhs.query, rhs.query) && DiffPaneFind.exactList(lhs.lens, rhs.lens)
                && DiffPaneFind.exactList(lhs.untracked, rhs.untracked)
        }

        /// The returned value is the captured Stage/Unstage direction. Nil
        /// means loading, stale source/filter identity, or a mode transition.
        func reverse(current: Self) -> Bool? {
            guard !loading, loadedMode == mode, mode != .both, self == current else { return nil }
            return mode == .staged
        }
    }

    static func select(display: [CommandemDiff.Hunk], raw: [CommandemDiff.Hunk],
                       query: String, lens: [String]) -> HunkSelection {
        // Unfiltered display retains uncertain paths without trusting them for
        // actions. Active path queries/lenses still require an admitted path.
        let filtering = !query.isEmpty || !lens.isEmpty
        let indices = filtering
            ? display.indices.filter { includes(path: display[$0].filePath, query: query, lens: lens) }
            : Array(display.indices)
        let aligned = display.count == raw.count && zip(display, raw).allSatisfy { pair in
            !pair.0.filePath.isEmpty && exact(pair.0.filePath, pair.1.filePath)
                && exact(pair.0.fileHeader, pair.1.fileHeader) && exact(pair.0.header, pair.1.header)
        }
        return HunkSelection(display: indices.map { display[$0] },
                             raw: aligned ? indices.map { raw[$0] } : [], aligned: aligned)
    }

    /// Binary, rename-only and mode-only sections have no @@ body. Preserve
    /// their admitted display metadata instead of manufacturing an empty view.
    /// The caller supplies the redacted display source, never rawOutput.
    static func nonHunkMetadata(display: String, query: String, lens: [String]) -> String {
        let filtering = !query.isEmpty || !lens.isEmpty
        return GitDiffPath.sections(display).filter { section in
            (!filtering || includes(path: section.path, query: query, lens: lens))
                && !section.text.split(separator: "\n").contains { $0.hasPrefix("@@") }
        }.map(\.text).joined(separator: "\n")
    }

    struct HunkDocument {
        let text: NSAttributedString
        let truncated: Bool
        let shownHunks: Int
    }

    /// Render projection only: display hunk bodies may be excerpted; raw patch
    /// values remain complete and action indices still name selected originals.
    @MainActor static func document(selection: HunkSelection, staged: Bool, untracked: [String],
                                   metadata: String = "", lineBudget: Int = HunkStagingView.lineBudget,
                                   actionable: Bool = true,
                                   commentable: Bool = false,
                                   comments: [DiffLineComment] = [],
                                   hunkCap: Int = HunkStagingView.hunkDisplayCap,
                                   textCap: Int = DisplaySlice.cap / 3) -> HunkDocument {
        let counts = selection.display.map { $0.body.split(separator: "\n", omittingEmptySubsequences: false).count + 1 }
        let shown = HunkStagingView.budgetedHunkCount(lineCounts: counts, budget: lineBudget, cap: hunkCap)
        var remaining = max(0, lineBudget), truncated = shown < selection.display.count
        let hunks = selection.display.prefix(shown).map { hunk -> CommandemDiff.Hunk in
            let lines = hunk.body.split(separator: "\n", omittingEmptySubsequences: false)
            let allowed = max(0, min(DiffText.maxLines, remaining - 1))
            let body = lines.prefix(allowed).map(String.init).joined(separator: "\n")
            remaining = max(0, remaining - min(lines.count, allowed) - 1)
            truncated = truncated || lines.count > allowed
            return .init(filePath: hunk.filePath, fileHeader: hunk.fileHeader, header: hunk.header, body: body)
        }
        let full = NSMutableAttributedString(string: "")
        if selection.display.contains(where: { $0.filePath.isEmpty })
            || GitDiffPath.sections(metadata).contains(where: { $0.path.isEmpty }) {
            full.append(NSAttributedString(string:
                "Some loaded diff paths could not be verified. Their unfiltered content is shown without hunk actions.\n\n",
                attributes: [.font: DiffDoc.chromeFont, .foregroundColor: NSColor.secondaryLabelColor]))
        }
        if !selection.aligned, !selection.display.isEmpty {
            full.append(NSAttributedString(string: "Hunk actions unavailable: displayed and raw patch identities could not be verified.\n\n",
                attributes: [.font: DiffDoc.chromeFont, .foregroundColor: NSColor.secondaryLabelColor]))
        }
        full.append(DiffDoc.build(hunks: hunks, staged: staged,
            linkable: actionable && selection.aligned ? min(shown, selection.raw.count) : 0,
            commentable: commentable, comments: comments))
        if !metadata.isEmpty {
            full.append(NSAttributedString(string: "Changes without text hunks\n",
                attributes: [.font: DiffDoc.chromeFont, .foregroundColor: NSColor.secondaryLabelColor]))
            if remaining > 0 {
                let rendered = DiffText.displayLines(metadata, cap: remaining)
                truncated = truncated || rendered.total > rendered.lines.count
                for line in rendered.lines {
                    full.append(NSAttributedString(string: line + "\n",
                        attributes: [.font: DiffDoc.bodyFont, .foregroundColor: DiffDoc.lineColor(line)]))
                }
            } else {
                truncated = true
                full.append(NSAttributedString(string: "Non-text changes omitted from this excerpt. Narrow the path filter to see them.\n",
                    attributes: [.font: DiffDoc.chromeFont, .foregroundColor: NSColor.secondaryLabelColor]))
            }
        }
        if !untracked.isEmpty {
            full.append(NSAttributedString(string: "Untracked (\(untracked.count))\n",
                attributes: [.font: DiffDoc.chromeFont, .foregroundColor: NSColor.secondaryLabelColor]))
            full.append(NSAttributedString(string: untracked.joined(separator: "\n"),
                attributes: [.font: DiffDoc.bodyFont, .foregroundColor: NSColor.systemGreen]))
        }
        let window = PaneDocumentFind.window(in: full.string, around: NSRange(location: 0, length: 0), cap: textCap)
        truncated = truncated || window.length < full.length
        return HunkDocument(text: full.attributedSubstring(from: window), truncated: truncated, shownHunks: shown)
    }

    /// Porcelain v2 -z starts each record with a non-space type, so the
    /// generic capture's leading whitespace trim cannot alter status or names.
    /// Rename destination is followed by a separate original-name NUL record.
    static func statusFiles(_ output: String) -> [CommandemDiff.DiffFile]? {
        guard !output.isEmpty else { return [] }
        var records = output.split(separator: "\0", omittingEmptySubsequences: false).map(String.init)
        guard records.last == "" else { return nil }
        records.removeLast()
        var result: [CommandemDiff.DiffFile] = [], i = 0
        while i < records.count {
            let record = records[i]; i += 1
            guard !record.contains("\u{FFFD}") else { return nil }
            if record.hasPrefix("? ") {
                let path = String(record.dropFirst(2)); guard !path.isEmpty else { return nil }
                result.append(.init(id: "u:\(path)", path: path, staged: false, status: "?"))
                continue
            }
            guard let type = record.first else { return nil }
            let count: Int
            switch type {
            case "1": count = 8
            case "2": count = 9
            case "u": count = 10
            default: return nil
            }
            let fields = record.split(separator: " ", maxSplits: count, omittingEmptySubsequences: false)
            guard fields.count == count + 1, fields[1].utf8.count == 2,
                  !fields[count].isEmpty, fields[2].utf8.count == 4,
                  fields[2].first == "N" || fields[2].first == "S" else { return nil }
            // Porcelain v2 submodule evidence has fixed C/M/U positions.
            let submodule = Array(fields[2].utf8)
            guard submodule == Array("N...".utf8)
                || (submodule[0] == 83
                    && (submodule[1] == 46 || submodule[1] == 67)
                    && (submodule[2] == 46 || submodule[2] == 77)
                    && (submodule[3] == 46 || submodule[3] == 85)) else { return nil }
            let modeIndices = type == "u" ? Array(3...6) : Array(3...5)
            let hashIndices = type == "u" ? Array(7...9) : Array(6...7)
            guard modeIndices.allSatisfy({ fields[$0].utf8.count == 6 && fields[$0].utf8.allSatisfy { (48...55).contains($0) } }),
                  hashIndices.allSatisfy({ (fields[$0].utf8.count == 40 || fields[$0].utf8.count == 64)
                      && fields[$0].utf8.allSatisfy { (48...57).contains($0) || (97...102).contains($0) } }) else { return nil }
            let xy = Array(fields[1])
            let permitted = Set(".MTADRCU")
            guard xy.allSatisfy({ permitted.contains($0) }) else { return nil }
            if type == "2" {
                let score = fields[8]
                guard let kind = score.first, (kind == "R" || kind == "C"), xy.contains(kind),
                      let similarity = Int(score.dropFirst()), (0...100).contains(similarity),
                      i < records.count, !records[i].isEmpty, !records[i].contains("\u{FFFD}") else { return nil }
                i += 1
            } else if type == "1", xy.contains("R") || xy.contains("C") { return nil }
            let path = String(fields[count]), index = xy[0], work = xy[1]
            if index != "." {
                result.append(.init(id: "s:\(path)", path: path, staged: true, status: String(index)))
            }
            if work != "." {
                result.append(.init(id: "u:\(path)", path: path, staged: false, status: String(work)))
            }
        }
        return result
    }

    static func untrackedDocument(_ files: [String]) -> String {
        files.isEmpty ? "" : "Untracked (\(files.count))\n" + files.joined(separator: "\n")
    }
}
