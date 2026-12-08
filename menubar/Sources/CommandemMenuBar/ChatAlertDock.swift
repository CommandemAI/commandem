import SwiftUI

/// The alert dock above the composer, isolated as its own leaf (same pattern
/// as ChatGateLeaf). Every live alert read happens in THIS body, so a limit
/// hold, error or model limit re-renders only the dock, never the pane.
/// Shows the first projected item and "+N more" for the rest.
struct ChatAlertDockLeaf<Content: View>: View {
    @Environment(\.renderContext) private var renderContext
    let chat: CommandemChat
    let agent: String
    @ViewBuilder let content: (ChatDockItem) -> Content

    /// Sources this dock carries; the top notice row carries none of them.
    static var carried: Set<ChatDockSource> {
        [.terminalHandoff, .planReady, .actionFailure, .signIn, .flaggedRefusal, .restoredUnsent, .interrupted, .peerNote, .limitResume, .quotaHold, .modelLimit, .capacity, .reconnect, .launchFailure, .lastError]
    }

    @MainActor static func input(chat: CommandemChat, agent: String, now: Date) -> ChatDockInput {
        var input = ChatDockInput()
        input.agent = agent
        if let pending = chat.limitResumeController?.pending {
            input.limitResume = ChatLimitDockPresentation.status(pending: pending, now: now)
        }
        if let hold = chat.quotaHold {
            let started = chat.startedAccount
            input.quotaHold = ChatLimitDockPresentation.status(
                hold: hold, heldCount: chat.heldCount,
                title: ChatUsageLimitPresentation.title(
                    provider: ChatAgentPrefs.label(started?.agent ?? agent), account: started?.account),
                resumeDetail: chat.limitResumeHoldDetail, now: now)
            input.switchAccount = chat.accountSwitchOffer()?.account
        }
        if let limit = chat.modelLimit {
            input.modelLimit = .init(title: limit.bannerTitle(agent: agent),
                                     actionTitle: limit.primaryActionTitle(agent: agent), detail: limit.detail)
        }
        input.planReady = chat.pendingPlan != nil
        input.actionFailure = chat.actionFailure
        if chat.flaggedTurn != nil { input.flaggedRefusal = "\(ChatAgentPrefs.label(agent)) declined this turn" }
        input.restoredUnsentCount = chat.restoredUnsent.count
        input.interrupted = chat.interruptedNotice
        input.peerNote = chat.pendingAnnounceNote != nil
        input.terminalHandoffSession = chat.terminalHandoffSession
        input.reconnectReason = chat.reconnectStatus?.reason
        input.lastError = chat.lastError
        input.errorClass = chat.lastErrorClass
        return input
    }

    var body: some View {
        let _ = RenderWatch.tick("ChatAlertDockLeaf", context: renderContext)
        let items = ChatDockProjection.items(Self.input(chat: chat, agent: agent, now: Date()))
            .filter { Self.carried.contains($0.source) }
        if let first = items.first {
            VStack(spacing: 0) {
                content(first)
                if items.count > 1 {
                    Text("+\(items.count - 1) more")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity, alignment: .trailing)
                        .padding(.horizontal, Space.sm)
                        .accessibilityLabel("\(items.count - 1) more alerts")
                }
            }
            .accessibilityIdentifier("chat-alert-dock")
        }
    }
}

/// A failed turn or launch in the dock: the actual text and one action, with
/// no extra click. A launch failure shows its plain cause and keeps the raw
/// diagnostic behind Details.
struct ChatDockErrorRow: View {
    let item: ChatDockItem
    let rawError: String?
    let onAction: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack(alignment: .top, spacing: Space.sm) {
                Image(systemName: item.source == .terminalHandoff ? "terminal"
                      : item.cls == .connection ? "bolt.horizontal.circle" : "exclamationmark.triangle")
                    .foregroundStyle(item.source == .terminalHandoff ? Color.secondary : Color.red)
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(item.title).font(.caption.weight(.semibold)).lineLimit(1)
                    if item.source == .lastError || item.source == .signIn {
                        Text(item.message).font(.caption).foregroundStyle(.red)
                            .lineLimit(4).textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .accessibilityLabel("Chat error: \(item.message)")
                    } else {
                        Text(item.message).font(.caption).foregroundStyle(.secondary)
                            .lineLimit(2).frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if let action = item.action {
                    Button(action.title) { onAction() }
                        .font(.caption).buttonStyle(.bordered)
                        .accessibilityIdentifier("chat.alert-dock.action")
                }
            }
            if item.source == .launchFailure, let rawError {
                DisclosureGroup("Details") {
                    Text(rawError).font(.caption.monospaced()).textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .font(.caption)
                .id(rawError)
            }
        }
        .padding(.horizontal, Space.sm).padding(.vertical, Space.xs)
        .background((item.source == .terminalHandoff ? Color.gray : Color.red).opacity(0.08))
        .overlay(alignment: .top) { Divider() }
        .accessibilityElement(children: .contain)
    }
}
