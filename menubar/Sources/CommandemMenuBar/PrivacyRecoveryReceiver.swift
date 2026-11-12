import Foundation

// Acknowledgement only: fixed protocol through the existing finite receiving
// boundary. This never dispatches a provider, changes grants or retries work.
enum PrivacyRecoveryReceiver {
    typealias Transport = (String, ProjectNewsTransport.RecoveryOperation, Data, String?) async -> ProjectNewsTransport.Result
    struct Request: Encodable {
        let operation: String
        let episode: PrivacyRecoveryEpisode?
        let id: String
        let reviewedAt: String
        enum CodingKeys: String, CodingKey {
            case operation, episode, id, reviewedAt = "reviewed_at"
        }
    }
    struct Response: Decodable {
        let schemaVersion: Int
        let episode: PrivacyRecoveryEpisode?
        let episodes: [PrivacyRecoveryEpisode]?
        let reason: PrivacyRecoveryEpisode.Reason?
        let unknown: Bool?
        enum CodingKeys: String, CodingKey {
            case schemaVersion = "schema_version", episode, episodes, reason, unknown
        }
    }

    private struct ListRequest: Encodable { let operation = "list" }

    @MainActor
    static func status(of original: PrivacyRecoveryEpisode?, executable: String?) async -> PrivacyRecoveryInboxStore.StatusResult {
        // The held transport lease, not elapsed time or a requested kill,
        // proves that the preceding native worker is terminal and closed.
        guard ProjectNewsTransport.recoveryWorkerIsClosed else { return .unresolved }
        guard let original else { return .closed }
        guard original.isValid, original.reviewState == .unreviewed else { return .unavailable }
        if original.descriptor.retention == .ephemeral {
            switch await review(original, executable: executable) {
            case .confirmed(let updated): return .confirmed(updated)
            case .unavailable: return .unavailable
            case .unresolved: return .unresolved
            }
        }
        guard let executable, let root = goSupportRoot(),
              let request = try? JSONEncoder().encode(ListRequest()) else { return .unavailable }
        let result = await ProjectNewsTransport.reviewPrivacyRecovery(executable: executable,
            operation: .list, request: request, root: root)
        guard result.closed else { return .unresolved }
        guard result.ok, let response = try? decodeResponse(result.output),
              response.schemaVersion == 1, response.unknown != true,
              response.reason == nil || response.reason == PrivacyRecoveryEpisode.Reason.none,
              response.episode == nil else { return .unavailable }
        let records = response.episodes ?? []
        guard records.count <= 256, Set(records.map { $0.descriptor.id }).count == records.count,
              records.allSatisfy({ $0.isValid && $0.descriptor.retention == .standard && $0.publication == .saved }),
              let found = records.first(where: { $0.descriptor == original.descriptor }) else { return .unavailable }
        return .confirmed(found)
    }

    @MainActor
    static func review(_ episode: PrivacyRecoveryEpisode, executable: String?, now date: Date = Date(),
                       transport: Transport? = nil) async -> PrivacyRecoveryInboxStore.ReviewResult {
        guard episode.isValid, episode.reviewState == .unreviewed,
              let executable else { return .unavailable }
        let ephemeral = episode.descriptor.retention == .ephemeral
        // Only native ephemeral episodes may take the pure path. Standard
        // overlays whose save failed remain actionable only after canonical
        // persistence is confirmed; they cannot be acknowledged as saved.
        guard ephemeral ? episode.publication == .ephemeral : episode.publication == .saved else { return .unavailable }
        let operation: ProjectNewsTransport.RecoveryOperation = ephemeral ? .reviewEphemeral : .review
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let now = formatter.string(from: date)
        let request = Request(operation: operation.rawValue, episode: ephemeral ? episode : nil,
                              id: episode.descriptor.id, reviewedAt: now)
        guard let body = try? JSONEncoder().encode(request), body.count <= 4096 else { return .unavailable }
        // Swift-only support overrides are deliberately excluded: persistent
        // episodes were produced by Go's support root, not the native prefs root.
        let root = ephemeral ? nil : goSupportRoot()
        let result: ProjectNewsTransport.Result
        if let transport { result = await transport(executable, operation, body, root) }
        else { result = await ProjectNewsTransport.reviewPrivacyRecovery(executable: executable,
            operation: operation, request: body, root: root) }
        guard result.closed else { return .unresolved }
        let unconfirmed: PrivacyRecoveryInboxStore.ReviewResult = !ephemeral && result.launched ? .unresolved : .unavailable
        guard result.ok, let response = try? decodeResponse(result.output),
              response.schemaVersion == 1 else { return unconfirmed }
        if response.unknown == true { return .unresolved }
        if let reason = response.reason, reason != .none {
            // The fixed Go worker emits a closed reason with no episode only
            // for a known refusal. Commit-after-rename uncertainty sets unknown.
            guard response.episode == nil, response.episodes == nil else { return unconfirmed }
            return .unavailable
        }
        guard response.episodes == nil, let reviewed = response.episode,
              reviewed.confirmsReview(of: episode) else { return unconfirmed }
        if ephemeral && reviewed.reviewedAt.flatMap(PrivacyRecoveryDescriptor.utcDate) != PrivacyRecoveryDescriptor.utcDate(now) { return .unavailable }
        return .confirmed(reviewed)
    }

    static func decodeResponse(_ data: Data) throws -> Response {
        // Reuse the existing bounded raw scanner so duplicate or escaped-alias
        // members cannot be collapsed by Foundation before acknowledgement.
        let parsed = try SavedDeliveryJSON(data: data, limit: 512 * 1024)
        try parsed.root.members(["schema_version"], optional: ["episode", "episodes", "reason", "unknown"])
        try parsed.root.optionalBoolean("unknown")
        if let reason = parsed.root.optional("reason") { _ = try reason.text() }
        return try JSONDecoder().decode(Response.self, from: data)
    }

    static func goSupportRoot(environment: [String: String] = ProcessInfo.processInfo.environment,
                              home: String? = nil) -> String? {
        for key in ["COMMANDEM_HOME", "POLARIS_HOME"] {
            if let value = environment[key]?.trimmingCharacters(in: .whitespacesAndNewlines), !value.isEmpty {
                let root = value.replacingOccurrences(of: "/+$", with: "", options: .regularExpression)
                if root.isEmpty { break }
                return root.hasPrefix("/") && !root.contains("\0") ? root : nil
            }
        }
        // Production Go fails when HOME is absent. A test may supply the
        // explicit already-resolved home; never infer the owner's real home.
        guard let base = environment["HOME"].flatMap({ $0.isEmpty ? nil : $0 }) ?? home else { return nil }
        guard base.hasPrefix("/"), !base.contains("\0") else { return nil }
        return URL(fileURLWithPath: base).appendingPathComponent("Library/Application Support/commandem").standardizedFileURL.path
    }
}
