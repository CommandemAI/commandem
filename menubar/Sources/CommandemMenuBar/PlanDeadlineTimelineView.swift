import SwiftUI

// PlanDeadlineTimelineView is Plan's Timeline mode as an accountability view
// (Mission m-3dcd3ddc). Each dated Mission or Campaign shows its planned bar,
// when it actually landed, when its check was seen to pass, and its deadline,
// colored by PlanDeadline.State. Undated Missions that landed get a compact
// "Recently landed" lane so the view is never empty for a fleet where almost
// no Mission has a date.
//
// Render rules (docs/render-performance.md): the snapshot is computed off the
// body (the host memoizes it on card change); rows are capped
// (PlanDeadline.rowCap, landingCap) inside one LazyVStack, and each row's
// track is one Canvas, so a crowded scope draws a bounded number of cheap
// layers. No subprocess, file read or preference write happens here.
struct PlanDeadlineTimelineView: View {
    @Environment(\.renderContext) private var renderContext
    let timeline: PlanDeadline.Timeline
    let selectedID: String?
    let onSelect: (String) -> Void

    static let titleWidth: CGFloat = 220
    static let rowHeight: CGFloat = 34

    var body: some View {
        let _ = RenderWatch.tick("PlanDeadlineTimelineView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            header
            Divider().opacity(0.4)
            if timeline.isEmpty {
                ContentUnavailableCompat(
                    title: "No deadlines or landings in this scope",
                    systemImage: "calendar.badge.clock",
                    description: "Set a due date on a Mission or Campaign in its details. Landed work appears here once a commit names its Mission.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .padding(.vertical, Space.lg)
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        if let start = timeline.windowStart, let end = timeline.windowEnd, !timeline.rows.isEmpty {
                            axis(start: start, end: end)
                            ForEach(timeline.rows) { row in
                                rowView(row, start: start, end: end)
                            }
                            if timeline.hiddenRows > 0 {
                                footnote("\(timeline.hiddenRows) more dated, not drawn. Narrow the scope to see them.")
                            }
                        }
                        if !timeline.recentlyLanded.isEmpty {
                            sectionTitle("RECENTLY LANDED", detail: "no deadline or planned dates")
                            ForEach(timeline.recentlyLanded) { landing in
                                landingRow(landing)
                            }
                            if timeline.hiddenLandings > 0 {
                                footnote("\(timeline.hiddenLandings) more landed earlier.")
                            }
                        }
                        if timeline.undatedCount > 0 {
                            footnote("\(timeline.undatedCount) undated, not landed: not on the Timeline.")
                        }
                    }
                    .padding(.bottom, Space.md)
                }
            }
        }
        .themedSurface(.base, fallback: Color.clear)
    }

    // MARK: Header

    private var header: some View {
        let c = timeline.counts
        return HStack(spacing: Space.sm) {
            stateChip(.late, c.late)
            stateChip(.atRisk, c.atRisk)
            stateChip(.onTrack, c.onTrack)
            if c.doneLate > 0 { stateChip(.doneLate, c.doneLate) }
            stateChip(.upcoming, c.upcoming)
            Spacer(minLength: Space.sm)
            legend
        }
        .padding(.horizontal, Space.md).padding(.vertical, Space.sm)
        .themedSurface(.surface, fallback: Color.secondary.opacity(0.06))
    }

    private func stateChip(_ state: PlanDeadline.State, _ count: Int) -> some View {
        HStack(spacing: 5) {
            Circle().fill(Self.color(state)).frame(width: 7, height: 7)
            Text("\(count)").font(.callout.monospacedDigit().weight(.semibold))
            Text(state.label).font(.caption).foregroundStyle(.secondary)
        }
        .padding(.horizontal, 9).padding(.vertical, 4)
        .background(Self.color(state).opacity(count > 0 ? 0.14 : 0.05), in: Capsule())
        .opacity(count > 0 ? 1 : 0.6)
        .accessibilityElement(children: .combine)
    }

    private var legend: some View {
        HStack(spacing: Space.sm) {
            legendItem("Planned") { RoundedRectangle(cornerRadius: 2).fill(Color.secondary.opacity(0.28)).frame(width: 14, height: 6) }
            legendItem("Landed") { Circle().fill(Color.primary.opacity(0.8)).frame(width: 7, height: 7) }
            legendItem("Checked") { Image(systemName: "checkmark.seal.fill").font(.system(size: 9)) }
            legendItem("Deadline") { Rectangle().fill(Color.secondary).frame(width: 2, height: 10) }
        }
        .font(.caption2).foregroundStyle(.secondary)
    }

    private func legendItem<S: View>(_ label: String, @ViewBuilder swatch: () -> S) -> some View {
        HStack(spacing: 4) { swatch(); Text(label) }
    }

    // MARK: Dated rows

    private func axis(start: Date, end: Date) -> some View {
        HStack(spacing: 0) {
            Text("DUE · PLANNED").font(.caption2.weight(.semibold)).foregroundStyle(.tertiary)
                .frame(width: Self.titleWidth, alignment: .leading)
            HStack {
                Text(Self.day(start))
                Spacer()
                Text(Self.day(start.addingTimeInterval(end.timeIntervalSince(start) / 2)))
                Spacer()
                Text(Self.day(end.addingTimeInterval(-1)))
            }
            .font(.caption2.monospacedDigit()).foregroundStyle(.secondary)
        }
        .padding(.horizontal, Space.md).padding(.top, Space.sm).padding(.bottom, 4)
    }

    private func rowView(_ row: PlanDeadline.Row, start: Date, end: Date) -> some View {
        let selected = row.missionKey != nil && row.missionKey == selectedID
        let content = HStack(spacing: 0) {
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: 5) {
                    if row.kind == .campaign {
                        Image(systemName: "flag.fill").font(.system(size: 9)).foregroundStyle(.secondary)
                    }
                    Text(row.title).font(row.kind == .campaign ? .callout.weight(.semibold) : .callout)
                        .lineLimit(1)
                }
                HStack(spacing: 4) {
                    Text(row.ref).font(.caption2.monospaced())
                    Text("·")
                    Text(row.state.label).foregroundStyle(Self.color(row.state))
                    if row.deadlineInherited { Text("· Campaign due") }
                }
                .font(.caption2).foregroundStyle(.secondary).lineLimit(1)
            }
            .frame(width: Self.titleWidth - Space.sm, alignment: .leading)
            .padding(.trailing, Space.sm)
            Canvas { ctx, size in
                Self.drawTrack(ctx, size: size, row: row, start: start, end: end, now: timeline.now)
            }
            .frame(height: Self.rowHeight - 8)
            .help(Self.helpText(row))
        }
        .padding(.horizontal, Space.md).frame(height: Self.rowHeight)
        .contentShape(Rectangle())
        .background(selected ? Color.accentColor.opacity(0.14) : Color.clear)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(row.title), \(row.state.label). \(Self.helpText(row))")

        return Group {
            if let key = row.missionKey {
                Button { onSelect(key) } label: { content }.buttonStyle(.plain)
            } else {
                content
            }
        }
    }

    /// One Canvas per row: track, planned bar, today line, deadline line,
    /// landed dot and check mark. Positions are clamped into the track.
    static func drawTrack(_ ctx: GraphicsContext, size: CGSize, row: PlanDeadline.Row,
                          start: Date, end: Date, now: Date) {
        let span = max(1, end.timeIntervalSince(start))
        func x(_ d: Date) -> CGFloat {
            CGFloat(min(1, max(0, d.timeIntervalSince(start) / span))) * size.width
        }
        let mid = size.height / 2
        let tint = color(row.state)

        ctx.fill(Path(CGRect(x: 0, y: mid - 0.5, width: size.width, height: 1)),
                 with: .color(.secondary.opacity(0.14)))

        if let ps = row.plannedStart ?? row.plannedEnd, let pe = row.plannedEnd ?? row.plannedStart {
            let endDay = pe.addingTimeInterval(86_400)
            let rect = CGRect(x: x(ps), y: mid - 5, width: max(6, x(endDay) - x(ps)), height: 10)
            ctx.fill(Path(roundedRect: rect, cornerRadius: 3), with: .color(.secondary.opacity(0.28)))
        }

        if let landed = row.landedAt {
            let lx = x(landed)
            if let ps = row.plannedStart, ps < landed {
                ctx.fill(Path(CGRect(x: x(ps), y: mid - 1, width: max(0, lx - x(ps)), height: 2)),
                         with: .color(tint.opacity(0.55)))
            }
            ctx.fill(Path(ellipseIn: CGRect(x: lx - 4, y: mid - 4, width: 8, height: 8)), with: .color(tint))
            ctx.stroke(Path(ellipseIn: CGRect(x: lx - 4, y: mid - 4, width: 8, height: 8)),
                       with: .color(.primary.opacity(0.35)), lineWidth: 0.8)
        }

        if row.checked, let checked = row.checkedAt {
            let cx = x(checked)
            var diamond = Path()
            diamond.move(to: CGPoint(x: cx, y: mid - 9))
            diamond.addLine(to: CGPoint(x: cx + 4, y: mid - 5))
            diamond.addLine(to: CGPoint(x: cx, y: mid - 1))
            diamond.addLine(to: CGPoint(x: cx - 4, y: mid - 5))
            diamond.closeSubpath()
            ctx.fill(diamond, with: .color(StatusPalette.good))
        }

        if let deadline = row.deadline {
            let dx = x(deadline.addingTimeInterval(86_400)) - 1
            ctx.fill(Path(CGRect(x: dx - 1, y: 2, width: 2.5, height: size.height - 4)), with: .color(tint))
            if row.deadlineInherited {
                ctx.fill(Path(CGRect(x: dx - 5, y: 2, width: 9, height: 1.5)), with: .color(tint))
            }
        }

        let tx = x(now)
        var today = Path()
        today.move(to: CGPoint(x: tx, y: 0))
        today.addLine(to: CGPoint(x: tx, y: size.height))
        ctx.stroke(today, with: .color(.accentColor.opacity(0.55)),
                   style: StrokeStyle(lineWidth: 1, dash: [2, 3]))
    }

    // MARK: Recently landed

    private func landingRow(_ landing: PlanDeadline.Landing) -> some View {
        Button { onSelect(landing.missionKey) } label: {
            HStack(spacing: Space.sm) {
                Text(Self.day(landing.landedAt))
                    .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                    .frame(width: 56, alignment: .leading)
                Image(systemName: landing.checked ? "checkmark.seal.fill" : "circle.fill")
                    .font(.system(size: landing.checked ? 10 : 6))
                    .foregroundStyle(landing.checked ? StatusPalette.good : Color.secondary)
                    .frame(width: 12)
                Text(landing.ref).font(.caption2.monospaced()).foregroundStyle(.secondary)
                Text(landing.title).font(.callout).lineLimit(1)
                Spacer(minLength: Space.sm)
                Text(landing.checked ? "Checked" : "Not checked")
                    .font(.caption2).foregroundStyle(landing.checked ? StatusPalette.good : Color.secondary)
            }
            .padding(.horizontal, Space.md).padding(.vertical, 5)
            .contentShape(Rectangle())
            .background(landing.missionKey == selectedID ? Color.accentColor.opacity(0.14) : Color.clear)
        }
        .buttonStyle(.plain)
    }

    private func sectionTitle(_ title: String, detail: String) -> some View {
        HStack(spacing: 6) {
            Text(title).font(.caption2.weight(.semibold)).foregroundStyle(.secondary)
            Text(detail).font(.caption2).foregroundStyle(.tertiary)
        }
        .padding(.horizontal, Space.md).padding(.top, Space.md).padding(.bottom, 4)
    }

    private func footnote(_ text: String) -> some View {
        Text(text).font(.caption2).foregroundStyle(.tertiary)
            .padding(.horizontal, Space.md).padding(.vertical, 6)
    }

    // MARK: Formatting

    static func color(_ state: PlanDeadline.State) -> Color {
        switch state {
        case .onTrack: return StatusPalette.good
        case .atRisk: return StatusPalette.warn
        case .late: return StatusPalette.bad
        case .doneLate: return StatusPalette.bad.opacity(0.65)
        case .upcoming: return StatusPalette.info
        case .noDeadline: return .secondary
        }
    }

    static func helpText(_ row: PlanDeadline.Row) -> String {
        var parts: [String] = []
        if let d = row.deadline { parts.append("Due \(day(d))" + (row.deadlineInherited ? " (from its Campaign)" : "")) }
        if let s = row.plannedStart ?? row.plannedEnd, let e = row.plannedEnd ?? row.plannedStart {
            parts.append(s == e ? "planned \(day(s))" : "planned \(day(s)) to \(day(e))")
        }
        if let l = row.landedAt { parts.append("landed \(day(l))") }
        else if row.landed { parts.append("landed, time not recorded") }
        else { parts.append("not landed") }
        if row.checked { parts.append(row.checkedAt.map { "checked \(day($0))" } ?? "checked, time not recorded") }
        else { parts.append("not checked") }
        return parts.joined(separator: "; ")
    }

    static func day(_ date: Date) -> String { dayFormatter.string(from: date) }

    private static let dayFormatter: DateFormatter = {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "MMM d"
        return f
    }()
}
