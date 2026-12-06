import SwiftUI
import AppKit

/// The chat header's LIVE telemetry, isolated.
///
/// Extracted 2026-08-19 after a consult pulled apart the freeze samples and
/// found the shape of the problem: one graph transaction costs ~300ms, and at
/// that unit cost no reduction in publish FREQUENCY can help -- 3 publishes a
/// second is a permanently wedged main thread. What can be driven down is pass
/// COST, which is scope times per-view tax, and scope is the dirty set one
/// publish creates.
///
/// These five properties change on every streamed token and every tool event.
/// Read in ChatPaneView.body they subscribed the pane ROOT to all of it, so a
/// token update re-entered layout for the whole header VStack, its siblings,
/// and every AppKit-backed child inside them. Read HERE they dirty one small
/// leaf whose body is four Texts.
///
/// Same extraction as StreamingTail and ConnectionStatusBar; this was the last
/// place in the pane still holding the root subscribed to streaming state.
/// Keep the reads here -- moving any of them back into the pane body restores
/// the root subscription and the class of wedge that comes with it.
struct ChatHeaderTelemetry: View {
    @Environment(\.renderContext) private var renderContext
    let chat: CommandemChat
    /// Composer redesign (Mission: composer glass-dock + two-tier strip):
    /// "Context % and the session id collapse to one quiet telemetry glyph
    /// in the top strip, with details on hover/click." Default false keeps
    /// every existing call site (the old standalone header row, Snapshot.swift's
    /// two fixtures) rendering the full multi-item row byte-identically;
    /// the top strip passes true. The compact glyph still reads the SAME
    /// hot `chat.*` properties this already-isolated leaf always read --
    /// collapsing to one glyph changes what is DRAWN, not what is
    /// SUBSCRIBED TO, so the render-perf isolation this file's header
    /// comment documents is unchanged.
    var compact: Bool = false
    /// The strip is below the compact width (the glyph yields context to the Weekly meter).
    var compactStrip: Bool = false
    /// Only materialized by the slash control's explicit Session info action.
    var expandedSession: Bool = false
    var copySessionID: (String) -> Void = { id in
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(id, forType: .string)
    }
    /// Coordinator review (2026-10-20): the top strip's usage windows, text
    /// size/zoom, and find were STILL always-visible clutter beside this
    /// glyph. `extra` lets the ONE caller that needs it (the top strip) fold
    /// that non-streaming, click-to-open content into THIS SAME glyph's
    /// popover, after the existing detail row -- never read in `body`
    /// itself, only built when `showDetail` flips true, so it adds no
    /// subscription to the hot path this file's header comment protects.
    /// Type-erased (AnyView), not generic: a generic `ChatHeaderTelemetry<Extra>`
    /// cannot host this type's own `static let` tooltip constants (Swift:
    /// "static stored properties not supported in generic types"), and the
    /// extra content is built at most once per popover open, so one AnyView
    /// allocation is immaterial. Defaults to an empty view, so the two
    /// Snapshot.swift fixtures and any other bare `ChatHeaderTelemetry(chat:)`
    /// call are unaffected.
    var extra: () -> AnyView = { AnyView(EmptyView()) }

    /// Owner request, 2026-10-22: "what happened to the usage info in the
    /// chat input areas? i want the info on mouseover" -- the composer
    /// redesign (d895330c) moved the quota chips out of the always-visible
    /// strip into THIS glyph's click popover (`extra`), but the strip's own
    /// doc comment always promised "details on hover/click" and only click
    /// shipped. These three plus `chat` itself are everything `compactHoverHelp`
    /// needs to build the per-agent hover text; every default reproduces a
    /// bare `ChatHeaderTelemetry(chat:)` call (the two Snapshot.swift
    /// fixtures, this file's own tests) with an inert ("claude", no cached
    /// quota) hover -- unchanged from before this was added.
    /// Which chat agent this telemetry belongs to -- selects which
    /// provider's quota text `compactHoverHelp` shows.
    var agent: String = "claude"
    /// Claude's own cached exact-usage report (ChatPaneView's `usage`
    /// @State). Refreshed on mount/identity change and on a rate-limit
    /// event, never per token, so holding it as a plain value here adds no
    /// hot-path subscription -- see `ClaudeQuotaPresentation`'s own header
    /// comment for why the `chat.rateLimit`/`promptTokens`/`outputTokens`
    /// reads it's combined with must still happen INSIDE this leaf.
    var claudeUsage: CommandemUsage.Report? = nil
    /// Codex's own cached quota report (ChatPaneView's `codexQuota` @State,
    /// sourced from the SAME `CodexQuotaReader.shared` actor
    /// `CodexQuotaIndicator` uses -- reused, never forked). Same
    /// not-token-rate refresh cadence as `claudeUsage` above.
    var codexQuota: CodexQuotaReport? = nil

    @State private var showDetail = false

    static func fmtTokens(_ n: Int) -> String {
        n >= 1000 ? String(format: "%.1fk", Double(n) / 1000) : "\(n)"
    }

    /// The context/token meter's compact text + tooltip + tint, computed PURELY
    /// so a test can assert the relabeling without rendering SwiftUI.
    ///
    /// Why this is not a simple occupancy gauge: `promptTokens` is chat.go's
    /// `r.Usage.Input + r.Usage.CacheRead + r.Usage.CacheCreate`, which SUMS
    /// tokens across every internal model call WITHIN one turn -- each tool-use
    /// round trip re-reads the growing cached prefix, so the sum climbs with the
    /// number of internal calls, not with how full the window is. `contextWindow`
    /// is a point-in-time capacity figure. So `promptTokens / contextWindow` is
    /// cumulative-turn-SPEND over capacity, NOT occupancy, and it can exceed
    /// 100%. Occupancy caps at 100% by definition, so any reading above 100% is
    /// unambiguous proof the number is cumulative spend. In that state we must
    /// stop calling it "context used" and must NOT nudge `/compact`: compacting
    /// the conversation cannot shrink the per-turn tool-call round trips that
    /// produced the number. (Mission 673 task 1; trigger: a live header read >100%.)
    struct ContextMeter: Equatable {
        let promptTokens: Int
        let outputTokens: Int
        let contextWindow: Int

        var pct: Int {
            contextWindow > 0
                ? Int((Double(promptTokens) / Double(contextWindow) * 100).rounded())
                : 0
        }

        /// Occupancy caps at the window by definition, so prompt tokens
        /// EXCEEDING the window is unambiguous proof the number is cumulative
        /// turn spend (summed across internal model calls), not occupancy. The
        /// exact token comparison is used rather than `pct > 100` so a
        /// float-rounded 100% can never flip the framing on its own.
        var isCumulativeTurnSpend: Bool { contextWindow > 0 && promptTokens > contextWindow }

        /// Compact label. In the cumulative state it drops the `/window` ratio
        /// and the `%` -- both imply occupancy -- for a plain per-turn figure.
        var label: String {
            if isCumulativeTurnSpend {
                return "turn ↑\(ChatHeaderTelemetry.fmtTokens(promptTokens))"
            }
            return "\(ChatHeaderTelemetry.fmtTokens(promptTokens))/"
                + "\(ChatHeaderTelemetry.fmtTokens(contextWindow)) · \(pct)%"
        }

        /// Occupancy near the ceiling earns the warn tint (compact soon).
        /// Cumulative turn spend is not an occupancy problem, so no warn tint --
        /// it is surfaced by the waste-detection layer, not an alarm here.
        var isWarn: Bool { !isCumulativeTurnSpend && pct >= 80 }

        var help: String {
            if isCumulativeTurnSpend {
                return "Cumulative tokens this turn: \(promptTokens) in,\n"
                    + "summed across every internal model call\n(each re-reads the cached prefix).\n\n"
                    + "This is turn SPEND, not how full the \(contextWindow)-token "
                    + "window is,\nso it can exceed the window.\nLast turn ↓\(outputTokens) out.\n\n"
                    + "Compacting the conversation will not reduce this;\n"
                    + "it comes from this turn's tool-call round trips,\nnot conversation length."
            }
            return "Context: \(promptTokens) of \(contextWindow) tokens used.\n"
                + "Last turn ↑\(promptTokens) in, ↓\(outputTokens) out.\n\n"
                + "Condense it via the / menu → Compact conversation (or send /compact)."
        }
    }

    var meter: ContextMeter {
        ContextMeter(promptTokens: chat.promptTokens,
                     outputTokens: chat.outputTokens,
                     contextWindow: chat.contextWindow)
    }

    /// The session cost tooltip. Mirrors `internal/tokens`' CLI caveat so the
    /// header can't imply the figure is a billed amount on a flat-rate plan.
    /// (Mission 673 task 2.)
    static let costTooltip = "Estimated cost of this session vs published list "
        + "pricing.\nOn a flat-rate plan actual spend differs;\nuse it for relative "
        + "analysis, not as a billed amount."

    /// Pure, so the tooltip copy is testable without rendering.
    static func connectionHelp(connected: Bool, sessionID: String) -> String {
        let state = connected ? "Connected" : "Disconnected"
        guard !sessionID.isEmpty else { return state }
        return "\(state) · session \(sessionID)\n\nClick to copy the session ID."
    }

    /// The compact glyph: one small readout (ctx% or turn-spend, else the
    /// connection dot) that opens a popover with the full `detailRow` on tap.
    /// Never both the glyph AND the full row at once -- the strip stays
    /// "one quiet telemetry glyph", details are opt-in.
    static func compactLabelText(base: String, yieldsToUsage: Bool) -> String { yieldsToUsage ? "" : base }

    /// True when the strip is compact and the Weekly meter is on screen: usage
    /// outranks context there, so the glyph keeps its dot and hover only.
    var yieldsToUsage: Bool {
        guard compactStrip else { return false }
        let windows: [ProviderQuotaWindow] = agent == "claude"
            ? ClaudeQuotaPresentation.windows(usage: claudeUsage, rateLimit: chat.rateLimit) : []
        let codex = codexQuota?.presentationWindows(now: Date()) ?? []
        let available = ComposerWeeklyQuotaPresentation.select(agent: agent, claudeWindows: windows,
                                                               codexWindows: codex, hasCodexReport: codexQuota != nil) != nil
        return ComposerStripMetrics.contextLabelYields(compact: compactStrip, weeklyAvailable: available)
    }

    private var compactLabel: String {
        if chat.contextWindow > 0 {
            return Self.compactLabelText(
                base: meter.isCumulativeTurnSpend ? "Turn spend" : "Context \(meter.pct)%", yieldsToUsage: yieldsToUsage)
        }
        if chat.costUSD > 0 { return String(format: "Cost $%.2f", chat.costUSD) }
        return ""
    }

    /// The first hover line describes the number drawn by this control. Provider
    /// quota is a separate measure and belongs after that explanation.
    private var compactMetricHelp: String {
        if chat.contextWindow > 0 {
            if meter.isCumulativeTurnSpend {
                return "Turn spend: \(chat.promptTokens) cumulative input tokens.\n" + meter.help
            }
            return "Context \(meter.pct)%: \(chat.promptTokens) of \(chat.contextWindow) tokens.\n" + meter.help
        }
        if chat.costUSD > 0 {
            return String(format: "Cost $%.2f: estimated session cost.\n", chat.costUSD) + Self.costTooltip
        }
        return chat.connected ? "Connected" : "Disconnected"
    }

    /// The one token line for engines without a quota feed (hover and overflow
    /// menu). When the engine reported no counts the zeros were never
    /// measured, so say so with the same wording the Claude and Codex help use.
    static func otherAgentTokenLine(agent: String, input: Int, output: Int, reported: Bool) -> String {
        let label = ChatAgentPrefs.label(agent)
        guard reported else { return "\(label): tokens unavailable (not reported by the provider yet)" }
        return "\(label): \(input) in \u{00B7} \(output) out"
    }

    /// Pure builder for the compact glyph's HOVER text, so a test can assert
    /// the exact per-agent copy without rendering SwiftUI (the
    /// `ChatHeaderTelemetryTests` pattern every other tooltip in this file
    /// already follows). Every CommandemChat-sourced value is an explicit
    /// parameter -- never `chat` itself -- for the same render-perf reason
    /// `ClaudeQuotaPresentation` states in its own header comment: the
    /// property READS have to happen in `compactHoverHelp` below (this
    /// leaf's own body-reachable code), this function only decides what the
    /// already-read values say.
    static func quotaOrTokensHoverText(agent: String, claudeUsage: CommandemUsage.Report?,
                                       codexQuota: CodexQuotaReport?, rateLimit: CommandemChat.RateLimit?,
                                       promptTokens: Int, outputTokens: Int, tokenUsageReported: Bool,
                                       contextLabel: String, hasContext: Bool, now: Date = Date()) -> String {
        switch agent {
        case "claude":
            return ClaudeQuotaPresentation.help(usage: claudeUsage, rateLimit: rateLimit,
                                                promptTokens: promptTokens, outputTokens: outputTokens,
                                                tokenUsageReported: tokenUsageReported, now: now)
        case "codex":
            let windows = codexQuota?.presentationWindows(now: now) ?? []
            return CodexQuotaIndicator.help(report: codexQuota, windows: windows, now: now,
                                            inputTokens: promptTokens, outputTokens: outputTokens,
                                            tokensReported: tokenUsageReported)
        default:
            let base = otherAgentTokenLine(agent: agent, input: promptTokens, output: outputTokens,
                                           reported: tokenUsageReported)
            return hasContext ? base + "\n" + contextLabel : base
        }
    }

    /// The compact glyph's hover tooltip (owner request, 2026-10-22: "what
    /// happened to the usage info in the chat input areas? i want the info
    /// on mouseover"). Reads `chat.rateLimit`/`promptTokens`/`outputTokens`
    /// directly -- the same hot-ish reads `meter`/`compactLabel` above
    /// already make in this already-isolated leaf, so this adds no NEW
    /// subscription, only a new use of ones that exist. `claudeUsage`/
    /// `codexQuota` are plain, rarely-changing values owned by the caller
    /// (ChatPaneView's `usage`/`codexQuota` @State).
    private var compactHoverHelp: String {
        let quota = Self.quotaOrTokensHoverText(agent: agent, claudeUsage: claudeUsage,
                                                codexQuota: codexQuota, rateLimit: chat.rateLimit,
                                                promptTokens: chat.promptTokens,
                                                outputTokens: chat.outputTokens,
                                                tokenUsageReported: chat.tokenUsageReported,
                                                contextLabel: meter.label, hasContext: chat.contextWindow > 0)
        return compactMetricHelp + "\n\n" + quota
            + "\n\nClick for the full breakdown\n(context, cost, files touched, session id)."
    }

    @ViewBuilder private var compactGlyph: some View {
        Button { showDetail.toggle() } label: {
            HStack(spacing: 3) {
                Circle()
                    .fill(chat.connected ? StatusPalette.good : Color.secondary)
                    .frame(width: 6, height: 6)
                if !compactLabel.isEmpty {
                    Text(compactLabel).font(.caption2.monospacedDigit())
                        .foregroundStyle(chat.contextWindow > 0 && meter.isWarn ? StatusPalette.warn : .secondary)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(compactHoverHelp)
        .accessibilityLabel("Chat telemetry. \(compactHoverHelp)")
        .popover(isPresented: $showDetail, arrowEdge: .bottom) {
            VStack(alignment: .leading, spacing: 10) {
                detailRow
                extra()
            }
            .padding(10)
        }
    }

    var body: some View {
        let _ = RenderWatch.tick("ChatHeaderTelemetry", context: renderContext)
        if expandedSession {
            sessionDetail
        } else if compact {
            compactGlyph
        } else {
            detailRow
        }
    }

    struct SessionDetails: Equatable {
        let sessionID: String?
        let state: String
        let meter: ContextMeter
        let costUSD: Double
        let filesTouched: Int

        var contextText: String { meter.contextWindow > 0 ? meter.label : "Unavailable" }
        var costText: String {
            costUSD.isFinite && costUSD >= 0 ? String(format: "$%.4f", costUSD) : "Unavailable"
        }
    }

    @MainActor static func sessionDetails(for chat: CommandemChat) -> SessionDetails {
        let state = chat.pendingConfirm != nil || chat.pendingPlan != nil ? "Awaiting approval"
            : chat.busy ? "Working" : chat.connected ? "Connected, idle" : "Disconnected"
        return .init(sessionID: chat.sessionID.flatMap { $0.isEmpty ? nil : $0 }, state: state,
                     meter: ContextMeter(promptTokens: chat.promptTokens, outputTokens: chat.outputTokens,
                                         contextWindow: chat.contextWindow),
                     costUSD: chat.costUSD, filesTouched: chat.filesTouchedCount)
    }

    private var sessionDetail: some View {
        let snapshot = Self.sessionDetails(for: chat)
        return VStack(alignment: .leading, spacing: 10) {
            Text("Session info").font(.headline)
            Text(snapshot.state).font(.subheadline)
            HStack {
                Text(snapshot.sessionID ?? "No session ID reported").font(.caption.monospaced())
                    .lineLimit(2).textSelection(.enabled)
                Button("Copy") { if let id = snapshot.sessionID { copySessionID(id) } }
                    .disabled(snapshot.sessionID == nil)
                    .accessibilityLabel("Copy session ID")
            }
            Divider()
            Text("Context: \(snapshot.contextText)").font(.caption)
                .help(snapshot.meter.help)
            Text("Estimated session cost: \(snapshot.costText)").font(.caption)
                .help(Self.costTooltip)
            Text("Files touched: \(snapshot.filesTouched)").font(.caption)
            if let continuity = chat.cacheContinuity {
                Text(continuity.shortLabel).font(.caption).help(continuity.explanation)
            }
        }
    }

    @ViewBuilder private var detailRow: some View {
        HStack(spacing: 6) {
            if let continuity = chat.cacheContinuity {
                Label(continuity.shortLabel, systemImage: "arrow.triangle.2.circlepath")
                    .font(.caption2)
                    .foregroundStyle(StatusPalette.warn)
                    .lineLimit(1)
                    .fixedSize()
                    .help(continuity.explanation)
                    .accessibilityLabel("\(continuity.shortLabel). \(continuity.explanation)")
            }
            if chat.contextWindow > 0 {
                let meter = self.meter
                Text(meter.label)
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(meter.isWarn ? StatusPalette.warn : .secondary)
                    .help(meter.help)
            }
            if chat.costUSD > 0 {
                Text(String(format: "$%.4f", chat.costUSD))
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
                    .help(Self.costTooltip)
            }
            if chat.filesTouchedCount > 0 {
                Label("\(chat.filesTouchedCount)", systemImage: "doc.badge.gearshape")
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
                    .help("\(chat.filesTouchedCount) file(s) touched this session")
            }
            // The session id's home in the header (owner, 2026-10-08): hover
            // the connection dot to read it, click to copy. It used to print
            // as trailing text, twice when a picked session resumed fresh.
            let sid = chat.sessionID ?? ""
            Button {
                guard !sid.isEmpty else { return }
                copySessionID(sid)
            } label: {
                Circle()
                    .fill(chat.connected ? StatusPalette.good : Color.secondary)
                    .frame(width: 8, height: 8)
                    .padding(3)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(Self.connectionHelp(connected: chat.connected, sessionID: sid))
            .accessibilityLabel(chat.connected ? "Chat connected" : "Chat disconnected")
            .accessibilityHint(sid.isEmpty ? "" : "Copies session ID \(sid)")
        }
    }
}
