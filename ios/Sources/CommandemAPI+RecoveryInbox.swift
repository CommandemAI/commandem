import CollaborationSyncContract
import Foundation

extension CommandemAPI: MobileRecoveryInboxServing {
    var recoveryInboxContext: MobileDestinationsContext { destinationsContext }

    func recoveryInbox() async throws -> CollaborationRecoveryInboxEnvelope {
        if demo {
            #if DEBUG
            switch ProcessInfo.processInfo.environment["COMMANDEM_IOS_RECOVERY_INBOX"] {
            case "empty":
                return try CollaborationRecoveryInboxEnvelope.decode(Data(
                    #"{"schema_version":1,"recovery_inbox":{"schema_version":1,"retries":[],"conflicts":[]}}"#.utf8))
            case "invalid":
                return try CollaborationRecoveryInboxEnvelope.decode(Data(
                    #"{"schema_version":99,"recovery_inbox":{"schema_version":1,"retries":[],"conflicts":[]}}"#.utf8))
            default: break
            }
            #endif
            return try CollaborationRecoveryInboxEnvelope.decode(Data(Self.recoveryInboxDemoJSON.utf8))
        }
        return try CollaborationRecoveryInboxEnvelope.decode(
            await getData("/api/collaboration/recovery-inbox"))
    }

    // Synthetic local illustration only; never a configured recovery action.
    private static let recoveryInboxDemoJSON = """
    {"schema_version":1,"recovery_inbox":{"schema_version":1,"retries":[],"conflicts":[{
      "id":"demo-conflict","binding_id":"demo-binding","source_kind":"note","source_id":"demo-note",
      "trigger":"conflict_detected","mechanism":"retained_revision_conflict","state":"pending",
      "at":"","local_revision":"demo-local","base_revision":"","remote_id":"","remote_revision":"demo-remote",
      "evidence":[],"unknown":["base_revision","remote_id","at"]
    }]}}
    """
}
