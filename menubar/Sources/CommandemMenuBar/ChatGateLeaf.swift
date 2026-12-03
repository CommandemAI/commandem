import SwiftUI

/// The per-tool approval gate, isolated as its own view.
///
/// `pendingConfirm` is the fastest-changing thing the chat pane displays:
/// during agent work every gated tool call sets it and clears it. Read
/// directly in `ChatPaneView`'s body, each of those transitions invalidated
/// the WHOLE pane -- transcript, composer, and every Picker and Menu inside
/// it, each of which does uncached AppKit label resolution.
///
/// Under `@Observable` a body read IS a subscription, so the pane had
/// subscribed itself to the single most volatile property it showed. As a
/// leaf, only this view re-renders when a gate opens or closes.
///
/// Same fix as `ComposerChatState` (ChatComposerClusters.swift) and the same
/// underlying rule: an Equatable view that reads tracked state in its body is
/// not bounded by its `==`. The reliable move is to stop reading it there.
struct ChatGateLeaf: View {
    @Environment(\.renderContext) private var renderContext
    let chat: CommandemChat

    var body: some View {
        let _ = RenderWatch.tick("ChatGateLeaf", context: renderContext)
        ForEach(chat.mentionTurns.keys.sorted(), id: \.self) { agent in
            if let child = chat.mentionTurns[agent] {
                VStack(alignment: .leading) {
                    Text("\(ChatAgentPrefs.label(agent)) · mentioned turn").font(.caption)
                    if let notice = child.notice {
                        Text(notice).font(.caption).foregroundStyle(.secondary)
                    }
                    ChatGateCard(chat: child)
                    Button("Stop \(ChatAgentPrefs.label(agent)) turn") {
                        child.mentionEvent?("eof")
                    }
                }
            }
        }
        ChatGateCard(chat: chat)
    }
}

private struct ChatGateCard: View {
    let chat: CommandemChat
    @State private var showPermissions = false

    var body: some View {
        if let pc = chat.pendingConfirm {
            if let request = pc.elicitation {
                MCPConfirmationCard(request: request, isSubmitting: chat.mcpSubmittingID == pc.id,
                                    approvalSource: pc.approvalSource, approvalReason: pc.approvalReason) { action, content in
                    chat.decideMCP(pc.id, action: action, content: content)
                }
                .id(pc.id)
                .disabled(chat.mcpSubmittingID == pc.id)
            } else {
            VStack(alignment: .trailing, spacing: 2) {
            ConfirmCard(pc: pc,
                        onAllow: { chat.decide(pc.id, allow: true) },
                        onDeny: { chat.decide(pc.id, allow: false) },
                        onAlways: { scope in
                            chat.decide(pc.id, allow: true,
                                        scope: scope, pattern: pc.pattern)
                        })
            Button("Manage permissions…") { showPermissions = true }.font(.caption2)
            }
            .sheet(isPresented: $showPermissions) {
                SharedPermissionsView(commandemPath: chat.permissionCommandemPath)
            }
            }
        }
    }
}
