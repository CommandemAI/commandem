import SwiftUI

struct MobileRecoveryInboxView: View {
    @EnvironmentObject var api: CommandemAPI
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @StateObject private var model = MobileRecoveryInboxModel()

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                if model.demo {
                    Label {
                        Text("Synthetic demo evidence (not a configured recovery action)")
                            .fixedSize(horizontal: false, vertical: true)
                    } icon: {
                        Image(systemName: "sparkles")
                    }
                    .font(.caption)
                    .accessibilityIdentifier("recovery.inbox.demo")
                }
                readOnlyDisclosure
                if model.state == .loading {
                    ProgressView("Loading recovery evidence…")
                        .accessibilityIdentifier("recovery.inbox.loading")
                }
                if let error = model.errorMessage {
                    Text(error)
                        .fixedSize(horizontal: false, vertical: true)
                        .foregroundStyle(.orange)
                        .accessibilityIdentifier("recovery.inbox.error")
                }
                Button("Retry load", systemImage: "arrow.clockwise") {
                    Task { await model.refresh(api) }
                }
                .disabled(model.state == .loading)
                .accessibilityIdentifier("recovery.inbox.refresh")
                if model.state == .empty {
                    Text("No retained retries or conflicts in this snapshot.")
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityIdentifier("recovery.inbox.empty")
                }
                if !model.document.isEmpty {
                    Text(model.document)
                        .font(.system(.footnote, design: .monospaced))
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .textSelection(.enabled)
                        .accessibilityIdentifier("recovery.inbox.document")
                        .padding(.vertical, 8)
                } else {
                    Spacer(minLength: 0)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding()
        }
        .accessibilityIdentifier(model.document.isEmpty ? "recovery.inbox.page" : "recovery.inbox.ready")
        .navigationTitle("Recovery inbox")
        .navigationBarTitleDisplayMode(.inline)
        .task(id: api.recoveryInboxContext) {
            model.reset()
            await model.refresh(api)
        }
        .onDisappear { model.reset() }
    }

    @ViewBuilder
    private var readOnlyDisclosure: some View {
        #if DEBUG
        if api.demo {
            disclosure.accessibilityValue(Text(String(describing: dynamicTypeSize)))
        } else {
            disclosure
        }
        #else
        disclosure
        #endif
    }

    private var disclosure: some View {
        Text("Read-only evidence for the selected Mac. Retry load never retries sync or resolves conflicts.")
            .font(.caption)
            .fixedSize(horizontal: false, vertical: true)
            .foregroundStyle(.secondary)
            .accessibilityIdentifier("recovery.inbox.read-only")
    }
}
