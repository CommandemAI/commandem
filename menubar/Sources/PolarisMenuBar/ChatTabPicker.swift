import SwiftUI

// ChatTabPicker isolates the chat observation from ProjectDetailView.
// The segmented picker needs a "Chat •" label when chat is active,
// but observing chat at the detail level meant every 120Hz flush
// re-evaluated the entire detail view (NavigationSplitView layout
// cascade). This tiny view contains the observation blast radius.
struct ChatTabPicker: View {
    @ObservedObject var chat: PolarisChat
    @Binding var tab: ProjectDetailView.Tab

    var body: some View {
        Picker("Project tab", selection: $tab) {
            ForEach(ProjectDetailView.Tab.allCases, id: \.self) { t in
                Text(label(t)).tag(t)
            }
        }
        .pickerStyle(.segmented)
        .labelsHidden()
        .background {
            ForEach(Array(ProjectDetailView.Tab.allCases.prefix(9)
                .enumerated()), id: \.offset) { i, t in
                Button("") { tab = t }
                    .keyboardShortcut(
                        KeyEquivalent(Character("\(i + 1)")),
                        modifiers: .command)
                    .hidden()
            }
        }
    }

    private func label(_ t: ProjectDetailView.Tab) -> String {
        if t == .chat,
           chat.busy || !chat.streaming.isEmpty || !chat.thinking.isEmpty {
            return t.rawValue + " •"
        }
        return t.rawValue
    }
}
