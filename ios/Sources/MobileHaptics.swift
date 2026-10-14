import UIKit

// MobileHaptics is the one place every dispatch-confirming control fires
// feedback from, so the phone confirms an Allow/Deny/Kill/Queue action the
// same way system apps do -- a tap-only confirmation (a receipt line that
// might be off-screen, or arrives after a network round trip) is easy to
// miss on a phone, where a haptic lands immediately and needs no eyes.
@MainActor
enum MobileHaptics {
    enum Notice {
        case success
        case warning

        fileprivate var feedbackType: UINotificationFeedbackGenerator.FeedbackType {
            switch self {
            case .success: return .success
            case .warning: return .warning
            }
        }
    }

    /// Fire a system notification-style haptic. `.success` for an affirming
    /// action (Allow, Queue); `.warning` for a stopping/destructive one
    /// (Deny, Kill) -- distinct enough to feel different without implying
    /// the action itself failed.
    static func notify(_ notice: Notice) {
        UINotificationFeedbackGenerator().notificationOccurred(notice.feedbackType)
    }
}
