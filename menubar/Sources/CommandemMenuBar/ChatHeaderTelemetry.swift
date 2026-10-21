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
                return "Cumulative tokens this turn: \(promptTokens) in, summed across "
                    + "every internal model call (each re-reads the cached prefix). "
                    + "This is turn SPEND, not how full the \(contextWindow)-token "
                    + "window is, so it can exceed the window. Last turn ↓\(outputTokens) out.\n"
                    + "Compacting the conversation will not reduce this; it comes from "
                    + "this turn's tool-call round trips, not conversation length."
            }
            return "Context: \(promptTokens) of \(contextWindow) tokens used. "
                + "Last turn ↑\(promptTokens) in, ↓\(outputTokens) out.\n"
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
        + "pricing. On a flat-rate plan actual spend differs; use it for relative "
        + "analysis, not as a billed amount."

    /// Pure, so the tooltip copy is testable without rendering.
    static func connectionHelp(connected: Bool, sessionID: String) -> String {
        let state = connected ? "Connected" : "Disconnected"
        guard !sessionID.isEmpty else { return state }
        return "\(state) · session \(sessionID)\nClick to copy the session ID."
    }

    /// The compact glyph: one small readout (ctx% or turn-spend, else the
    /// connection dot) that opens a popover with the full `detailRow` on tap.
    /// Never both the glyph AND the full row at once -- the strip stays
    /// "one quiet telemetry glyph", details are opt-in.
    private var compactLabel: String {
        if chat.contextWindow > 0 { return meter.isCumulativeTurnSpend ? "turn" : "\(meter.pct)%" }
        if chat.costUSD > 0 { return String(format: "$%.2f", chat.costUSD) }
        return ""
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
        .help("Telemetry: context, cost, files touched, and the session id. Click for detail.")
        .accessibilityLabel("Chat telemetry")
        .popover(isPresented: $showDetail, arrowEdge: .bottom) {
            VStack(alignment: .leading, spacing: 10) {
                detailRow
                extra()
            }
            .padding(10)
        }
    }

    var body: some View {
        let _ = RenderWatch.tick("ChatHeaderTelemetry")
        if compact {
            compactGlyph
        } else {
            detailRow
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
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(sid, forType: .string)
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
