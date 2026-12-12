#if DEBUG
import AppKit
import SwiftUI

/// Fakes the owner-step verb so snapshots and tests never spawn a process.
struct FakeYourStepRunner: YourStepRunner {
    var succeed = true
    func done(project: String, taskID: String) async -> YourStepResult { succeed ? .success : .failure() }
    func snooze(project: String, taskID: String, hours: Int) async -> YourStepResult { succeed ? .success : .failure() }
}

extension Snapshot {
    /// The Your steps group (cards with copyable note, Done, Snooze, Go to chat)
    /// and the Needs you marker on an anchored transcript message, light and dark.
    static func renderYourStepsSamples(into dir: String) {
        let steps = [
            YourStep(id: "owner_step:Commandem:t-1", project: "Commandem", taskID: "t-1",
                     title: "Create the App Store Connect record for ai.commandem",
                     missionID: "m-1", missionTitle: "Ship the iOS app",
                     note: "Open https://appstoreconnect.apple.com/apps and add the app.\n$ xcrun altool --list-apps\nBundle id: ai.commandem",
                     age: "2d", anchor: "latest", chatSession: "claude:tab-1"),
            YourStep(id: "owner_step:Nimbus:t-2", project: "Nimbus", taskID: "t-2",
                     title: "Back up the signing keystore", missionTitle: "Internal testing",
                     note: "Copy `~/keys/upload.jks` to the encrypted backup.", age: "5h"),
            YourStep(id: "owner_step:Commandem:t-3", project: "Commandem", taskID: "t-3",
                     title: "Approve the production signing identity",
                     missionID: "m-2", missionTitle: "Notarize the release", age: "1d",
                     anchor: "uuid:6f1c0c4e-9d1e-4c57-8a54-0a2f6b0d9c11", chatSession: "claude@lane-3",
                     askExcerpt: "...the notarization profile is ready. Please approve the Developer ID identity in Keychain, then tell me when it is done so I can resume the release build."),
            YourStep(id: "owner_step:Commandem:t-4", project: "Commandem", taskID: "t-4",
                     title: "Pick the release channel", missionID: "m-2", missionTitle: "Notarize the release",
                     age: "3h", anchor: "uuid:7a2d1d5f-0e2f-4d68-9b65-1b3a7c1e0d22", chatSession: "claude@lane-3",
                     askExcerpt: "Which channel should this go to, beta or stable?"),
            YourStep(id: "owner_step:Commandem:t-5", project: "Commandem", taskID: "t-5",
                     title: "Sign in to App Store Connect on the build Mac",
                     missionID: "m-1", missionTitle: "Ship the iOS app", age: "4h",
                     anchor: "uuid:8b3e2e6a-1f30-4e79-8c76-2c4b8d2f1e33", chatSession: "claude@lane-3",
                     stepKind: .task, answeredAt: "2026-11-25T11:00:00Z",
                     answerExcerpt: "Signed in, the 2FA prompt is cleared."),
        ]
        func jump(_ step: YourStep) -> NeedsYouAnchor.Jump {
            switch step.taskID {
            case "t-3": return .excerptOnly(reason: NeedsYouAnchor.notLoadedReason)
            case "t-4": return .message(UUID())
            default: return .none
            }
        }
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("yoursteps-group-\(suffix)", into: dir, size: CGSize(width: 560, height: 900)) {
                MainActorView {
                    YourStepsGroup(steps: steps, controller: YourStepsController(runner: FakeYourStepRunner()),
                                   onGoToChat: { _ in }, onResolve: { _ in }, onBranch: { _ in },
                                   jumpFor: jump)
                        .padding(12)
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        let msgs = [
            CommandemChat.ChatMessage(role: "user", text: "Can you set up the release?"),
            CommandemChat.ChatMessage(role: "assistant",
                text: "I need you to create the App Store Connect record first. Should I wait for you?"),
            CommandemChat.ChatMessage(role: "assistant", text: "Meanwhile I will keep the build green."),
        ]
        let target = msgs[1].id
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("yoursteps-marker-\(suffix)", into: dir, size: CGSize(width: 560, height: 360)) {
                AppKitTranscriptView(messages: msgs, fontSizeName: "100", fontDesignName: "System",
                                     newMarker: nil, actions: noop, canRetry: false,
                                     windowBase: msgs.count, onShowAllHistory: {},
                                     needsYouMessage: target)
                    .frame(height: 340)
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }
}

/// Hops a MainActor-isolated view construction into a nonisolated builder.
private struct MainActorView<Content: View>: View {
    let make: () -> Content
    init(@ViewBuilder _ make: @escaping () -> Content) { self.make = make }
    var body: some View { make() }
}
#endif
