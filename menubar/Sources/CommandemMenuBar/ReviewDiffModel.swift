import Foundation

// Review redesign, lane B (spec: review-redesign-spec.md sections 3 and 5). Pure types: no view, no
// window, no I/O. ReviewDiffPane (lane C) feeds key presses through `reduce`.

/// One file of a branch diff, as `commandem diff <pattern> --branch <ref> --json` reports it.
struct BranchDiffFile: Decodable, Equatable {
    let path: String
    let old_path: String?
    let status: String?
    let binary: Bool
    let additions: Int
    let deletions: Int
    let patch: String
    let truncated: Bool

    init(path: String, old_path: String? = nil, status: String? = nil, binary: Bool = false,
         additions: Int = 0, deletions: Int = 0, patch: String = "", truncated: Bool = false) {
        self.path = path; self.old_path = old_path; self.status = status; self.binary = binary
        self.additions = additions; self.deletions = deletions; self.patch = patch; self.truncated = truncated
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = try c.decode(String.self, forKey: .path)
        old_path = try c.decodeIfPresent(String.self, forKey: .old_path)
        status = try c.decodeIfPresent(String.self, forKey: .status)
        binary = try c.decodeIfPresent(Bool.self, forKey: .binary) ?? false
        additions = try c.decodeIfPresent(Int.self, forKey: .additions) ?? 0
        deletions = try c.decodeIfPresent(Int.self, forKey: .deletions) ?? 0
        patch = try c.decodeIfPresent(String.self, forKey: .patch) ?? ""
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
    }
    private enum CodingKeys: String, CodingKey { case path, old_path, status, binary, additions, deletions, patch, truncated }
}

/// The `branch_diff` object of `diff --branch --json` (additive contract, spec section 4).
struct BranchDiff: Decodable, Equatable {
    let project: String
    let branch: String
    let base_oid: String?
    let head_oid: String?
    let merge_base_found: Bool
    let stat: String?
    let files: [BranchDiffFile]
    let truncated: Bool
    let total_files: Int
    let error: String

    private struct Envelope: Decodable { let branch_diff: BranchDiff }

    /// Decodes the verb's top-level object; nil when the shape is not `{"branch_diff": {...}}`.
    static func decode(_ data: Data) -> BranchDiff? {
        try? JSONDecoder().decode(Envelope.self, from: data).branch_diff
    }

    init(project: String, branch: String, base_oid: String? = nil, head_oid: String? = nil,
         merge_base_found: Bool = true, stat: String? = nil, files: [BranchDiffFile] = [],
         truncated: Bool = false, total_files: Int? = nil, error: String = "") {
        self.project = project; self.branch = branch; self.base_oid = base_oid; self.head_oid = head_oid
        self.merge_base_found = merge_base_found; self.stat = stat; self.files = files
        self.truncated = truncated; self.total_files = total_files ?? files.count; self.error = error
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decodeIfPresent(String.self, forKey: .project) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        base_oid = try c.decodeIfPresent(String.self, forKey: .base_oid)
        head_oid = try c.decodeIfPresent(String.self, forKey: .head_oid)
        merge_base_found = try c.decodeIfPresent(Bool.self, forKey: .merge_base_found) ?? true
        stat = try c.decodeIfPresent(String.self, forKey: .stat)
        files = try c.decodeIfPresent([BranchDiffFile].self, forKey: .files) ?? []
        truncated = try c.decodeIfPresent(Bool.self, forKey: .truncated) ?? false
        total_files = try c.decodeIfPresent(Int.self, forKey: .total_files) ?? files.count
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
    }
    private enum CodingKeys: String, CodingKey {
        case project, branch, base_oid, head_oid, merge_base_found, stat, files, truncated, total_files, error
    }
}

enum ReviewKey: Equatable { case nextItem, prevItem, nextFile, prevFile, unified, split }

enum ReviewDiffMode: String, Equatable { case unified, split }

struct ReviewSelection: Equatable {
    var item: String?
    var file: Int
    var mode: ReviewDiffMode

    init(item: String? = nil, file: Int = 0, mode: ReviewDiffMode = .unified) {
        self.item = item; self.file = file; self.mode = mode
    }
}

/// The selection reducer for j/k (items), n/p (files), u/s (view). A key at an end stays put; it never
/// wraps. Changing the item resets the file to the first. A selection whose item is gone (merged,
/// rejected, filtered out) falls to the first item. No key merges or rejects.
enum ReviewDiffModel {
    static func reduce(_ selection: ReviewSelection, key: ReviewKey, itemIDs: [String], fileCount: Int) -> ReviewSelection {
        var next = selection
        switch key {
        case .nextItem, .prevItem:
            guard !itemIDs.isEmpty else { next.item = nil; next.file = 0; return next }
            guard let current = selection.item, let index = itemIDs.firstIndex(of: current) else {
                next.item = itemIDs[0]; next.file = 0; return next
            }
            let target = key == .nextItem ? min(index + 1, itemIDs.count - 1) : max(index - 1, 0)
            if target != index { next.item = itemIDs[target]; next.file = 0 }
        case .nextFile:
            next.file = fileCount <= 0 ? 0 : min(selection.file + 1, fileCount - 1)
        case .prevFile:
            next.file = fileCount <= 0 ? 0 : max(min(selection.file, fileCount - 1) - 1, 0)
        case .unified: next.mode = .unified
        case .split: next.mode = .split
        }
        return next
    }
}
