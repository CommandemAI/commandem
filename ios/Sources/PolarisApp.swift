import SwiftUI

// PolarisApp is the iOS client for the Polaris command center: a phone-native
// view of "what needs me across every repo" over the Go core's HTTP API, with
// tap-to-dispatch (ack/snooze/open). Deliberately thin -- attention bucketing,
// summaries, and suggested actions are all computed Go-side and rendered here,
// the same contract the macOS shell has with `polaris stream`.
@main
struct PolarisApp: App {
    @StateObject private var api = PolarisAPI()

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(api)
                .preferredColorScheme(.dark)
        }
    }
}

struct RootView: View {
    @EnvironmentObject var api: PolarisAPI

    var body: some View {
        if api.configured {
            StatusView()
        } else {
            SetupView()
        }
    }
}
