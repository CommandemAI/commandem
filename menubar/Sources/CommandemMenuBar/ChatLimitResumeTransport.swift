import Foundation

/// Local CLI transport only. The Go operation owns preferences, stores, usage
/// policy and continuation composition. Never infer readiness from stderr.
enum ChatLimitResumeTransport {
    static let maximumRequestBytes = 16 * 1024
    static let maximumResponseBytes = 16 * 1024
    enum Failure: Error { case invalidRequest, operationFailed, invalidResponse }

    static func encode(_ request: ChatLimitResumeRequest) throws -> String {
        guard request.action == .stage || request.lastAssistant == nil,
              (request.lastAssistant?.utf8.count ?? 0) <= 2400 else { throw Failure.invalidRequest }
        let data = try JSONEncoder().encode(request)
        guard data.count <= maximumRequestBytes,
              let input = String(data: data, encoding: .utf8) else { throw Failure.invalidRequest }
        return input
    }

    static func decode(_ output: String) throws -> ChatLimitResumeReply {
        guard output.utf8.count <= maximumResponseBytes,
              let data = output.data(using: .utf8) else { throw Failure.invalidResponse }
        let response = try JSONDecoder().decode(ChatLimitResumeReply.self, from: data)
        guard response.schemaVersion == 1 else { throw Failure.invalidResponse }
        return response
    }
}

extension ChatLimitResumeClient {
    static func live(commandemPath: String?) -> Self {
        Self { request in
            try await Task.detached(priority: .utility) {
                let input = try ChatLimitResumeTransport.encode(request)
                let result = await CommandemExec.capture(commandemPath: commandemPath,
                    ["announce", "auto-resume", "--json"], stdin: input, timeout: 12)
                guard result.ok else { throw ChatLimitResumeTransport.Failure.operationFailed }
                // capture collects stdout; this protocol accepts at most 16 KiB
                // and never interprets the separately captured stderr.
                return try ChatLimitResumeTransport.decode(result.output)
            }.value
        }
    }
}
