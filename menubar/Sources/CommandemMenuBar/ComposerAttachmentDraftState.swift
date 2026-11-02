import Foundation
import Observation

/// UI-only pending-attachment storage. The chat's array facade forwards every
/// write here; image values and send/history admission remain unchanged.
@Observable
@MainActor
final class ComposerAttachmentDraftState {
    private(set) var images: [String] = []
    private(set) var epoch = UUID()

    func replace(_ images: [String]) {
        // Lifetime advances even if observation coalesces an equal array write.
        // No payload comparison, hashing, decoding or persistence is needed.
        // Only the attachment leaf observes this token, so equal-value writes
        // still refresh its rendered occurrence lifetime without broad reads.
        epoch = UUID()
        self.images = images
    }
}

/// Ownership of the rendered attachment draft, never live-turn activity.
/// Host registration and mutation epoch supply their separate UI lifetimes.
struct ComposerAttachmentScope: Equatable {
    let chatObject: ObjectIdentifier
    let namespace: String
    let generation: Int
    let provider: String
    let account: String
    let project: String
    let session: String?
}
