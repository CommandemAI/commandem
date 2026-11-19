import Foundation
import SwiftTreeSitter

/// Compiled highlight queries, one per language, built once and kept.
public final class TreeSitterModel: @unchecked Sendable {
    public static let shared = TreeSitterModel()

    private let lock = NSLock()
    private var cache: [TreeSitterLanguage: Query] = [:]
    private var failed: Set<TreeSitterLanguage> = []

    /// The highlight query for a language (with injections appended when the
    /// language asks for them), or nil for plain text or a query that fails to
    /// compile. Safe to call from any thread.
    public func query(for id: TreeSitterLanguage) -> Query? {
        lock.lock()
        defer { lock.unlock() }
        if let q = cache[id] { return q }
        if failed.contains(id) { return nil }
        guard let text = LanguageQueries.text(for: id),
              let language = Self.language(for: id),
              let query = try? Query(language: language, data: Data(text.utf8))
        else {
            failed.insert(id)
            return nil
        }
        cache[id] = query
        return query
    }

    private static func language(for id: TreeSitterLanguage) -> Language? {
        CodeLanguage.allLanguages.first { $0.id == id }?.language
    }
}
