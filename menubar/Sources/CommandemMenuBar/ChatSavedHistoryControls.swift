import SwiftUI

/// Saved-reading chrome stays OUTSIDE the native measured scroll viewport.
/// No source discovery, owner reads, body polling or process work occurs here.
struct ChatSavedHistoryControls: View {
    let history: ChatHistoryPresentation
    let onLatest: () -> Void

    var body: some View {
        let controls = ChatHistoryTranscriptPolicy.controls(history.batch)
        ChatSavedHistoryHeader(state: .init(browsing: history.isBrowsing, available: history.isAvailable,
            older: controls.older, newer: controls.newer, retry: history.canRetryOlder, detail: detail),
            onOlder: { history.requestOlder() }, onNewer: { history.requestNewer() },
            onRetry: { history.retryOlder() }, onLatest: onLatest,
            onBrowse: { history.browseSavedHistory() })
    }

    private var detail: String? {
        if let failure = history.failure { return failure }
        guard let batch = history.batch else { return nil }
        if batch.restoreFailed { return "The saved reading position could not be preserved. Jump to latest." }
        if case .limited = batch.availability, history.canRetryOlder {
            let cause = batch.failure ?? "History could not keep this reading window."
            return cause + " Move within the document, then retry older history."
        }
        if let failure = batch.failure { return failure }
        if batch.loading { return "Loading older saved rows…" }
        switch batch.status {
        case .windowStepSelectionRefused:
            return "Clear the selection or Find result to open an earlier saved window."
        case .viewportRequired:
            return "The view changed before the page could be shown. Move within the saved document, then try again."
        case .publicationRefused:
            return "The view changed before saved rows could be shown. The fetched rows remain cached."
        case .selectorRefused:
            return "The current visible or protected rows need to stay in view. Move within the document to continue."
        case .storeRejected(.retentionLimit), .cacheLimit:
            return "History cannot move while these rows are protected. Move within the document or jump to latest."
        default: break
        }
        if batch.sourceLimited {
            if batch.availability == .end && !batch.hasCachedBefore {
                return "Start of available saved history. Some source records were omitted or limited."
            }
            return "The source limited or omitted some records. Older can continue when an advancing source cursor is available."
        }
        if batch.hasUnloadedAfter { return "A newer part of saved history is not loaded. Jump to latest to leave this window." }
        if batch.bodyPreviewLimited { return "Some saved source previews are truncated." }
        if batch.availability == .end && !batch.hasCachedBefore { return "Start of available saved history." }
        return nil
    }
}

/// Value-only reading chrome, shared by the mounted controller and snapshots.
struct ChatSavedHistoryHeaderState {
    let browsing: Bool
    var available = true
    var older = false
    var newer = false
    var retry = false
    var detail: String? = nil
    var title: String { browsing ? "Viewing saved messages" : "Saved messages" }
    var latestTitle: String { "Back to latest" }
    var collapsesDetails: Bool { true }
    /// Idle (not browsing, nothing to report): the header draws nothing.
    /// "Browse saved history" lives in the pane's overflow menu (ChatHeaderMenu).
    var hasVisibleContent: Bool { browsing || detail != nil }
}

struct ChatSavedHistoryHeader: View {
    let state: ChatSavedHistoryHeaderState
    var onOlder: () -> Void = {}
    var onNewer: () -> Void = {}
    var onRetry: () -> Void = {}
    var onLatest: () -> Void = {}
    var onBrowse: () -> Void = {}
    @State private var detailsExpanded = false

    var body: some View {
        if state.hasVisibleContent { content }
    }

    private var content: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: Space.sm) {
                Label(state.title, systemImage: "clock.arrow.circlepath")
                    .font(.caption.weight(.medium))
                if state.browsing {
                    Text("·").foregroundStyle(.secondary)
                    Button(state.latestTitle, action: onLatest).foregroundStyle(Color.accentColor)
                }
                Spacer(minLength: 0)
            }
            if state.detail != nil || (state.browsing && (state.older || state.newer || state.retry)) {
                DisclosureGroup("History details", isExpanded: $detailsExpanded) {
                    if state.browsing { navigation }
                    if let detail = state.detail {
                        Text(detail).font(.caption2).foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true).textSelection(.enabled)
                    }
                }
                .font(.caption2).foregroundStyle(.secondary)
                .onAppear { detailsExpanded = !state.collapsesDetails }
            }
        }
        .buttonStyle(.borderless).font(.caption)
        .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
        .frame(maxWidth: .infinity, alignment: .leading)
    }
    private var navigation: some View {
        HStack {
            Button("Older", action: onOlder).disabled(!state.available || !state.older)
            Button("Newer", action: onNewer).disabled(!state.available || !state.newer)
            if state.retry { Button("Retry", action: onRetry).disabled(!state.available) }
        }
    }
}
