import Foundation

// A small on-device cache so the Chat tab shows the LAST KNOWN session list
// and transcript INSTANTLY on open -- instead of a blank loading state --
// while the real fetch refreshes it in the background (TestFlight "loads
// too slowly" report; see also /api/session's gzip fix, cmd/commandem/
// web.go's gzipAPIResponses, which cuts the WIRE cost of the same fetch).
// Stale-while-revalidate: cached data is a speed optimization only, never a
// source of truth -- a miss, a decode failure, or a write failure all
// degrade silently to "load from the network as before".
enum MobileChatCache {
    private static let directoryName = "CommandemChatCache"
    // Most-recently-written entries kept; a chat history can span many
    // projects and sessions, so this bounds on-disk growth rather than
    // caching forever.
    private static let recentCap = 60

    private static var baseDir: URL? {
        guard let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first else { return nil }
        let dir = caches.appendingPathComponent(directoryName, isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }

    private static func sessionsKey(project: String, provider: String) -> String {
        "sessions-\(safe(project))-\(safe(provider))"
    }
    private static func transcriptKey(project: String, provider: String, id: String) -> String {
        "session-\(safe(project))-\(safe(provider))-\(safe(id))"
    }
    private static func safe(_ s: String) -> String {
        s.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? "x"
    }

    static func sessions(project: String, provider: String) -> [ChatSession]? {
        read([ChatSession].self, key: sessionsKey(project: project, provider: provider))
    }

    static func saveSessions(_ sessions: [ChatSession], project: String, provider: String) {
        write(sessions, key: sessionsKey(project: project, provider: provider))
    }

    // CachedTranscript intentionally excludes the server revision/ETag: a
    // background refresh always does the SAME unconditional fetch
    // loadTranscript already did (simplicity over a conditional-request
    // optimization this fix doesn't need), it only paints sooner.
    struct CachedTranscript: Codable {
        let messages: [ChatMessage]
        let model: String?
        let effort: String?
    }

    static func transcript(project: String, provider: String, id: String) -> CachedTranscript? {
        read(CachedTranscript.self, key: transcriptKey(project: project, provider: provider, id: id))
    }

    static func saveTranscript(messages: [ChatMessage], model: String?, effort: String?,
                               project: String, provider: String, id: String) {
        write(CachedTranscript(messages: messages, model: model, effort: effort),
              key: transcriptKey(project: project, provider: provider, id: id))
    }

    private static func fileURL(_ key: String) -> URL? {
        baseDir?.appendingPathComponent(key + ".json")
    }

    private static func read<T: Decodable>(_ type: T.Type, key: String) -> T? {
        guard let url = fileURL(key), let data = try? Data(contentsOf: url) else { return nil }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        return try? decoder.decode(T.self, from: data)
    }

    private static func write<T: Encodable>(_ value: T, key: String) {
        guard let url = fileURL(key) else { return }
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        guard let data = try? encoder.encode(value) else { return }
        try? data.write(to: url, options: .atomic)
        enforceBound()
    }

    // Bounds total disk usage: the oldest-by-modification-date entries past
    // recentCap are pruned opportunistically on write, never on read (a read
    // must never pay eviction cost on the fast path this cache exists for).
    private static func enforceBound() {
        guard let dir = baseDir,
              let items = try? FileManager.default.contentsOfDirectory(
                at: dir, includingPropertiesForKeys: [.contentModificationDateKey]) else { return }
        guard items.count > recentCap else { return }
        let sorted = items.sorted { a, b in
            let da = (try? a.resourceValues(forKeys: [.contentModificationDateKey]))?.contentModificationDate ?? .distantPast
            let db = (try? b.resourceValues(forKeys: [.contentModificationDateKey]))?.contentModificationDate ?? .distantPast
            return da < db
        }
        for url in sorted.prefix(sorted.count - recentCap) {
            try? FileManager.default.removeItem(at: url)
        }
    }
}
