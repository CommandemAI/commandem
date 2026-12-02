import Foundation

extension CommandemAPI {
    // bots reads the squadron templates and Loadout names (GET /api/bots).
    // Read-only: templates and Loadouts are authored on the Mac.
    func bots() async throws -> BotsResponse {
        if demo { return DemoData.bots }
        return try await get("/api/bots")
    }
}
