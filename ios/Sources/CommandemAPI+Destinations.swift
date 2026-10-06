import CollaborationSyncContract
import CryptoKit
import Foundation

extension CommandemAPI: MobileDestinationsServing {
    var destinationsContext: MobileDestinationsContext {
        MobileDestinationsContext(profileID: activeProfileID, baseURL: baseURL,
            configured: configured, demo: demo,
            credentialFingerprint: Data(SHA256.hash(data: Data(token.utf8))))
    }

    /// The existing authenticated GET helper owns URL construction, bearer
    /// transport, timeout and status checks. No provider request is made here.
    func savedDestinations() async throws -> CollaborationSyncEnvelope {
        if demo { return try CollaborationSyncEnvelope.decode(Data(Self.destinationDemoJSON.utf8)) }
        return try await get("/api/collaboration")
    }

    // Synthetic inspection only: not a configured file, current provider
    // authorization or an instruction to create/remove any destination.
    private static let destinationDemoJSON = """
    {"schema_version":1,"action":"contract","collaboration_sync":{
      "schema_version":1,"capability":"collaboration",
      "availability":[{"action":"adapters","available":true},{"action":"bindings","available":true},{"action":"preview","available":true},{"action":"apply","available":true},{"action":"pull","available":true},{"action":"health","available":true},{"action":"conflicts","available":true},{"action":"receipts","available":true},{"action":"conformance","available":true}],
      "privacy":{"content_free":true,"local_only_default":true,"incognito_no_persist_no_sync":true,"outbound_review_required":true},
      "adapters":[],"bindings":[{"binding":{"id":"demo-destination","local_project_id":"commandem","connection":{"provider":"local_markdown","account":"demo-account","profile":"Synthetic demo Profile"},"remote_container":"/demo/saved-destination","direction":"push","authority":"local_primary"},"credential_configured":false,"capability_revision":"synthetic-demo","updated_at":"synthetic-demo"}],
      "operations":[],"inbox":[],"health":[],"conflicts":[],"receipts":[],"tombstones":[],"open":[]}}
    """
}
