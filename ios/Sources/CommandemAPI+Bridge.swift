import Foundation

extension CommandemAPI {
    // bridge reads the four counts and capped project cards (GET /api/bridge),
    // computed once in Go for every client.
    func bridge() async throws -> BridgeResponse {
        if demo { return DemoData.bridge }
        return try await get("/api/bridge")
    }
}
