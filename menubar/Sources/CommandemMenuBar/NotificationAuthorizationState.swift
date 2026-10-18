import Foundation
import UserNotifications

/// A background-readable native-submission decision. No lock spans a system
/// call or injected callback: RenderWatch can read this while main is wedged.
/// Generation fences keep a delayed initial settings read from replacing a
/// newer request outcome. This snapshot is eligibility, not delivery evidence.
final class NotificationAuthorizationState: @unchecked Sendable {
    private let lock = NSLock()
    private var eligible = false
    private var generation: UInt64 = 0

    var nativeEligible: Bool {
        lock.lock(); defer { lock.unlock() }
        return eligible
    }

    var settingsGeneration: UInt64 {
        lock.lock(); defer { lock.unlock() }
        return generation
    }

    func observe(status: Int, generation observedGeneration: UInt64) {
        lock.lock(); defer { lock.unlock() }
        guard generation == observedGeneration else { return }
        eligible = status == UNAuthorizationStatus.authorized.rawValue
            || status == UNAuthorizationStatus.provisional.rawValue
    }

    func completeRequest(granted: Bool) {
        lock.lock(); defer { lock.unlock() }
        generation &+= 1
        eligible = granted
    }
}
