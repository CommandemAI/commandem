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
    let run: AgentRunJSON
    let live: Bool
    let onKill: () -> Void

    // Test-only body-eval probe (PaneRowBoundaryTests): counts body
    // evaluations so the boundary is provable at runtime. nil in
    // production -- one static nil-check per body eval.
    static var bodyEvalProbe: ((AgentRunJSON) -> Void)?

    static func == (l: MissionStageRow, r: MissionStageRow) -> Bool {
        l.run == r.run && l.live == r.live
    }

    var body: some View {
        let _ = RenderWatch.tick("MissionStageRow")
        let _ = Self.bodyEvalProbe?(run)
        let r = run
        return VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: Space.sm) {
                Circle().fill(live ? StatusPalette.info : StatusPalette.warn)
                    .frame(width: 7, height: 7)
                Text(r.project).font(.callout.weight(.semibold))
                Text(r.phase).font(.caption).foregroundStyle(.secondary)
                Spacer()
                if let t = r.out_tokens, t > 0 {
                    Text("\(t) tok").font(.caption2).foregroundStyle(.secondary)
                }
                Button("Kill", role: .destructive) { onKill() }
                    .controlSize(.small)
            }
            Text(r.task).font(.caption).foregroundStyle(.secondary)
                .lineLimit(1).truncationMode(.tail)
            if live, let l = r.live, !l.isEmpty {
                Text(l).font(.system(.caption2, design: .monospaced))
                    .foregroundStyle(StatusPalette.info)
                    .lineLimit(1).truncationMode(.tail)
            }
        }
        .padding(Space.sm)
        .background(Color.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.sm))
    }
}

// MissionApprovalRow is one pending tool approval. Equatable on the approval
// value; onDecide(allow:) is excluded from == and reads live state at tap.
struct MissionApprovalRow: View, Equatable {
    let approval: ApprovalEntryJSON
    let onDecide: (Bool) -> Void
    // Always-allow from the HOME console too (owner ask 2026-07-29): the
    // chat card had it, the console didn't -- so answering from home meant
    // re-answering the same command forever. nil hides the menu.
    var onAlways: ((String) -> Void)? = nil
    @State private var expanded = false

    static var bodyEvalProbe: ((ApprovalEntryJSON) -> Void)?

    static func == (l: MissionApprovalRow, r: MissionApprovalRow) -> Bool {
        l.approval == r.approval && l.expanded == r.expanded
    }

    var body: some View {
        let _ = RenderWatch.tick("MissionApprovalRow")
        let _ = Self.bodyEvalProbe?(approval)
        let a = approval
        return HStack(alignment: .center, spacing: Space.sm) {
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: Space.xs) {
                    Text(a.project).font(.caption.weight(.semibold))
                    Text(a.tool).font(.caption).foregroundStyle(.secondary)
                }
                // The actual request, readable (owner report: one truncated
                // line made it impossible to tell WHAT was being approved).
                Text(a.preview).font(.system(.caption2, design: .monospaced))
                    .foregroundStyle(.primary)
                    .lineLimit(expanded ? 12 : 3)
                    .textSelection(.enabled)
                    .onTapGesture { expanded.toggle() }
                    .help("Click to expand the full request")
            }
            Spacer()
            if let onAlways {
                Menu("Always") {
                    Button("This session") { onAlways("session") }
                    Button("This project") { onAlways("project") }
                    Button("All projects") { onAlways("global") }
                } 
                .menuStyle(.borderlessButton).fixedSize()
                .help("Stop asking for this command")
            }
            Button("Allow") { onDecide(true) }
                .controlSize(.small)
            Button("Deny", role: .destructive) { onDecide(false) }
                .controlSize(.small)
        }
        .padding(Space.sm)
        .background(Color.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.sm))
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
}
