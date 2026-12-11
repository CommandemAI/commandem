import SwiftUI

// SessionGraphCanvas draws the session graph as an actual node-link diagram
// (not a text list): nodes are sessions colored by project, edges are
// branch/similar links. The layout settles via a Fruchterman-Reingold
// force simulation run once off the main actor; hovering a node shows its
// title, tapping it returns the exact node identity to its host.
struct SessionGraphCanvas: View {
    let data: SessionGraphData
    var onSelect: (SessionGraphNode) -> Void
    var ownership: SessionPickerOwnership.Snapshot? = nil
    var goToOwner: ((ChatResumeGuard.Refusal) -> Void)? = nil

    @State private var pos: [String: CGPoint] = [:]
    @State private var hover: String?
    @State private var blockedNode: String?
    @State private var laidOut = false

    // Cap the simulated set so the O(N^2) layout stays snappy; prefer connected
    // nodes (the ones that actually form the graph).
    private static let maxNodes = 200
    // Draw root-session labels only up to this size; past it they'd overlap.
    private let labelCeiling = 40

    // shortTitle trims a session title to a chip-sized label for the canvas.
    private func shortTitle(_ s: String) -> String {
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.count <= 22 { return t }
        return String(t.prefix(21)).trimmingCharacters(in: .whitespaces) + "\u{2026}"
    }

    private var displayNodes: [SessionGraphNode] {
        if data.nodes.count <= Self.maxNodes { return data.nodes }
        var degree: [String: Int] = [:]
        for e in data.edges { degree[e.parent, default: 0] += 1; degree[e.child, default: 0] += 1 }
        return Array(data.nodes.sorted { (degree[$0.id] ?? 0) > (degree[$1.id] ?? 0) }.prefix(Self.maxNodes))
    }
    private var displayEdges: [SessionGraphEdge] {
        let ids = Set(displayNodes.map(\.id))
        return data.edges.filter { ids.contains($0.parent) && ids.contains($0.child) }
    }

    private static let palette: [Color] = [
        .blue, .green, .orange, .purple, .pink, .teal, .red, .indigo, .mint, .cyan, .brown, .yellow,
    ]
    // Deterministic, subtle palette for the classic-graph COMMUNITY ring
    // (weakly-connected components, computed Go-side). Kept muted + distinct
    // from the project fill palette so it reads as a secondary cue; a stroke,
    // not a fill, so the project color still dominates.
    private static let communityPalette: [Color] = [
        .teal, .orange, .purple, .green, .pink, .indigo, .brown, .cyan,
    ]
    private func communityColor(_ n: SessionGraphNode) -> Color {
        guard let c = n.community, c >= 0 else { return .secondary }
        return Self.communityPalette[c % Self.communityPalette.count]
    }
    private var orderedProjects: [String] {
        var seen = Set<String>(); var out: [String] = []
        for n in displayNodes { let p = n.project ?? ""; if !p.isEmpty, !seen.contains(p) { seen.insert(p); out.append(p) } }
        return out.sorted()
    }
    private var colorOf: [String: Color] {
        var m: [String: Color] = [:]
        for (i, p) in orderedProjects.enumerated() { m[p] = Self.palette[i % Self.palette.count] }
        return m
    }
    private var titleOf: [String: String] {
        Dictionary(displayNodes.map { ($0.id, $0.title ?? "(untitled)") }, uniquingKeysWith: { a, _ in a })
    }
    private var projOf: [String: String] {
        Dictionary(displayNodes.map { ($0.id, $0.project ?? "") }, uniquingKeysWith: { a, _ in a })
    }

    var body: some View {
        GeometryReader { geo in
            let refusals = Dictionary(displayNodes.compactMap { node in
                node.resumeTarget.flatMap { target in
                    ownership?.refusal(for: target.session, excluding: target.project).map { (node.id, $0) }
                }
            }, uniquingKeysWith: { first, _ in first })
            ZStack(alignment: .topLeading) {
                Canvas { ctx, _ in
                    for e in displayEdges {
                        guard let a = pos[e.parent], let b = pos[e.child] else { continue }
                        let branch = (e.kind ?? "") == "branch"
                        let handoff = (e.kind ?? "") == "handoff"
                        let lineage = branch || handoff
                        var path = Path(); path.move(to: a); path.addLine(to: b)
                        let op = lineage ? 0.5 : 0.12 + 0.35 * (e.weight ?? 0)
                        let color: Color = handoff ? .purple : (branch ? .accentColor : .secondary)
                        ctx.stroke(path, with: .color(color.opacity(op)),
                                   lineWidth: lineage ? 1.5 : 1)
                    }
                    for n in displayNodes {
                        guard let p = pos[n.id] else { continue }
                        let c = refusals[n.id] == nil ? (colorOf[n.project ?? ""] ?? .gray) : .gray
                        let isHub = n.hub ?? false
                        // Hub nodes (max degree centrality) draw a touch larger so
                        // the graph's connector sessions stand out at a glance.
                        let base: CGFloat = n.root ? 7 : 5.5
                        let r: CGFloat = hover == n.id ? 9 : (isHub ? base + 2 : base)
                        // A soft halo so a bright node reads on the dark canvas.
                        ctx.fill(Path(ellipseIn: CGRect(x: p.x - r - 2, y: p.y - r - 2, width: 2 * r + 4, height: 2 * r + 4)),
                                 with: .color(c.opacity(0.18)))
                        ctx.fill(Path(ellipseIn: CGRect(x: p.x - r, y: p.y - r, width: 2 * r, height: 2 * r)),
                                 with: .color(c))
                        // Community ring: a subtle stroke tinted by the node's
                        // weakly-connected component, so clustered sessions read as
                        // a group without overriding the project fill color.
                        ctx.stroke(Path(ellipseIn: CGRect(x: p.x - r, y: p.y - r, width: 2 * r, height: 2 * r)),
                                   with: .color(communityColor(n).opacity(0.55)), lineWidth: 1.2)
                        // Hub accent ring, on top, so it stays legible over the tint.
                        if isHub {
                            ctx.stroke(Path(ellipseIn: CGRect(x: p.x - r - 3, y: p.y - r - 3, width: 2 * r + 6, height: 2 * r + 6)),
                                       with: .color(Color.accentColor.opacity(0.9)), lineWidth: 1.5)
                        }
                        if hover == n.id {
                            ctx.stroke(Path(ellipseIn: CGRect(x: p.x - r - 2, y: p.y - r - 2, width: 2 * r + 4, height: 2 * r + 4)),
                                       with: .color(.primary), lineWidth: 1)
                        }
                    }
                    // Label each tree's ROOT session next to its node, but only for
                    // a modest graph -- on a dense one the labels would collide, so
                    // there the hover tooltip + legend carry naming instead.
                    if displayNodes.count <= labelCeiling {
                        for n in displayNodes where n.root {
                            guard let p = pos[n.id] else { continue }
                            let label = shortTitle(n.title ?? "")
                            if label.isEmpty { continue }
                            let text = ctx.resolve(Text(label).font(.system(size: 9.5, weight: .medium))
                                .foregroundColor(.secondary))
                            ctx.draw(text, at: CGPoint(x: p.x + 9, y: p.y), anchor: .leading)
                        }
                    }
                }
                if let h = hover, let p = pos[h] {
                    Text("\(titleOf[h] ?? "")  ·  \(projOf[h] ?? "")")
                        .font(.caption2).lineLimit(1)
                        .padding(.horizontal, 6).padding(.vertical, 3)
                        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: Radius.sm))
                        .overlay(RoundedRectangle(cornerRadius: Radius.sm).strokeBorder(.secondary.opacity(0.25)))
                        .fixedSize()
                        .position(x: min(max(p.x, 110), geo.size.width - 110), y: max(p.y - 20, 14))
                        .allowsHitTesting(false)
                }
                if let blockedNode, let blocked = refusals[blockedNode], let p = pos[blockedNode],
                   let goToOwner {
                    HStack(spacing: Space.sm) {
                        Text(blocked.pickerReason).foregroundStyle(.secondary)
                        Button("Go to that tab") { goToOwner(blocked) }
                            .accessibilityLabel("Go to \(blocked.tabName)")
                    }
                    .font(.caption)
                    .padding(Space.sm)
                    .background(.regularMaterial, in: RoundedRectangle(cornerRadius: Radius.sm))
                    .fixedSize()
                    .position(x: min(max(p.x, 125), max(125, geo.size.width - 125)),
                              y: min(p.y + 30, max(20, geo.size.height - 20)))
                }
                if !laidOut {
                    ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
            .contentShape(Rectangle())
            .onContinuousHover(coordinateSpace: .local) { phase in
                switch phase {
                case .active(let loc): hover = nearest(to: loc, maxDist: 16)
                case .ended: hover = nil
                }
            }
            .gesture(SpatialTapGesture(coordinateSpace: .local).onEnded { ev in
                guard let id = nearest(to: ev.location, maxDist: 18),
                      let node = displayNodes.first(where: { $0.id == id }) else {
                    blockedNode = nil
                    return
                }
                if refusals[id] != nil { blockedNode = id }
                else { blockedNode = nil; onSelect(node) }
            })
            .task(id: "\(Int(geo.size.width))x\(Int(geo.size.height))x\(displayNodes.count)") {
                guard geo.size.width > 20, geo.size.height > 20 else { return }
                let nodes = displayNodes, edges = displayEdges, size = geo.size
                // Small graphs (the common case, and the snapshot): settle
                // SYNCHRONOUSLY so the very first paint is already laid out. This
                // removes the detached-task + animation race that could leave an
                // offscreen render (make snapshots) capturing an empty canvas.
                if nodes.count <= 60 {
                    pos = Self.layout(nodes: nodes, edges: edges, size: size)
                    laidOut = true
                    return
                }
                let computed = await Task.detached { Self.layout(nodes: nodes, edges: edges, size: size) }.value
                withAnimation(Motion.animation(.easeOut(duration: 0.45))) { pos = computed }
                laidOut = true
            }
        }
    }

    private func nearest(to loc: CGPoint, maxDist: CGFloat) -> String? {
        var best: String?
        var bestD = maxDist * maxDist
        for (id, p) in pos {
            let dx = p.x - loc.x, dy = p.y - loc.y
            let d = dx * dx + dy * dy
            if d < bestD { bestD = d; best = id }
        }
        return best
    }

    // Fruchterman-Reingold force-directed layout. Pure + deterministic (seeded
    // by index via the golden angle, no RNG), so it's stable across runs and
    // safe to call off the main actor.
    nonisolated static func layout(nodes: [SessionGraphNode], edges: [SessionGraphEdge], size: CGSize) -> [String: CGPoint] {
        let n = nodes.count
        guard n > 0 else { return [:] }
        let idx = Dictionary(nodes.enumerated().map { ($1.id, $0) }, uniquingKeysWith: { first, _ in first })
        let w = Double(size.width), h = Double(size.height)
        let k = (w * h / Double(n)).squareRoot() * 0.62   // ideal edge length
        var px = [Double](repeating: 0, count: n)
        var py = [Double](repeating: 0, count: n)
        for i in 0..<n {
            let ang = Double(i) * 2.399963229728653   // golden angle
            let rad = (Double(i) / Double(n)).squareRoot() * min(w, h) * 0.45
            px[i] = w / 2 + cos(ang) * rad
            py[i] = h / 2 + sin(ang) * rad
        }
        let eIdx: [(Int, Int, Double)] = edges.compactMap {
            guard let a = idx[$0.parent], let b = idx[$0.child] else { return nil }
            return (a, b, $0.weight ?? 0.5)
        }
        var t = w / 10
        let iterations = n > 120 ? 120 : 200
        for _ in 0..<iterations {
            var dx = [Double](repeating: 0, count: n)
            var dy = [Double](repeating: 0, count: n)
            for i in 0..<n {
                for j in (i + 1)..<n {
                    var ddx = px[i] - px[j], ddy = py[i] - py[j]
                    var dist = (ddx * ddx + ddy * ddy).squareRoot()
                    if dist < 0.01 { dist = 0.01; ddx = Double((i % 3) - 1) + 0.5; ddy = 0.5 }
                    let f = k * k / dist
                    let ux = ddx / dist, uy = ddy / dist
                    dx[i] += ux * f; dy[i] += uy * f
                    dx[j] -= ux * f; dy[j] -= uy * f
                }
            }
            for (a, b, wt) in eIdx {
                let ddx = px[a] - px[b], ddy = py[a] - py[b]
                var dist = (ddx * ddx + ddy * ddy).squareRoot()
                if dist < 0.01 { dist = 0.01 }
                let f = (dist * dist / k) * (0.5 + wt)
                let ux = ddx / dist, uy = ddy / dist
                dx[a] -= ux * f; dy[a] -= uy * f
                dx[b] += ux * f; dy[b] += uy * f
            }
            for i in 0..<n {            // gravity pulls toward center (counters
                dx[i] += (w / 2 - px[i]) * 0.06   // repulsion so it doesn't blow
                dy[i] += (h / 2 - py[i]) * 0.06   // out to the walls)
            }
            for i in 0..<n {           // no wall clamp -- let it settle freely,
                let d = (dx[i] * dx[i] + dy[i] * dy[i]).squareRoot()  // then fit
                if d > 0 {
                    let cap = min(d, t)
                    px[i] += dx[i] / d * cap
                    py[i] += dy[i] / d * cap
                }
            }
            t = max(t * 0.95, 1)
        }
        // Normalize the settled bounding box to fill the canvas (centered, with
        // padding) so the graph always uses the space instead of clinging to an
        // arbitrary corner.
        let pad = 24.0
        let minX = px.min() ?? 0, maxX = px.max() ?? w
        let minY = py.min() ?? 0, maxY = py.max() ?? h
        let gw = max(maxX - minX, 1), gh = max(maxY - minY, 1)
        let scale = min((w - 2 * pad) / gw, (h - 2 * pad) / gh)
        let offX = (w - gw * scale) / 2, offY = (h - gh * scale) / 2
        var out: [String: CGPoint] = [:]
        for (i, node) in nodes.enumerated() {
            out[node.id] = CGPoint(x: offX + (px[i] - minX) * scale,
                                   y: offY + (py[i] - minY) * scale)
        }
        return out
    }

    // Legend: project -> color swatches, shared with the host view.
    var legend: [(project: String, color: Color)] {
        orderedProjects.map { ($0, colorOf[$0] ?? .gray) }
    }
}
