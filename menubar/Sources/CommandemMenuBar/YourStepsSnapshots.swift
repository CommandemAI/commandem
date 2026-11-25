import AppKit
import SwiftUI

/// Fakes the owner-step verb so snapshots and tests never spawn a process.
struct FakeYourStepRunner: YourStepRunner {
    var succeed = true
    func done(project: String, taskID: String) async -> Bool { succeed }
    func snooze(project: String, taskID: String, hours: Int) async -> Bool { succeed }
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
            YourStep(id: "owner_step:Pathem:t-2", project: "Pathem", taskID: "t-2",
                     title: "Back up the Android upload keystore", missionTitle: "Play internal testing",
                     note: "Copy `~/keys/upload.jks` to the encrypted backup.", age: "5h"),
        ]
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("yoursteps-group-\(suffix)", into: dir, size: CGSize(width: 560, height: 470)) {
                MainActorView {
                    YourStepsGroup(steps: steps, controller: YourStepsController(runner: FakeYourStepRunner()),
                                   onGoToChat: { _ in })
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
