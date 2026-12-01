import SwiftUI

// S4: node-attention chips for the home command center. A remote Outpost node
// (`commandem node`, folded via `commandem fleet`) owns its own agent runs; when
// one FAILS or is AWAITING YOUR APPROVAL it needs the same cross-surface
// attention a local run gets. The Go core already folds those runs into the
// stream's snapshot under the additive `fleet_attention` key (internal/stream
// SnapshotFull, filterFleetAttention). This is the Swift consumer the fold-in
// was built for: the app decodes that key into model.fleetAttention and renders
// each item as a compact chip in the home feed.
//
// Read-mostly by design: the Mac SEES + STOPS remote work, it does not command
// nodes into new autonomous action (the fleet doctrine). So a chip surfaces the
// attention and offers the one through-action the fleet supports -- the
// kill-through (`commandem kill --run <node>:<id>`) -- plus copy, via a menu.

// FleetAttnItem mirrors cmd/commandem.fleetAttnItem (the JSON the stream emits).
// Additive/optional fields tolerate an older core; `run` is the namespaced
// <node>:<run_id> the kill-through targets.
struct FleetAttnItem: Decodable, Identifiable, Equatable {
    let run: String
    let node: String
    let project: String
    var task: String? = nil
    let phase: String
    let reason: String
    var err: String? = nil

    // Explicit init so construction is unambiguous for the decode path AND for
    // fixtures/tests (the synthesized memberwise init is not reliably reachable
    // across the @testable boundary here). Decodable's init(from:) is still
    // synthesized independently.
    init(run: String, node: String, project: String, task: String? = nil,
         phase: String, reason: String, err: String? = nil) {
        self.run = run; self.node = node; self.project = project
        self.task = task; self.phase = phase; self.reason = reason; self.err = err
    }

    var id: String { run }

    // failed reads urgent (red); awaiting-approval is a blocked turn (amber),
    // matching the local approval/failed colors in the at-a-glance bar.
    var tint: Color {
        phase == "failed" ? StatusPalette.bad : StatusPalette.warn
    }
}

// HomeFleetNodesSection renders the node-attention chips as a wrapping flow.
// Only shown when model.fleetAttention is non-empty (no nodes -> nothing), so
// the common case costs one array check. A short flat list -> the render
// doctrine's short-list exception (a handful of chips, no scrolled document).
struct HomeFleetNodesSection: View {
    @Environment(\.renderContext) private var renderContext
    let items: [FleetAttnItem]
    let commandemPath: String?
    var onFlash: (String) -> Void = { _ in }

    var body: some View {
        let _ = RenderWatch.tick("HomeFleetNodesSection", context: renderContext)
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: 6) {
                Image(systemName: "network")
                    .foregroundStyle(.secondary)
                Text("Outposts").font(.headline)
                Text("\(items.count)").font(.caption).foregroundStyle(.secondary)
                Spacer()
            }
            // A wrapping flow so a wide window packs several chips per line and a
            // narrow one stacks -- LazyVGrid adaptive columns, no GeometryReader
            // (the layout-recursion class the home avoids on purpose).
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 220, maximum: 360),
                                         spacing: Space.sm, alignment: .leading)],
                      alignment: .leading, spacing: Space.sm) {
                ForEach(items) { item in
                    FleetNodeChip(item: item, commandemPath: commandemPath, onFlash: onFlash)
                        .equatable()
                }
            }
        }
    }
}

// One node-attention chip. Equatable over the item value (the closure/path are
// excluded, like every home row) so an unchanged snapshot tick skips it.
struct FleetNodeChip: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let item: FleetAttnItem
    let commandemPath: String?
    var onFlash: (String) -> Void = { _ in }

    // Test-only body-eval probe (PaneRowBoundaryTests pattern).
    static var bodyEvalProbe: ((FleetAttnItem) -> Void)?

    static func == (a: FleetNodeChip, b: FleetNodeChip) -> Bool { a.item == b.item }

    var body: some View {
        let _ = RenderWatch.tick("FleetNodeChip", context: renderContext)
        let _ = Self.bodyEvalProbe?(item)
        return HStack(alignment: .top, spacing: Space.sm) {
            Circle().fill(item.tint).frame(width: 7, height: 7).padding(.top, 4)
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: Space.xs) {
                    Text(item.node).font(.caption2.weight(.semibold))
                        .foregroundStyle(.secondary)
                    Text(item.project).font(Typography.projectNameCompact)
                        .lineLimit(1).truncationMode(.tail)
                }
                Text(item.reason)
                    .font(.caption2)
                    .foregroundStyle(item.tint)
                if let t = item.task, !t.isEmpty {
                    Text(t).font(.caption2).foregroundStyle(.secondary)
                        .lineLimit(1).truncationMode(.tail)
                }
            }
            Spacer(minLength: 0)
        }
        .padding(Space.sm)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(item.tint.opacity(0.10), in: RoundedRectangle(cornerRadius: Radius.sm))
        .overlay(RoundedRectangle(cornerRadius: Radius.sm)
            .strokeBorder(item.tint.opacity(0.30), lineWidth: 1))
        .help("\(item.node): \(item.project) \(item.reason)"
              + (item.err.map { $0.isEmpty ? "" : " -- \($0)" } ?? ""))
        .contextMenu {
            // The one fleet through-action the Mac holds: stop a run on a node
            // it owns (kill --run <node>:<id>). Read-otherwise by doctrine.
            Button("Stop this run", role: .destructive) {
                let run = item.run, path = commandemPath
                onFlash("Stopping \(item.project) on \(item.node)")
                Task { _ = await CommandemExec.capture(commandemPath: path,
                                                       ["kill", "--run", run]) }
            }
            Button("Copy run id") {
                let pb = NSPasteboard.general
                pb.clearContents(); pb.setString(item.run, forType: .string)
            }
        }
    }
}
