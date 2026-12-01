import SwiftUI

// Fleet-feed rows + conduct/approval decode structs. These were the LIVE parts
// of the retired MissionControlView (the superseded home overlay); the live
// home is CommandemWindow.homeSuperPane, which -- with the Overview and the
// Conduct dialog -- still uses these rows and models. Names keep the `Mission`
// prefix to avoid a churny rename; they are the fleet rows, not a dead view.
//
// Invalidation boundaries (the ChatMessageRow pattern): each row is an Equatable
// child struct comparing its value data only; action closures are excluded from
// == (closures defeat SwiftUI's diffing) and read live state at tap time, so a
// skipped row never fires a stale action.

// MissionStageRow is one live/finished worker in the fleet feed. == on the run
// value + live flag means a poll that didn't change THIS run skips the row.
struct MissionStageRow: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let run: AgentRunJSON
    let live: Bool
    let onKill: () -> Void
    // Right-click context menu action (owner ask: "give it a menu ... like a
    // context menu"). Optional + excluded from == like onKill, so it adds no
    // render-identity churn. nil hides the open-in-chat item.
    var onOpen: (() -> Void)? = nil
    // The effective control density, PASSED IN from the pane (never read via
    // @AppStorage in a row body -- that would subscribe the row to every
    // defaults write, the render-storm class). It IS in == so a density change
    // re-renders the row; the pane reads the pref once and hands it down.
    var density: String = ControlDensityPrefs.defaultName

    // Test-only body-eval probe (PaneRowBoundaryTests): counts body
    // evaluations so the boundary is provable at runtime. nil in
    // production -- one static nil-check per body eval.
    static var bodyEvalProbe: ((AgentRunJSON) -> Void)?

    static func == (l: MissionStageRow, r: MissionStageRow) -> Bool {
        l.run == r.run && l.live == r.live && l.density == r.density
    }

    var body: some View {
        let _ = RenderWatch.tick("MissionStageRow", context: renderContext)
        let _ = Self.bodyEvalProbe?(run)
        let r = run
        let pad = ControlDensityPrefs.scaled(Space.sm, for: density)
        return VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: pad) {
                Circle().fill(live ? StatusPalette.info : StatusPalette.warn)
                    .frame(width: 7, height: 7)
                Text(r.project).font(Typography.projectName)
                Text(r.phase).font(.caption).foregroundStyle(.secondary)
                Spacer()
                if let t = r.out_tokens, t > 0 {
                    Text("\(t) tok").font(.caption2).foregroundStyle(.secondary)
                }
                // role: .destructive alone does not tint macOS bordered
                // buttons (review C1: the role was decorative) -- red is the
                // destructive accent, and only destructive actions get it.
                Button("Kill", role: .destructive) { onKill() }
                    .controlSize(.small)
                    .tint(StatusPalette.bad)
            }
            Text(r.task).font(.caption).foregroundStyle(.secondary)
                .lineLimit(1).truncationMode(.tail)
            if live, let l = r.live, !l.isEmpty {
                Text(l).font(.system(.caption2, design: .monospaced))
                    .foregroundStyle(StatusPalette.info)
                    .lineLimit(1).truncationMode(.tail)
            }
        }
        .padding(pad)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.08),
                       in: RoundedRectangle(cornerRadius: Radius.sm))
        .contextMenu {
            if let onOpen { Button("Open \(r.project) in chat") { onOpen() } }
            Button("Copy task") { MissionStageRow.copy(r.task) }
            Button("Copy run id") { MissionStageRow.copy(r.run_id) }
            Divider()
            Button("Kill run", role: .destructive) { onKill() }
        }
    }

    static func copy(_ s: String) {
        let pb = NSPasteboard.general
        pb.clearContents()
        pb.setString(s, forType: .string)
    }
}

// MissionApprovalRow is one pending tool approval. Equatable on the approval
// value; onDecide(allow:) is excluded from == and reads live state at tap.
struct MissionApprovalRow: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let approval: ApprovalEntryJSON
    let onDecide: (Bool) -> Void
    // Always-allow from the HOME console too (owner ask 2026-07-29): the
    // chat card had it, the console didn't -- so answering from home meant
    // re-answering the same command forever. nil hides the menu. The
    // closure receives (scope, pattern): the pattern SHOWN in the menu is
    // by construction the pattern WRITTEN (review C1's disclosure fix --
    // the caller must never re-derive its own).
    var onAlways: ((String, String) -> Void)? = nil
    // Keyboard target (review S3): the row cmd-return/cmd-delete acts on,
    // shown as an accent ring. Value data, so == picks up the change.
    var focused: Bool = false
    // Effective control density, passed in from the pane (never @AppStorage in
    // a row body); in == so a density change re-renders.
    var density: String = ControlDensityPrefs.defaultName
    @State private var expanded = false

    static var bodyEvalProbe: ((ApprovalEntryJSON) -> Void)?

    static func == (l: MissionApprovalRow, r: MissionApprovalRow) -> Bool {
        l.approval == r.approval && l.expanded == r.expanded && l.focused == r.focused
            && l.density == r.density
    }

    // The pattern an Always action writes: the Go gate's own derivation when
    // the entry carries it (the SAME string the gate would write), else the
    // FULL normalized command -- NEVER token one. Token-one fallback was the
    // review-C1 hole: `rm -rf build/ && npm run docs` standing-allowlisted
    // bare `rm`. Pure + unit-tested (FleetRowsTests).
    static func allowPattern(for a: ApprovalEntryJSON) -> String {
        if let p = a.pattern, !p.isEmpty { return p }
        guard a.tool == "Bash" else { return a.tool }
        let full = a.preview.split(whereSeparator: { $0.isWhitespace }).joined(separator: " ")
        return full.isEmpty ? a.tool : full
    }

    // A floor/elevated call is per-call by construction (audit C3): no
    // standing grant may be offered on those cards, matching the chat card.
    static func standingGrantAllowed(_ a: ApprovalEntryJSON) -> Bool {
        let k = a.kind ?? ""
        return k != "elevated" && k != "override" && k != "cap"
    }

    // Heightened (per-call-only) requests render with the risk color the
    // gate assigned, not plain monospace -- the "rm -rf in plain text with
    // zero risk affordance" finding.
    private var heightened: Bool {
        let k = approval.kind ?? ""
        return k == "elevated" || k == "override" || k == "cap"
    }

    private var expandable: Bool {
        approval.preview.count > 140 || approval.preview.contains("\n")
    }

    var body: some View {
        let _ = RenderWatch.tick("MissionApprovalRow", context: renderContext)
        let _ = Self.bodyEvalProbe?(approval)
        let a = approval
        let pad = ControlDensityPrefs.scaled(Space.sm, for: density)
        return HStack(alignment: .center, spacing: pad) {
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: Space.xs) {
                    Text(a.project).font(Typography.projectNameCompact)
                    Text(a.tool).font(.caption).foregroundStyle(.secondary)
                    if heightened {
                        Text((a.kind ?? "") == "cap" ? "Touch ID" :
                             ((a.kind ?? "") == "override" ? "hard floor" : "elevated"))
                            .font(.caption2.weight(.semibold))
                            .foregroundStyle(StatusPalette.bad)
                    }
                }
                // The actual request, readable (owner report: one truncated
                // line made it impossible to tell WHAT was being approved).
                // The chevron is the visible expand affordance -- the
                // tap-to-expand existed but only a hover tooltip revealed it.
                HStack(alignment: .top, spacing: 4) {
                    Text(a.preview).font(.system(.caption2, design: .monospaced))
                        .foregroundStyle(heightened ? StatusPalette.bad : .primary)
                        .lineLimit(expanded ? 12 : 3)
                        .truncationMode(.middle)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .textSelection(.enabled)
                        .onTapGesture { expanded.toggle() }
                        .help("Click to expand the full request")
                    if expandable {
                        Button { expanded.toggle() } label: {
                            Image(systemName: expanded ? "chevron.up" : "chevron.down")
                                .font(.caption2).foregroundStyle(.secondary)
                        }
                        .buttonStyle(.plain)
                        .help(expanded ? "Collapse" : "Show the full request")
                    }
                }
            }
            // The content column FILLS the row and truncates; without this bound
            // a long unbreakable command grew the row and shoved the buttons past
            // the pane border (owner: "buttons going beyond the borders").
            .frame(maxWidth: .infinity, alignment: .leading)
            // The action cluster ALWAYS claims its intrinsic width first, so the
            // buttons can never be pushed off-edge no matter the request length.
            HStack(spacing: Space.sm) {
                if let onAlways, Self.standingGrantAllowed(a) {
                    let pat = Self.allowPattern(for: a)
                    // The menu NAMES the exact pattern it will write before
                    // writing it (the disclosure invariant). No session scope
                    // here: from home there is no gate-memory channel, so a
                    // "session" item would silently be a one-time allow.
                    Menu("Always") {
                        Section("Will always allow \"\(pat)\"") {
                            Button("In \(a.project)") { onAlways("project", pat) }
                            Button("In all projects") { onAlways("global", pat) }
                        }
                    }
                    .menuStyle(.borderlessButton).fixedSize()
                    .help("Stop asking for exactly this pattern (writes policy, revisit with commandem policy)")
                }
                Button((a.kind ?? "") == "cap" ? "Touch ID…" : "Allow") { onDecide(true) }
                    .controlSize(.small)
                Button("Deny", role: .destructive) { onDecide(false) }
                    .controlSize(.small)
                    .tint(StatusPalette.bad)
            }
            .layoutPriority(1)
            .fixedSize()
        }
        .padding(pad)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.08),
                       in: RoundedRectangle(cornerRadius: Radius.sm))
        .overlay(RoundedRectangle(cornerRadius: Radius.sm)
            .strokeBorder(Color.accentColor.opacity(focused ? 0.6 : 0), lineWidth: 1.5))
    }
}

// Matches `commandem conduct "<goal>" ... --json` (dry-run: the decomposed plan).
struct ConductPlanEnvelope: Decodable {
    let plan: [ConductPlanItem]
    let dry_run: Bool?
}

struct ConductPlanItem: Decodable, Identifiable, Equatable {
    let project: String
    let task: String
    var id: String { project }
}

// Matches an element of `commandem approvals --json` (a bare array of pending
// entries; socket/pid fields are proxy plumbing the view ignores).
struct ApprovalEntryJSON: Decodable, Identifiable, Equatable {
    let id: String
    let project: String
    let tool: String
    let preview: String
    // Disclosure fields from the Go gate (additive; nil from an older
    // core): the exact always-allow pattern an Always action writes, and
    // the gate's classification (gate|ask|elevated|override).
    var pattern: String? = nil
    var kind: String? = nil
}
