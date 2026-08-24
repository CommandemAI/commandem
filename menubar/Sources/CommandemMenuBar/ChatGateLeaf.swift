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
    let chat: CommandemChat

    var body: some View {
        let _ = RenderWatch.tick("ChatGateLeaf")
        if let pc = chat.pendingConfirm {
            ConfirmCard(pc: pc,
                        // Power-user default (owner: "power users don't want to
                        // be prompted repeatedly for the same things"): a plain
                        // Allow also remembers the pattern for THIS SESSION, so
                        // the identical command auto-approves the rest of the
                        // session instead of prompting again. Session-scoped
                        // (resets next session), disclosed by the gate's "always
                        // allowing X for this session" note. A pattern-less card
                        // (a non-Bash tool) still allows once.
                        onAllow: {
                            if pc.pattern.isEmpty {
                                chat.decide(pc.id, allow: true)
                            } else {
                                chat.decide(pc.id, allow: true,
                                            scope: "session", pattern: pc.pattern)
                            }
                        },
                        onDeny: { chat.decide(pc.id, allow: false) },
                        onAlways: { scope in
                            chat.decide(pc.id, allow: true,
                                        scope: scope, pattern: pc.pattern)
                        })
        }
    }
}
