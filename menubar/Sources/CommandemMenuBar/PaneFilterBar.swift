import SwiftUI

/// In-memory filtering of the pane's already loaded content.
struct PaneFilterBar: View {
    let placeholder: String
    @Binding var query: String
    let request: Int
    let onClose: () -> Void
    @FocusState private var focused: Bool
    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
            TextField(placeholder, text: $query)
                .textFieldStyle(.plain).focused($focused)
                .accessibilityIdentifier("pane.find.query")
                .onExitCommand(perform: close)
            Button(action: close) { Image(systemName: "xmark") }
                .buttonStyle(.borderless).accessibilityLabel("Close filter and show all content")
                .help("Close filter (Escape)")
        }
        .padding(8)
        .onAppear { focused = true }
        .onChange(of: request) { focused = true }
    }
    private func close() { query = ""; focused = false; onClose() }
}
