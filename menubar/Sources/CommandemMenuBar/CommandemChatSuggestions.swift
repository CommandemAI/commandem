import CryptoKit
import SwiftUI

private struct SuggestionEvidenceBatch: Equatable {
    var impressionID: String
    var family: String
    var generationPath: String
    var source: String
    var scorer: String
    var scorerVersion: String
    var cacheState: String
    var candidateCount: Int
    var elapsedMS: Int64
    var costKnown: Bool

    static func request(generate: Bool, cacheState: String = "miss") -> Self {
        SuggestionEvidenceBatch(
            impressionID: UUID().uuidString.lowercased(),
            family: generate ? "generated_prompt" : "starter",
            generationPath: generate ? "generated_model" : "history_retrieval",
            source: generate ? "recent_context" : "conversation_inventory",
            scorer: generate ? "provider_model" : "suggest_retrieve",
            scorerVersion: "v1", cacheState: cacheState,
            candidateCount: 0, elapsedMS: 0, costKnown: !generate)
    }
}

private enum ChatSuggestionEvidence {
    static func record(batch: SuggestionEvidenceBatch, stage: String,
                       project: String, provider: String, account: String,
                       model: String, privacyMode: PrivacyMode,
                       suggestionID: String? = nil, sourceSession: String? = nil,
                       evidenceID: String? = nil, rank: Int? = nil,
                       outcome: String? = nil, failureClass: String? = nil) {
        guard !project.isEmpty else { return }
        let row = InteractionEventRecord(
            eventID: batch.impressionID, family: "suggestion", stage: stage,
            outcome: outcome, failureClass: failureClass,
            elapsedMS: batch.elapsedMS, projectID: projectToken(project),
            sessionID: sourceSession, provider: provider.isEmpty ? nil : provider,
            accountID: account.isEmpty ? nil : account,
            model: model.isEmpty ? nil : model, surface: "chat",
            source: batch.source, suggestionID: suggestionID,
            impressionID: batch.impressionID, evidenceID: evidenceID,
            privacyMode: privacyMode.rawValue, suggestionFamily: batch.family,
            generationPath: batch.generationPath, cacheState: batch.cacheState,
            scorer: batch.scorer, scorerVersion: batch.scorerVersion,
            rank: rank, candidateCount: batch.candidateCount,
            costMicros: batch.costKnown ? 0 : nil,
            tokensKnown: false, costKnown: batch.costKnown)
        InteractionEventJournal.append(row, incognito: privacyMode.usesEphemeralRetention)
    }

    private static func projectToken(_ project: String) -> String? {
        guard !project.isEmpty else { return nil }
        if project.utf8.count <= 256,
           project.rangeOfCharacter(from: .whitespacesAndNewlines) == nil {
            return project
        }
        let digest = SHA256.hash(data: Data(project.utf8))
        return "project-" + digest.prefix(12).map { String(format: "%02x", $0) }.joined()
    }
}

// ChatSuggestionBar renders tap-to-insert "next message" chips above the chat
// composer. It is pure transport + presentation: the Go core owns the logic
// (`commandem suggest <project> [query] --json`), which derives suggestions from
// the project's provider-neutral conversation inventory.
//
// DRAFT-AWARE: an empty composer shows starter prompts (relevant/frequent/
// recent); as you type, the current draft becomes the retrieval query (debounced)
// so the chips adapt to what you're writing -- a history autocomplete. A long
// draft (you're mid-compose) hides the bar. Tapping a chip loads its full text
// into the draft. The ✨ button synthesizes fresh ones with a (cost-first, on-
// device-preferred) model.
//
// Deliberately dumb, like every menubar surface: no ranking, no session
// parsing, no model choice Swift-side.
struct ChatSuggestion: Decodable, Identifiable, Hashable {
    let text: String
    let source: String        // "history" | "generated"
    let reason: String?
    let provider: String?
    let profile: String?
    let sessionId: String?
    let metricID = UUID().uuidString.lowercased()

    private enum CodingKeys: String, CodingKey {
        case text, source, reason, provider, profile
        case sessionId = "session_id"
    }

    var id: String { metricID }
    var isGenerated: Bool { source == "generated" }
}

struct ChatSuggestionBar: View {
    let project: String
    let commandemPath: String?
    var provider: String = ""
    var account: String = ""
    var model: String = ""
    var privacyMode: PrivacyMode = .standard
    // The current composer text: a short draft becomes the query; a long one
    // (> queryMaxLen) means the user is composing, so the bar steps aside.
    let draft: String
    // False during rewind/confirm etc. -> the bar hides (suggestions would be
    // noise there).
    let active: Bool
    let onPick: (String) -> Void
    // Surface a transient message (the explicit ✨ generate can fail; don't fail
    // silently on a user action).
    var onNotice: (String) -> Void = { _ in }

    // Opt out entirely (Settings > Chat). Off = the bar never shows and NO
    // `commandem suggest` subprocess ever runs.
    @AppStorage("commandem.chatSuggestions") private var suggestionsEnabled = true
    @State private var suggestions: [ChatSuggestion] = []
    @State private var generating = false
    @State private var debounce: Task<Void, Never>?
    @State private var loadedQuery = "\u{0}"   // sentinel: nothing loaded yet
    @State private var evidenceBatch = SuggestionEvidenceBatch.request(generate: false)
    // Monotonic token: a load discards its result if a newer load started while
    // it awaited the subprocess (project switch / fresher keystroke). @State is
    // shared backing store, so an in-flight load sees the current value.
    @State private var loadSeq = 0

    // Session cache of the empty-composer STARTER chips per project. The
    // retrieval that produces them (`commandem suggest <project> --json`)
    // measured ~1.3s AND fired on EVERY send (the composer clearing reloads the
    // starters) -- a direct submit-lag contributor for chips that barely change
    // between messages. Cache them briefly; a just-sent prompt showing up in
    // "recent" a beat late is invisible, a 1.3s subprocess per send is not.
    // Static so it survives the view being torn down + rebuilt on project switch.
    nonisolated(unsafe) private static var starterCache: [String: (chips: [ChatSuggestion], at: Date)] = [:]
    private static let starterTTL: TimeInterval = 180

    private static let queryMaxLen = 80
    // 1.1s: draft-aware suggestions reload only on a REAL "stopped to think"
    // pause, never between words. Each reload shells a `commandem suggest`
    // subprocess whose result handling contends with keystroke handling on the
    // main thread -- firing it on inter-word pauses was a measured typing
    // stutter. The suggestions are an ambient nicety; a beat of latency is
    // invisible, a mid-typing stutter is not.
    private static let debounceNanos: UInt64 = 1_100_000_000

    private var query: String { draft.trimmingCharacters(in: .whitespacesAndNewlines) }
    // Show ONLY when the composer is empty ("what should I ask next"). While you
    // type you know what you're writing -- draft-aware chips were low-value AND
    // the reload subprocess contended with keystroke handling (a measured typing
    // stutter). Empty-only means ZERO suggestion work happens during typing.
    private var shouldShow: Bool { suggestionsEnabled && active && query.isEmpty }

    var body: some View {
        Group {
            if shouldShow && (!suggestions.isEmpty || generating) {
                content
            }
        }
        // Keyed on path too: on a cold start commandemPath resolves AFTER first
        // appearance, and the initial load would otherwise fail silently and the
        // starter chips would never appear.
        .task(id: "\(project)\u{1}\(commandemPath ?? "")") {
            // Respect the off switch: without this guard the starter retrieval
            // (~1.1s `suggest --json`) fired on every project switch / composer
            // appearance EVEN WITH suggestions disabled -- contradicting the
            // "NO subprocess ever runs" contract above.
            guard suggestionsEnabled else { return }
            // Debounce the switch. SwiftUI cancels this .task the instant the
            // project id changes, so sleeping BEFORE the spawn means a rapid
            // switch-through never reaches `suggest --json` -- only the settled
            // selection pays for it. Under multi-agent CPU load that spawn
            // balloons from ~1s to ~2.4s, so a burst of switches used to pile up
            // that many slow forks; now at most one runs.
            try? await Task.sleep(nanoseconds: 450_000_000)
            if Task.isCancelled { return }
            loadedQuery = "\u{0}"
            await load(query: "", generate: false)
        }
        // Reload the starter chips only when the composer RETURNS to empty (e.g.
        // after a send) -- a cheap transition, not a per-keystroke subprocess.
        .onChange(of: query.isEmpty) { _, isEmpty in
            if isEmpty { scheduleReload() } else { debounce?.cancel() }
        }
    }

    // scheduleReload loads the empty-composer starter chips on a short settle
    // (the composer just cleared). No draft is involved, so no typing contention.
    private func scheduleReload() {
        debounce?.cancel()
        guard shouldShow else { return }
        debounce = Task {
            try? await Task.sleep(nanoseconds: Self.debounceNanos)
            if Task.isCancelled { return }
            await load(query: "", generate: false)
        }
    }

    private var content: some View {
        HStack(spacing: 6) {
            Image(systemName: "sparkles")
                .font(.caption2)
                .foregroundStyle(.secondary)
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(spacing: 6) {
                    ForEach(Array(suggestions.enumerated()), id: \.element.id) { index, s in
                        Button {
                            recordEvidence(stage: "inserted", suggestion: s, rank: index + 1)
                            recordAccept(s.text)
                            onPick(s.text)
                        } label: { chip(s) }
                            .buttonStyle(.plain)
                            .help(chipHelp(s))
                            .task(id: evidenceBatch.impressionID + "\u{0}" + s.metricID) {
                                try? await Task.sleep(nanoseconds: 400_000_000)
                                guard !Task.isCancelled else { return }
                                recordEvidence(stage: "impressed", suggestion: s, rank: index + 1)
                            }
                    }
                }
                .padding(.vertical, 1)
            }
            Button { Task { await load(query: query, generate: true) } } label: {
                if generating {
                    ProgressView().controlSize(.small)
                } else {
                    Image(systemName: "wand.and.stars")
                }
            }
            .buttonStyle(.borderless)
            .disabled(generating)
            .help("Suggest fresh messages from recent context (uses a local model if configured)")
        }
        .padding(.horizontal, Space.md)
        .padding(.bottom, 3)
    }

    private func chip(_ s: ChatSuggestion) -> some View {
        Text(s.text)
            .font(.caption)
            .lineLimit(1)
            .truncationMode(.tail)
            .frame(maxWidth: 260, alignment: .leading)
            .padding(.horizontal, 10)
            .padding(.vertical, 5)
            .background(
                Capsule().fill(Color.secondary.opacity(s.isGenerated ? 0.16 : 0.08))
            )
            .overlay(
                Capsule().strokeBorder(
                    (s.isGenerated ? StatusPalette.info : Color.secondary).opacity(0.25))
            )
            .foregroundStyle(.primary)
    }

    // recordAccept logs (fire-and-forget) that the user tapped this chip, so the
    // Go core re-ranks future retrieval toward what they actually pick. Local +
    // free; a failure is silent (this is a nicety, never blocks the tap).
    private func recordAccept(_ text: String) {
        guard let path = commandemPath else { return }
        let proj = project
        Task { _ = await CommandemExec.capture(commandemPath: path, ["suggest", proj, "--accept", text]) }
    }

    private func recordEvidence(stage: String, suggestion: ChatSuggestion, rank: Int) {
        ChatSuggestionEvidence.record(
            batch: evidenceBatch, stage: stage, project: project,
            provider: suggestion.provider ?? provider,
            account: suggestion.profile ?? account, model: model,
            privacyMode: privacyMode, suggestionID: suggestion.metricID,
            sourceSession: suggestion.sessionId, evidenceID: suggestion.sessionId,
            rank: rank)
    }

    private func chipHelp(_ s: ChatSuggestion) -> String {
        if let r = s.reason, !r.isEmpty {
            return s.isGenerated ? "AI-suggested: \(s.text)" : "\(r): \(s.text)"
        }
        if let provider = s.provider, !provider.isEmpty {
            let owner: String
            if let profile = s.profile, !profile.isEmpty {
                owner = "\(provider)@\(profile)"
            } else {
                owner = provider
            }
            return "From \(owner): \(s.text)"
        }
        return s.text
    }

    private func load(query q: String, generate: Bool) async {
        // Skip a redundant retrieval reload when the query is unchanged and we
        // already have chips (generate always runs -- it's an explicit tap).
        if !generate && q == loadedQuery && !suggestions.isEmpty { return }
        // Starter chips (empty query, retrieval): serve from the per-project
        // cache when fresh, so a SEND doesn't trigger a ~1.3s retrieval for
        // near-static chips.
        let started = Date()
        var nextBatch = SuggestionEvidenceBatch.request(generate: generate)
        ChatSuggestionEvidence.record(
            batch: nextBatch, stage: "eligible", project: project,
            provider: provider, account: account, model: model,
            privacyMode: privacyMode)
        if !generate && q.isEmpty,
           let c = Self.starterCache[project],
           Date().timeIntervalSince(c.at) < Self.starterTTL {
            nextBatch.cacheState = "hit"
            nextBatch.candidateCount = c.chips.count
            nextBatch.elapsedMS = max(0, Int64(Date().timeIntervalSince(started) * 1000))
            evidenceBatch = nextBatch
            ChatSuggestionEvidence.record(
                batch: nextBatch, stage: "generated", project: project,
                provider: provider, account: account, model: model,
                privacyMode: privacyMode, outcome: "success")
            suggestions = c.chips
            loadedQuery = ""
            return
        }
        loadSeq += 1
        let seq = loadSeq
        if generate { generating = true }
        defer { if generate { generating = false } }
        var args = ["suggest", project, "--json", "-n", "6"]
        if generate { args.append("--generate") }
        // Pass the draft as the query after `--` so a draft starting with '-'
        // can't be misparsed as a flag.
        if !q.isEmpty { args.append(contentsOf: ["--", q]) }
        let r = await CommandemExec.capture(commandemPath: commandemPath, args)
        // A newer load started while we awaited -> this result is stale; drop it
        // so it can't overwrite fresher chips.
        guard seq == loadSeq else { return }
        nextBatch.elapsedMS = max(0, Int64(Date().timeIntervalSince(started) * 1000))
        guard r.ok else {
            ChatSuggestionEvidence.record(
                batch: nextBatch, stage: "generated", project: project,
                provider: provider, account: account, model: model,
                privacyMode: privacyMode, outcome: "failed", failureClass: "subprocess")
            if generate { onNotice("Couldn't generate suggestions (is a model available?)") }
            return
        }
        guard let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(SuggestEnvelope.self, from: data) else {
            ChatSuggestionEvidence.record(
                batch: nextBatch, stage: "generated", project: project,
                provider: provider, account: account, model: model,
                privacyMode: privacyMode, outcome: "failed", failureClass: "decode")
            // Retrieval failing silently is fine (keep current chips); an
            // explicit ✨ generate should tell the user something went wrong.
            if generate { onNotice("Couldn't generate suggestions (is a model available?)") }
            return
        }
        nextBatch.candidateCount = env.suggestions.count
        evidenceBatch = nextBatch
        ChatSuggestionEvidence.record(
            batch: nextBatch, stage: "generated", project: project,
            provider: provider, account: account, model: model,
            privacyMode: privacyMode, outcome: "success")
        suggestions = env.suggestions
        if !generate {
            loadedQuery = q
            // Cache the starter (empty-query) result so the next send reuses it.
            if q.isEmpty { Self.starterCache[project] = (env.suggestions, Date()) }
        }
    }

    private struct SuggestEnvelope: Decodable { let suggestions: [ChatSuggestion] }
}

// ChatReplyBar renders tap-to-insert SMART-REPLY chips: short responses to the
// agent's LAST message, like a messaging app's suggested replies. It's the
// REACTIVE sibling of ChatSuggestionBar (which proposes what to ask NEXT). The
// strings are generated Go-side by a free on-device model (`commandem suggest
// --reply`) and pushed here via CommandemChat.smartReplies -- this view is pure
// presentation: it renders the strings and reports a tap. Distinct accent
// styling + a reply glyph mark it apart from the history/starter chips.
// ChatReply is one smart-reply chip. `insert`, when present, marks a DRAFT
// STARTER: tapping loads `insert` into the composer (ready to finish) instead
// of the shown `text` -- e.g. a "Yes, but ..." chip displays the ellipsis but
// seeds the composer with "Yes, but ". Mirrors suggest.Suggestion's text/insert
// on the Go `--reply` JSON; an absent `insert` is a normal load-the-text chip.
struct ChatReply: Decodable, Identifiable, Hashable {
    let text: String
    let insert: String?
    let metricID = UUID().uuidString.lowercased()
    private enum CodingKeys: String, CodingKey { case text, insert }
    var id: String { metricID }
    var loadText: String { insert ?? text }
    var isDraft: Bool { insert != nil }
}

struct ChatReplyBar: View {
    let replies: [ChatReply]
    var project: String = ""
    var provider: String = ""
    var account: String = ""
    var model: String = ""
    var privacyMode: PrivacyMode = .standard
    let onPick: (String) -> Void
    @State private var impressionID = UUID().uuidString.lowercased()

    var body: some View {
        if replies.isEmpty {
            EmptyView()
        } else {
            HStack(spacing: 6) {
                Image(systemName: "arrowshape.turn.up.left")
                    .font(.caption2)
                    .foregroundStyle(StatusPalette.info)
                ScrollView(.horizontal, showsIndicators: false) {
                    LazyHStack(spacing: 6) {
                        ForEach(Array(replies.enumerated()), id: \.element.id) { index, r in
                            Button {
                                record(stage: "inserted", reply: r, rank: index + 1)
                                onPick(r.loadText)
                            } label: { chip(r.text) }
                                .buttonStyle(.plain)
                                .help(r.isDraft ? "Draft: \(r.text)" : "Reply: \(r.text)")
                                .task(id: impressionID + "\u{0}" + r.metricID) {
                                    try? await Task.sleep(nanoseconds: 400_000_000)
                                    guard !Task.isCancelled else { return }
                                    record(stage: "impressed", reply: r, rank: index + 1)
                                }
                        }
                    }
                    .padding(.vertical, 1)
                }
            }
            .padding(.horizontal, Space.md)
            .padding(.bottom, 3)
            .onChange(of: replies.map(\.metricID)) { _, _ in
                impressionID = UUID().uuidString.lowercased()
            }
        }
    }

    private func record(stage: String, reply: ChatReply, rank: Int) {
        let batch = SuggestionEvidenceBatch(
            impressionID: impressionID, family: "smart_reply",
            generationPath: "unknown", source: "assistant_turn",
            scorer: "smart_reply", scorerVersion: "v1", cacheState: "unknown",
            candidateCount: replies.count, elapsedMS: 0, costKnown: false)
        ChatSuggestionEvidence.record(
            batch: batch, stage: stage, project: project,
            provider: provider, account: account, model: model,
            privacyMode: privacyMode, suggestionID: reply.metricID, rank: rank)
    }

    private func chip(_ text: String) -> some View {
        Text(text)
            .font(.caption)
            .lineLimit(1)
            .truncationMode(.tail)
            .frame(maxWidth: 280, alignment: .leading)
            .padding(.horizontal, 10)
            .padding(.vertical, 5)
            .background(Capsule().fill(StatusPalette.info.opacity(0.12)))
            .overlay(Capsule().strokeBorder(StatusPalette.info.opacity(0.35)))
            .foregroundStyle(.primary)
    }
}
