import AppKit
import SwiftUI
import UniformTypeIdentifiers

// ChatPaneView: the transcript half -- message bubbles, tool rows, the
// streaming bubble, per-message actions (copy / reply / edit-rewind menu),
// find-in-chat, and conversation export. Split verbatim from
// PolarisChatPane.swift; pure code motion.
extension ChatPaneView {
    // lastUserText is the most recent user turn's text, for Retry.
    private func lastUserText() -> String? {
        chat.messages.last(where: { $0.role == "user" })?.text
    }

    // lastUserExchange is the last user turn's (1-based user index, text), for
    // Regenerate -- rewind to before it, then resend, so the prior answer is
    // replaced in a branched session rather than a new turn appended.
    func lastUserExchange() -> (index: Int, text: String)? {
        var n = 0
        var result: (index: Int, text: String)?
        for m in chat.messages where m.role == "user" {
            n += 1
            result = (index: n, text: m.text)
        }
        return result
    }

    // exportConversation renders the transcript to Markdown and writes it via
    // a save panel. Pure client-side; skips empty/whitespace-only bubbles.
    func exportConversation() {
        let body = chat.messages.compactMap { m -> String? in
            let t = m.text.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !t.isEmpty else { return nil }
            let who: String
            switch m.role {
            case "user": who = "You"
            case "system": who = "System"
            default: who = "Claude"
            }
            return "**\(who):**\n\n\(t)"
        }.joined(separator: "\n\n---\n\n")
        let md = "# \(project): conversation\n\n\(body)\n"
        let panel = NSSavePanel()
        panel.nameFieldStringValue = "\(project)-chat.md"
        if let mdType = UTType(filenameExtension: "md") { panel.allowedContentTypes = [mdType] }
        guard panel.runModal() == .OK, let url = panel.url else { return }
        do {
            try md.write(to: url, atomically: true, encoding: .utf8)
            model.flash("Exported conversation")
        } catch {
            model.flash("Export failed: \(error.localizedDescription)")
        }
    }

    // findMatches are the message ids containing the (lowercased) query.
    // Searches the FULL transcript (chat.messages), not just the painted
    // window -- a match in clamped-away history is still findable (findStep
    // expands the history so it can scroll into view).
    private var findMatches: [UUID] {
        let q = findQuery.trimmingCharacters(in: .whitespaces).lowercased()
        guard !q.isEmpty else { return [] }
        return chat.messages.filter { $0.text.lowercased().contains(q) }.map { $0.id }
    }

    private func findStep(_ delta: Int) {
        let m = findMatches
        guard !m.isEmpty else { return }
        findIndex = ((findIndex + delta) % m.count + m.count) % m.count
        let target = m[findIndex]
        // If the match sits in the clamped-away historical prefix, expand the
        // history so the scroll target actually exists in the rendered list.
        if !displayedMessages.contains(where: { $0.id == target }) {
            showAllHistory = true
        }
        findScrollTarget = target
    }

    // findBar is the in-conversation search strip (toggled by the header
    // magnifier). Match navigation re-centers the current hit.
    var findBar: some View {
        let matches = findMatches
        return HStack(spacing: Space.sm) {
            Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
            TextField("Find in conversation", text: $findQuery)
                .textFieldStyle(.plain)
                .onChange(of: findQuery) { _ in
                    findIndex = 0
                    findScrollTarget = matches.first
                }
                .onSubmit { findStep(1) }
            if !findQuery.isEmpty {
                Text(matches.isEmpty ? "no matches" : "\(findIndex + 1)/\(matches.count)")
                    .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
            }
            Button { findStep(-1) } label: { Image(systemName: "chevron.up") }
                .disabled(matches.isEmpty)
                .help("Previous match")
            Button { findStep(1) } label: { Image(systemName: "chevron.down") }
                .disabled(matches.isEmpty)
                .help("Next match")
            Button { showFind = false; findQuery = "" } label: { Image(systemName: "xmark") }
                .help("Close find")
        }
        .buttonStyle(.borderless)
        .padding(.horizontal, 10).padding(.vertical, 6)
        .background(.bar)
    }

    // userIndex returns the 1-based position of `message` among the user
    // messages in the full conversation (the order the session's user records
    // are in), or nil if it isn't a user message. This is the index the
    // rewind engine truncates BEFORE.
    func userIndex(of message: PolarisChat.ChatMessage) -> Int? {
        guard message.role == "user" else { return nil }
        var n = 0
        for m in chat.messages {
            if m.role == "user" { n += 1 }
            if m.id == message.id { return n }
        }
        return nil
    }

    // A resolved tool call: a compact header (name + input preview +
    // status) that expands to the result. Collapsed by default so a
    // huge tool output never floods the pane (the Go side already
    // caps the body; "expand" reveals up to that cap).
    @ViewBuilder
    func toolRow(_ m: PolarisChat.ChatMessage) -> some View {
        let expanded = expandedTools.contains(m.id)
        let hasResult = m.toolResult != nil
        VStack(alignment: .leading, spacing: Space.xs) {
            Button {
                if expanded { expandedTools.remove(m.id) }
                else { expandedTools.insert(m.id) }
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: "gearshape.2")
                        .font(.caption).foregroundStyle(.secondary)
                    Text(m.toolName)
                        .font(ChatAppearancePrefs.chromeFont(12, weight: .semibold))
                    if !m.toolInput.isEmpty {
                        Text(m.toolInput)
                            .font(ChatAppearancePrefs.chromeFont(11, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .lineLimit(1).truncationMode(.middle)
                    }
                    Spacer()
                    if hasResult {
                        Image(systemName: m.toolError
                              ? "xmark.circle.fill" : "checkmark.circle")
                            .foregroundStyle(m.toolError ? .red : .green)
                            .font(.caption)
                            .accessibilityLabel(m.toolError ? "Tool failed" : "Tool succeeded")
                    } else {
                        ProgressView().controlSize(.mini)
                            .accessibilityLabel("Tool running")
                    }
                    Image(systemName: expanded ? "chevron.down" : "chevron.right")
                        .font(.caption2).foregroundStyle(.secondary)
                        .accessibilityHidden(true)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Tool: \(m.toolName), \(hasResult ? (m.toolError ? "failed" : "succeeded") : "running")")
            .accessibilityHint(expanded ? "Collapse to hide output" : "Expand to show output")
            if expanded, let r = m.toolResult {
                ScrollView {
                    Text(r.isEmpty ? "(no output)" : r)
                        .font(ChatAppearancePrefs.chromeFont(11, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(maxHeight: 220)
                .padding(Space.sm)
                .background(Color.secondary.opacity(0.08),
                            in: RoundedRectangle(cornerRadius: Radius.sm))
            }
        }
        .padding(Space.sm)
        .background(
            (m.toolError ? Color.red.opacity(0.06)
                : Color.secondary.opacity(0.05)),
            in: RoundedRectangle(cornerRadius: Radius.md))
        .opacity(m.historical ? 0.85 : 1)
    }

    // Short time for same-day messages, abbreviated date+time for
    // older (resumed transcripts span days).
    private func chatTimestamp(_ d: Date) -> String {
        Calendar.current.isDateInToday(d)
            ? d.formatted(date: .omitted, time: .shortened)
            : d.formatted(date: .abbreviated, time: .shortened)
    }

    // Apple-Messages-style bubbles: the user is a solid accent bubble
    // hard-right; claude a gray bubble hard-left; alignment + color
    // (not a label) carries "who said it". A small timestamp sits
    // under each, aligned to its side. timestamp == nil for the
    // in-progress streaming bubble (no time until it lands).
    func bubble(role: String, text: String, historical: Bool,
                        timestamp: Date?, queued: Bool,
                        message: PolarisChat.ChatMessage? = nil) -> some View {
        let isUser = role == "user"
        let isSystem = role == "system"
        // Prefs-driven look: solid blue by default; font design/size
        // apply to prose (MarkdownText inherits the ambient font; code
        // blocks stay monospaced by their own design, which is correct).
        let chatFont = Font.system(size: ChatAppearancePrefs.size(fontSizeName),
                                   design: ChatAppearancePrefs.design(fontDesignName))
        let sentColor = ChatAppearancePrefs.color(bubbleColorName)
        return HStack {
            if isUser { Spacer(minLength: 48) }
            VStack(alignment: isUser ? .trailing : .leading, spacing: 2) {
                Group {
                    if isSystem {
                        Text(text)
                            .textSelection(.enabled)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .padding(6)
                    } else if isUser {
                        MarkdownText(text: text, scale: ChatAppearancePrefs.chromeScale)
                            .font(chatFont)
                            .foregroundStyle(.white)
                            .padding(.horizontal, Space.md)
                            .padding(.vertical, Space.sm)
                            .background(sentColor,
                                        in: RoundedRectangle(cornerRadius: 16))
                    } else {
                        MarkdownText(text: text, scale: ChatAppearancePrefs.chromeScale)
                            .font(chatFont)
                            .padding(.horizontal, Space.md)
                            .padding(.vertical, Space.sm)
                            .background(Color.gray.opacity(0.22),
                                        in: RoundedRectangle(cornerRadius: 16))
                    }
                }
                .contextMenu {
                    messageMenuItems(role: role, text: text, message: message)
                }
                messageFooter(role: role, text: text, message: message,
                              timestamp: timestamp, queued: queued)
            }
            // Dim replayed history (context, not the live thread) and
            // queued turns (held by the proxy, not sent yet) so both
            // read as "not the active conversation".
            .opacity(historical || queued ? 0.55 : 1)
            .accessibilityElement(children: .combine)
            .accessibilityLabel("\(isUser ? "You" : (isSystem ? "System" : "Claude")): \(text)")
            .accessibilityHint(historical ? "Earlier message from history" : (queued ? "Queued, not yet sent" : ""))
            if !isUser { Spacer(minLength: 48) }
        }
    }

    // messageMenuItems is the shared action set for a message, used by BOTH the
    // right-click context menu and the hover-revealed ellipsis button (so the
    // menu is discoverable without a right-click). Actions are gated by role,
    // identical to the prior inline context menu.
    @ViewBuilder
    private func messageMenuItems(role: String, text: String,
                                  message: PolarisChat.ChatMessage?) -> some View {
        let isUser = role == "user"
        let isSystem = role == "system"
        Button("Copy") { copyMessage(text) }
        if !isSystem {
            Button("Reply") { replyTo(text) }
        }
        if isUser {
            // True edit + rewind: load the text to edit, mark this message as the
            // rewind point; the next send branches the session to before here and
            // re-sends the edit.
            if let m = message, let n = userIndex(of: m), !chat.busy {
                Button("Edit & rewind to here") {
                    draft = text
                    rewindBeforeIndex = n
                    model.flash("Editing message \(n); send to rewind the conversation to here")
                }
            }
            Button("Copy to composer") { draft = text }
            Button("Resend") { chat.send(text) }
        } else if !isSystem {
            Button("Retry") {
                if let last = lastUserText() { chat.send(last) }
            }
            // Regenerate: rewind to before the last user turn and resend it, so
            // this answer is replaced (in a branched session) rather than a fresh
            // turn appended. Reuses the edit/rewind engine.
            if !chat.busy, let ex = lastUserExchange() {
                Button("Regenerate") {
                    editAndRewind(text: ex.text, beforeUserIndex: ex.index)
                }
            }
        }
    }

    // copyMessage puts a message's full text on the clipboard (the one-click
    // "grab the agent's output" path) and confirms it.
    private func copyMessage(_ text: String) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
        model.flash("Copied to clipboard")
    }

    // replyTo quotes a message (capped) into the composer as a markdown
    // blockquote so you can respond to a specific earlier message; your reply
    // goes below the quote, and sent inline the quote gives claude the context.
    private func replyTo(_ text: String) {
        let snippet = text.count > 400 ? String(text.prefix(400)) + "…" : text
        let quoted = snippet
            .split(separator: "\n", omittingEmptySubsequences: false)
            .map { "> \($0)" }
            .joined(separator: "\n")
        draft = draft.isEmpty ? quoted + "\n\n" : quoted + "\n\n" + draft
        model.flash("Quoted; type your reply below the quote")
    }

    // actionBarButton is one visible icon action in the message action bar.
    private func actionBarButton(_ label: String, _ icon: String,
                                 _ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: icon).font(.caption)
        }
        .buttonStyle(.plain)
        .foregroundStyle(.secondary)
        .help(label)
    }

    // messageFooter is the row under a bubble: an ALWAYS-VISIBLE action bar
    // (Claude-chat style -- Copy / Reply / a primary action as distinct icon
    // buttons, plus an overflow menu) and the timestamp. Deliberately NOT
    // hover-gated: a shared hovered-message @State forced every row in the
    // message ForEach to re-evaluate on each hover, and an implicit
    // .animation(value:) on that, inside a recycling LazyVStack, self-
    // perpetuated into a 100%-CPU render storm when scrolling chat history with
    // several chats live. A fixed low opacity keeps the bar quiet-but-visible
    // with ZERO per-hover invalidation.
    @ViewBuilder
    private func messageFooter(role: String, text: String,
                               message: PolarisChat.ChatMessage?,
                               timestamp: Date?, queued: Bool) -> some View {
        let isSystem = role == "system"
        let isUser = role == "user"
        HStack(spacing: 6) {
            if !isSystem {
                HStack(spacing: Space.sm) {
                    actionBarButton("Copy", "doc.on.doc") { copyMessage(text) }
                    actionBarButton("Reply", "arrowshape.turn.up.left") { replyTo(text) }
                    if isUser {
                        if let m = message, let n = userIndex(of: m), !chat.busy {
                            actionBarButton("Edit & rewind to here", "pencil") {
                                draft = text
                                rewindBeforeIndex = n
                                model.flash("Editing message \(n); send to rewind the conversation to here")
                            }
                        }
                    } else {
                        actionBarButton("Retry", "arrow.clockwise") {
                            if let last = lastUserText() { chat.send(last) }
                        }
                    }
                    Menu {
                        messageMenuItems(role: role, text: text, message: message)
                    } label: {
                        Image(systemName: "ellipsis").font(.caption).foregroundStyle(.secondary)
                    }
                    .menuStyle(.borderlessButton).menuIndicator(.hidden).fixedSize()
                    .help("More actions")
                }
                .opacity(0.5)
            }
            if queued {
                Label("queued", systemImage: "clock")
                    .font(.caption2).foregroundStyle(.secondary)
            } else if let timestamp, !isSystem {
                Text(chatTimestamp(timestamp))
                    .font(.caption2).foregroundStyle(.secondary)
            }
        }
        .padding(.horizontal, Space.xs)
    }

    /// Lightweight streaming bubble: plain Text (no markdown parse) while
    /// tokens are arriving at 120Hz. The full MarkdownText render happens
    /// once when the message is committed to chat.messages. This avoids
    /// re-parsing an ever-growing AttributedString on every frame.
    func streamingBubble(text: String) -> some View {
        let chatFont = Font.system(size: ChatAppearancePrefs.size(fontSizeName),
                                   design: ChatAppearancePrefs.design(fontDesignName))
        return HStack {
            Text(text)
                .font(chatFont)
                .textSelection(.enabled)
                .padding(.horizontal, Space.md)
                .padding(.vertical, Space.sm)
                .background(Color.gray.opacity(0.22),
                            in: RoundedRectangle(cornerRadius: 16))
            Spacer(minLength: 48)
        }
    }
}
