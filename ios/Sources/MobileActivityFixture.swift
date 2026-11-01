import Foundation

/// Synthetic rendering input shared with the desktop and browser tests.
/// Only the DEBUG demo route opts in; it never reads a provider transcript.
enum MobileActivityFixture {
    private struct Corpus: Decodable { let cases: [Scenario] }
    private struct Scenario: Decodable { let id: String; let messages: [Message] }
    private struct Message: Decodable {
        let id: String
        let role: String
        let text: String
        let details: [Detail]
        let earlierSteps: Int?
    }
    private struct Detail: Decodable {
        let id: String
        let kind: MobileChatDetail.Kind
        let text: String
        let title: String?
        let output: String?
        let stepCount: Int?
    }
    enum FixtureError: Error { case missingResource, missingCase }

    static func messages(caseID: String, bundle: Bundle = .main) throws -> [ChatMessage] {
        guard let url = bundle.url(forResource: "v1", withExtension: "json") else {
            throw FixtureError.missingResource
        }
        return try messages(caseID: caseID, data: Data(contentsOf: url))
    }

    static func messages(caseID: String, data: Data) throws -> [ChatMessage] {
        let corpus = try JSONDecoder().decode(Corpus.self, from: data)
        guard let selected = corpus.cases.first(where: { $0.id == caseID }) else {
            throw FixtureError.missingCase
        }
        return selected.messages.map { message in
            ChatMessage(role: message.role, text: message.text, ts: nil, provider: "codex",
                        details: message.details.map { detail in
                            MobileChatDetail(kind: detail.kind, correlationID: detail.id,
                                             title: detail.title ?? (detail.kind == .thinking ? "Thinking" : "Tool"),
                                             text: detail.text, output: detail.output, filePath: nil, failed: false,
                                             stepCount: detail.stepCount)
                        }, localID: "synthetic-activity-\(message.id)", earlierSteps: message.earlierSteps)
        }
    }
}
