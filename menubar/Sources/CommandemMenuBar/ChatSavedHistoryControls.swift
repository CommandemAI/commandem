import SwiftUI

/// Saved-reading chrome stays OUTSIDE the native measured scroll viewport.
/// No source discovery, owner reads, body polling or process work occurs here.
struct ChatSavedHistoryControls: View {
    let history: ChatHistoryPresentation
    let onLatest: () -> Void

    var body: some View {
        let batch = history.batch
        let controls = ChatHistoryTranscriptPolicy.controls(batch)
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: Space.sm) {
                Label(history.isBrowsing ? "Reading saved history" : "Saved history",
                      systemImage: "clock.arrow.circlepath")
                    .font(.caption.weight(.medium))
                Spacer(minLength: 0)
                if history.isBrowsing {
                    Button("Older") { history.requestOlder() }.disabled(!history.isAvailable || !controls.older)
                    Button("Newer") { history.requestNewer() }.disabled(!history.isAvailable || !controls.newer)
                    if history.canRetryOlder { Button("Retry") { history.retryOlder() }.disabled(!history.isAvailable) }
                    Button("Latest", action: onLatest)
                } else {
                    Button("Browse saved history") { history.browseSavedHistory() }
                        .disabled(!history.isAvailable)
                }
            }
            .buttonStyle(.borderless)
            .font(.caption)
            if let detail = detail {
                Text(detail)
                    .font(.caption2)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }
        }
        .padding(.horizontal, Space.md)
        .padding(.vertical, Space.xs)
        .frame(maxWidth: .infinity, alignment: .leading)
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
