import Foundation

/// The active selection the owner chose to inspect. This does not attribute a
/// prior failure to that Profile and never grants permission to send a message.
struct AgentSetupIdentity: Equatable, Sendable {
    struct Invitation: Equatable {
        let provider: String
        let profile: String
        let scopeKey: String
        let ownerID: String
    }
    let provider: String
    let profile: String
    let commandemPath: String?
    let scopeKey: String
    let generation: Int
    let ownerID: String

    // Reconnecting or discovering the executable does not undo Later.
    var invitation: Invitation {
        Invitation(provider: provider, profile: profile, scopeKey: scopeKey, ownerID: ownerID)
    }
}
