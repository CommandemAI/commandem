#if DEBUG
import AppKit
import SwiftUI

/// Off-screen sample of the relaunch notice strip (COMMANDEM_SNAPSHOT_ONLY=relaunch-resume): pending with its
/// reconnecting with elapsed seconds, pending with countdown and Undo, sent with Stop, the manual Continue, and the failed-reattach line with Reopen.
extension Snapshot {
    @MainActor static func renderRelaunchResumeSamples(into dir: String) {
        for dark in [false, true] {
            shot("relaunch-resume-\(dark ? "dark" : "light")", into: dir, size: CGSize(width: 760, height: 370)) {
                VStack(alignment: .leading, spacing: Space.md) {
                    ChatRelaunchResumeBanner(state: .reconnecting(since: Date().addingTimeInterval(-7.4)))
                    ChatRelaunchResumeBanner(state: .pending(deadline: Date().addingTimeInterval(8.5)))
                    ChatRelaunchResumeBanner(state: .sent)
                    ChatRelaunchResumeBanner(state: .manualOffer)
                    ChatRelaunchResumeBanner(
                        state: .reattachFailed(RelaunchReattachFailure.line(forSkipReason: "settings_privacy_or_account_changed")?.text ?? ""),
                        onReopen: {})
                    ChatRelaunchResumeBanner(
                        state: .reattachFailed(RelaunchReattachFailure.line(forSkipReason: "policy_or_ambiguous_identity_refused_record_retired")?.text ?? ""),
                        onReopen: {})
                    ChatRelaunchResumeBanner(
                        state: .reattachFailed(RelaunchReattachFailure.line(forSkipReason: "prestart_state_changed")?.text ?? ""),
                        onReopen: {})
                }
                .padding(Space.lg)
                .frame(width: 760, height: 370, alignment: .topLeading)
                .background(Color(nsColor: .windowBackgroundColor))
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }
}
#endif
