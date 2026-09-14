import SwiftUI

// CommandemApp is the iOS client for the Commandem command center: a phone-native
// view of "what needs me across every repo" over the Go core's HTTP API, with
// tap-to-dispatch (ack/snooze/open). Deliberately thin -- attention bucketing,
// summaries, and suggested actions are all computed Go-side and rendered here,
// the same contract the macOS shell has with `commandem stream`.
@main
struct CommandemApp: App {
    @StateObject private var api = CommandemAPI()

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(api)
                .preferredColorScheme(.dark)
        }
    }
}

struct RootView: View {
    @EnvironmentObject var api: CommandemAPI

    var body: some View {
        if api.configured {
            TabView {
                StatusView()
                    .tabItem { Label("Status", systemImage: "list.bullet.rectangle") }
                ChatView()
                    .tabItem { Label("Chat", systemImage: "bubble.left.and.bubble.right") }
            }
        } else {
            SetupView()
        }
    }
}
