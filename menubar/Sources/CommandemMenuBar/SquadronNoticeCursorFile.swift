import Darwin
import Foundation

/// Access runs on this actor's executor, away from the view and chat store.
actor SquadronNoticeCursorFile {
    typealias Cursors = [String: SquadronChatUpdates.Cursor]
    static let limit = 512
    static let maxBytes = 4 * 1024 * 1024

    private struct File: Codable {
        let version: Int
        let cursors: Cursors
    }

    private let directory: URL?
    private var writable = true

    init(directory: URL? = nil) {
        self.directory = directory
    }

    private var fileURL: URL {
        (directory ?? CommandemSupportDir.resolved).appendingPathComponent("squadron-notice-cursors.json")
    }

    func load() -> Cursors {
        let url = fileURL
        guard let handle = try? FileHandle(forReadingFrom: url) else { return [:] }
        defer { try? handle.close() }
        guard let data = try? handle.read(upToCount: Self.maxBytes + 1), data.count <= Self.maxBytes,
              let file = try? JSONDecoder().decode(File.self, from: data), file.version == 1 else {
            // An unreadable file may have been written by a newer app.
            writable = false
            return [:]
        }
        return Self.bounded(file.cursors)
    }

    func save(_ cursors: Cursors) {
        guard writable, let data = try? JSONEncoder().encode(File(version: 1, cursors: Self.bounded(cursors))),
              data.count <= Self.maxBytes else { return }
        let url = fileURL
        let directory = url.deletingLastPathComponent()
        let scratch = directory.appendingPathComponent(".squadron-notice-cursors-\(UUID().uuidString)")
        let manager = FileManager.default
        do {
            try manager.createDirectory(at: directory, withIntermediateDirectories: true)
            guard manager.createFile(atPath: scratch.path, contents: nil, attributes: [.posixPermissions: 0o600])
            else { return }
            defer { try? manager.removeItem(at: scratch) }
            try data.write(to: scratch)
            _ = rename(scratch.path, url.path)
        } catch {
            // The in-memory cursor still suppresses duplicate notices this session.
        }
    }

    static func bounded(_ cursors: Cursors) -> Cursors {
        guard cursors.count > limit else { return cursors }
        let recent = cursors.keys.sorted {
            let first = cursors[$0]?.touchedAt ?? 0
            let second = cursors[$1]?.touchedAt ?? 0
            return first == second ? $0 < $1 : first > second
        }.prefix(limit)
        return Dictionary(uniqueKeysWithValues: recent.compactMap { key in cursors[key].map { (key, $0) } })
    }
}
