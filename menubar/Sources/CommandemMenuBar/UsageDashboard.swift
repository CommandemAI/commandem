import AppKit
import SwiftUI

// The Usage pane's all-agents section: period picker, headline tiles, tokens
// per day (stacked by agent), and one table whose dimension a single control
// switches. Data and every rule about it live in UsageTokens.swift.
//
// Render doctrine (CLAUDE.md "THE RULE"): the only scrolled composition here
// is short and shallow (a few cards and four tiles). The chart is ONE Canvas
// and every table is ONE Text over an AttributedString with link runs, so a
// 250-project list costs a single layout pass, not 250 rows. The load runs in
// `.task` off the main thread, state is assigned only on change, and hover
// state lives in a leaf so a pointer move never re-evaluates the pane.

// MARK: - Agent colours (fixed by entity, never by rank)

/// Provider identity follows the same generated pairs as transcript headers
/// and session badges, independent of series rank. The legend, hover readout
/// and numbers document remain the non-colour identity/value channels.
enum UsagePalette {
    static func color(_ agent: String, dark: Bool) -> Color {
        ProviderIdentityPalette.color(agent, dark: dark)
    }
    static func fill(_ agent: String, dark: Bool, level: ChatColourLevel,
                     palette: TranscriptPalette?, background: NSColor? = nil) -> ProviderIdentityPalette.Fill {
        let resolved = palette ?? TranscriptPalette.current(dark: dark)
        return ProviderIdentityPalette.fill(agent, dark: dark, level: level,
            context: resolved.providerSeeds,
            background: background ?? palette?.background ?? ProviderIdentityPalette.windowGround(dark: dark))
    }
}

extension Color {
    init(usageHex: UInt32) {
        self.init(.sRGB, red: Double((usageHex >> 16) & 0xFF) / 255,
                  green: Double((usageHex >> 8) & 0xFF) / 255,
                  blue: Double(usageHex & 0xFF) / 255, opacity: 1)
    }
}

// MARK: - Dashboard

struct UsageDashboard: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    /// A project to scope everything to (from a project's own Usage link).
    let initialProject: String?
    /// Fixture mode for snapshots and tests: render this load state, run nothing.
    private let fixture: UsageTokens.Load?

    @State private var period: UsageTokens.Period
    @State private var project: String?
    @State private var load: UsageTokens.Load
    @State private var shown: Shown?
    @State private var refreshing = false
    @State private var reload = 0

    /// What the content on screen was read for, so a refetch for another period
    /// holds the previous frame (dimmed) without mislabelling it.
    struct Shown: Equatable {
        let period: UsageTokens.Period
        let project: String?
    }

    init(model: CommandemModel, initialProject: String? = nil,
         initialPeriod: UsageTokens.Period = .week, fixture: UsageTokens.Load? = nil) {
        self.model = model
        self.initialProject = initialProject
        self.fixture = fixture
        _period = State(initialValue: initialPeriod)
        _project = State(initialValue: initialProject)
        _load = State(initialValue: fixture ?? .loading)
        if case .ready? = fixture { _shown = State(initialValue: Shown(period: initialPeriod, project: initialProject)) }
    }

    var body: some View {
        let _ = RenderWatch.tick("UsageDashboard", context: renderContext)
        VStack(alignment: .leading, spacing: Space.md) {
            UsageControls(period: $period, project: $project, load: load, refreshing: refreshing,
                          onRetry: { reload += 1 })
            switch load {
            case .loading:
                UsagePendingCard()
            case .failed(let why):
                UsageFailedCard(message: why) { reload += 1 }
            case .ready(let report, let partial, _):
                let stale = shown.map { $0.period != period || $0.project != project } ?? false
                UsageReadyContent(report: report, period: shown?.period ?? period,
                                  project: shown?.project, partial: partial)
                    .opacity(stale ? 0.55 : 1)
                    .animation(nil, value: stale)
            }
        }
        .providerColourPreference()
        .task(id: "\(period.rawValue)|\(project ?? "")|\(reload)") {
            guard fixture == nil else { return }
            await loadLoop()
        }
    }

    // Read now, then re-read every two minutes while the pane is mounted (the
    // task dies with the view). Nothing is assigned unless it changed.
    private func loadLoop() async {
        let p = period, proj = project
        if let cached = UsageTokens.cachedReport(period: p, project: proj, commandemPath: model.commandemPath) {
            setReady(cached, partial: false, p, proj)
        } else if case .failed = load {
            load = .loading
        }
        // (A previous .ready frame is held, dimmed, while another period reads.)
        while !Task.isCancelled {
            if !refreshing { refreshing = true }
            let result = await UsageTokens.fetch(commandemPath: model.commandemPath, period: p, project: proj) { partial in
                if !Task.isCancelled { setReady(partial, partial: true, p, proj) }
            }
            if Task.isCancelled { return }
            if refreshing { refreshing = false }
            switch result {
            case .success(let r): setReady(r, partial: false, p, proj)
            case .failure(let e):
                if e == .cancelled { return }
                // A failed load is shown as a failure: no number from an earlier
                // read stays on screen as if it were current.
                let next = UsageTokens.Load.failed(e.message)
                if load != next { load = next }
                shown = nil
            }
            try? await Task.sleep(nanoseconds: 120 * 1_000_000_000)
        }
    }

    private func setReady(_ r: UsageTokens.Report, partial: Bool, _ p: UsageTokens.Period, _ proj: String?) {
        var changed = true
        if case .ready(let old, let oldPartial, _) = load, old == r, oldPartial == partial { changed = false }
        if changed { load = .ready(r, partial: partial, at: Date()) }
        let s = Shown(period: p, project: proj)
        if shown != s { shown = s }
    }
}

// MARK: - Controls

struct UsageControls: View {
    @Binding var period: UsageTokens.Period
    @Binding var project: String?
    let load: UsageTokens.Load
    let refreshing: Bool
    let onRetry: () -> Void

    var body: some View {
        HStack(spacing: Space.md) {
            Picker("Period", selection: $period) {
                ForEach(UsageTokens.Period.allCases) { Text($0.label).tag($0) }
            }
            .pickerStyle(.segmented).labelsHidden().frame(width: 300)
            .accessibilityLabel("Period")
            if let project {
                HStack(spacing: 4) {
                    Text("Project: \(project)").font(HomeType.secondary)
                    Button { self.project = nil } label: { Image(systemName: "xmark.circle.fill") }
                        .buttonStyle(.borderless).help("Show every project")
                        .accessibilityLabel("Clear project filter")
                }
                .padding(.horizontal, 8).padding(.vertical, 3)
                .background(Color.secondary.opacity(0.12), in: Capsule())
            }
            Spacer(minLength: 0)
            UsageFreshness(load: load, refreshing: refreshing)
        }
    }
}

/// Freshness, shown once. Its own leaf so the clock text never invalidates a
/// sibling.
struct UsageFreshness: View {
    let load: UsageTokens.Load
    let refreshing: Bool
    var body: some View {
        HStack(spacing: 6) {
            if refreshing { ProgressView().controlSize(.mini) }
            switch load {
            case .ready(_, let partial, let at):
                Text(partial ? "Reading transcripts…" : "Updated \(at.formatted(date: .omitted, time: .shortened))")
            case .loading: Text("Reading transcripts…")
            case .failed: Text("Read failed")
            }
        }
        .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
        .accessibilityElement(children: .combine)
    }
}

// MARK: - States

struct UsagePendingCard: View {
    var body: some View {
        HomeCard("Reading agent archives", systemImage: "tray.full") {
            HStack(spacing: Space.sm) {
                ProgressView().controlSize(.small)
                Text("The first read of every transcript can take a minute. Later reads only re-read what changed.")
                    .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            }
        }
        .accessibilityIdentifier("usage.pending")
    }
}

struct UsageFailedCard: View {
    let message: String
    let onRetry: () -> Void
    var body: some View {
        HomeCard("Usage could not be read", systemImage: "exclamationmark.triangle", tone: .failed, accessory: {
            Button("Retry", action: onRetry).controlSize(.small)
        }, content: {
            Text(message).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                .textSelection(.enabled)
        })
        .accessibilityIdentifier("usage.failed")
    }
}

// MARK: - Ready content

struct UsageReadyContent: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let report: UsageTokens.Report
    let period: UsageTokens.Period
    let project: String?
    let partial: Bool

    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.report == rhs.report && lhs.period == rhs.period && lhs.project == rhs.project && lhs.partial == rhs.partial
    }

    var body: some View {
        let _ = RenderWatch.tick("UsageReadyContent", context: renderContext)
        let archive = report.allAgents
        VStack(alignment: .leading, spacing: Space.md) {
            UsageTileRow(tiles: UsageTiles.make(report))
            if let archive, archive.total?.tokens == 0, (archive.daily ?? []).isEmpty {
                HomeEmptyLine(title: "No recorded archive usage in this period",
                              detail: emptyDetail, systemImage: "tray", tone: .neutral)
            } else {
                UsageChartCard(days: UsageChart.days(archive?.daily ?? [], period: period, tz: archive?.dailyTZ ?? ""),
                               period: period, tz: archive?.dailyTZ ?? "",
                               unavailableReason: UsageChart.numericIssue(archive?.daily)).equatable()
            }
            // Run receipts are independent of agent archives (for example a
            // local worker can have a receipt without a supported archive).
            UsageTableCard(report: report, scoped: project != nil).equatable()
            UsageNoticeList(lines: notices)
            if let basis = UsageNotices.countingBasis(report) {
                Text("Daily bars require a recorded date. Counting basis explains omitted records.")
                    .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                DisclosureGroup("Counting basis") {
                    Text(basis).font(HomeType.secondary).textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .font(HomeType.secondary)
            }
        }
    }

    private var notices: [String] {
        var out = UsageNotices.lines(report)
        if partial { out.insert("Showing what was already cached; the full read is still running.", at: 0) }
        if report.allAgents?.evidence == "unknown" { out.insert("No agent archive could be read.", at: 0) }
        return out
    }

    private var emptyDetail: String { "No agent archive Commandem reads recorded tokens in this period." }
}

struct UsageNoticeList: View, Equatable {
    let lines: [String]
    var body: some View {
        if !lines.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Image(systemName: "info.circle").font(.system(size: 11))
                            .foregroundStyle(HomeType.secondaryColor).accessibilityHidden(true)
                        Text(line).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
            .accessibilityIdentifier("usage.notices")
        }
    }
}

// MARK: - Tiles

struct UsageTileRow: View, Equatable {
    let tiles: [UsageTile]
    // Four equal tiles in one HStack (not a LazyVGrid: a lazy container
    // re-lays out while the pane scrolls, and four tiles never need it).
    var body: some View {
        HStack(alignment: .top, spacing: Space.sm) {
            ForEach(tiles) { t in
                VStack(alignment: .leading, spacing: 3) {
                    Text(t.label).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                        .lineLimit(2).fixedSize(horizontal: false, vertical: true)
                    Text(t.value).font(.system(size: 22, weight: .semibold))
                        .lineLimit(1).minimumScaleFactor(0.6)
                    Text(t.note).font(.system(size: 11)).foregroundStyle(HomeType.secondaryColor)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                .homeCardSurface()
                .accessibilityElement(children: .combine)
                .accessibilityLabel("\(t.label): \(t.value). \(t.note)")
            }
        }
        .fixedSize(horizontal: false, vertical: true)
    }
}

// MARK: - Chart

struct UsageChartCard: View, Equatable {
    let days: [UsageChartDay]
    let period: UsageTokens.Period
    let tz: String
    var unavailableReason: String? = nil
    @State private var numbersOpen = false

    static func == (l: Self, r: Self) -> Bool { l.days == r.days && l.period == r.period && l.tz == r.tz && l.unavailableReason == r.unavailableReason }

    var body: some View {
        let agents = UsageChart.agents(in: days)
        HomeCard("Tokens per day", systemImage: "chart.bar.xaxis") {
            if let unavailableReason {
                Text(unavailableReason).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            } else if agents.isEmpty {
                Text("No tokens in this period.").font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            } else {
                UsageLegend(agents: agents)
                UsageBarChart(days: days, agents: agents)
                    .frame(height: 210)
                DisclosureGroup(isExpanded: $numbersOpen) {
                    Text(UsageNumbersDoc.attributed(days: days, agents: agents))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                } label: {
                    Text("Show the numbers").font(HomeType.secondary)
                }
                .font(HomeType.secondary)
            }
        }
        .providerElevatedFillGround(fallbackOpacity: 0.07)
    }
}

struct UsageLegend: View, Equatable {
    let agents: [String]
    @Environment(\.colorScheme) private var scheme
    @Environment(\.transcriptLook) private var look
    @Environment(\.transcriptPalette) private var providerPalette
    @Environment(\.providerFillGround) private var providerGround
    static func == (l: Self, r: Self) -> Bool { l.agents == r.agents }
    var body: some View {
        let palette = providerPalette ?? TranscriptPalette.current(dark: scheme == .dark)
        let ground = providerGround ?? providerPalette?.background ?? ProviderIdentityPalette.windowGround(dark: scheme == .dark)
        HStack(spacing: Space.md) {
            ForEach(agents, id: \.self) { a in
                HStack(spacing: 5) {
                    RoundedRectangle(cornerRadius: 2).fill(UsagePalette.fill(a, dark: scheme == .dark, level: look.colour, palette: palette, background: ground).style)
                        .frame(width: 10, height: 10)
                    Text(UsageFormat.agent(a)).font(HomeType.secondary)
                        .foregroundStyle(ProviderIdentityPalette.textFill(a, dark: scheme == .dark,
                            level: look.colour, background: ground).style)
                }
                .accessibilityElement(children: .combine)
            }
            Spacer(minLength: 0)
        }
    }
}

/// The chart is one Canvas plus a hover leaf. The Canvas draws bars <= 24pt
/// wide with a 2pt gap between stacked segments, a 4pt rounded data end and a
/// square baseline, hairline solid gridlines and sparse axis labels.
struct UsageBarChart: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let days: [UsageChartDay]
    let agents: [String]
    @State private var hover: Int?
    @Environment(\.colorScheme) private var scheme
    @Environment(\.transcriptLook) private var look
    @Environment(\.transcriptPalette) private var providerPalette
    @Environment(\.providerFillGround) private var providerGround

    static func == (l: Self, r: Self) -> Bool { l.days == r.days && l.agents == r.agents }

    private let leftAxis: CGFloat = 46
    private let bottomAxis: CGFloat = 20
    private let topPad: CGFloat = 10

    var body: some View {
        let palette = providerPalette ?? TranscriptPalette.current(dark: scheme == .dark)
        let ground = providerGround ?? providerPalette?.background ?? ProviderIdentityPalette.windowGround(dark: scheme == .dark)
        let _ = RenderWatch.tick("UsageBarChart", context: renderContext)
        let maxTotal = UsageChart.niceMax(days.map(\.total).max() ?? 0)
        // Prepare once per render/series. The Canvas consumes immutable fills;
        // gradients are prepared per series; no per-bar image or view layer.
        let fills = agents.reduce(into: [String: ProviderIdentityPalette.Fill]()) { result, agent in
            result[agent] = UsagePalette.fill(agent, dark: scheme == .dark,
                                             level: look.colour, palette: palette, background: ground)
        }
        GeometryReader { geo in
            let plotW = max(1, geo.size.width - leftAxis)
            let plotH = max(1, geo.size.height - bottomAxis - topPad)
            ZStack(alignment: .topLeading) {
                Canvas { ctx, size in
                    draw(&ctx, size: size, plotW: plotW, plotH: plotH, maxTotal: maxTotal, fills: fills)
                }
                .accessibilityHidden(true)
                // The hover layer: one transparent surface; the nearest day
                // column is the hit target (full column height, never the thin
                // painted bar).
                Color.clear
                    .contentShape(Rectangle())
                    .onContinuousHover { phase in
                        switch phase {
                        case .active(let p):
                            let idx = Int(((p.x - leftAxis) / plotW) * CGFloat(days.count))
                            let next = (p.x >= leftAxis && idx >= 0 && idx < days.count) ? idx : nil
                            if next != hover { hover = next }
                        case .ended:
                            if hover != nil { hover = nil }
                        }
                    }
                if let i = hover, days.indices.contains(i) {
                    UsageReadout(day: days[i], agents: agents)
                        .offset(x: readoutX(i, plotW: plotW, width: geo.size.width), y: 4)
                        .allowsHitTesting(false)
                }
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(summary)
    }

    private func readoutX(_ i: Int, plotW: CGFloat, width: CGFloat) -> CGFloat {
        let slot = plotW / CGFloat(max(days.count, 1))
        let x = leftAxis + slot * (CGFloat(i) + 0.5)
        let w: CGFloat = 168
        return x + 12 + w > width ? max(leftAxis, x - 12 - w) : x + 12
    }

    private var summary: String {
        guard let first = days.first, let last = days.last else { return "No data" }
        let total = days.reduce(Int64(0)) { $0 + $1.total }
        return "Tokens per day from \(first.label) to \(last.label), \(UsageFormat.tokens(total)) in all. The same numbers are listed under Show the numbers."
    }

    private func draw(_ ctx: inout GraphicsContext, size: CGSize, plotW: CGFloat, plotH: CGFloat, maxTotal: Int64,
                      fills: [String: ProviderIdentityPalette.Fill]) {
        let dark = scheme == .dark
        let grid = Color(usageHex: dark ? 0x2C2C2A : 0xE1E0D9)
        let axis = Color(usageHex: dark ? 0x383835 : 0xC3C2B7)
        let muted = Color(usageHex: 0x898781)
        // Gridlines (hairline, solid): baseline, half, top.
        for frac in [0.0, 0.5, 1.0] {
            let y = topPad + plotH - plotH * frac
            var line = Path(); line.move(to: CGPoint(x: leftAxis, y: y)); line.addLine(to: CGPoint(x: leftAxis + plotW, y: y))
            ctx.stroke(line, with: .color(frac == 0 ? axis : grid), lineWidth: 1)
            let label = Text(UsageFormat.tokens(Int64(Double(maxTotal) * frac))).font(.system(size: 10)).foregroundStyle(muted)
            ctx.draw(ctx.resolve(label), at: CGPoint(x: leftAxis - 6, y: y), anchor: .trailing)
        }
        let n = max(days.count, 1)
        let slot = plotW / CGFloat(n)
        let bar = min(24, max(2, slot * 0.72))
        let gap: CGFloat = 2
        for (i, d) in days.enumerated() {
            let cx = leftAxis + slot * (CGFloat(i) + 0.5)
            var y = topPad + plotH
            let present = agents.filter { (d.perAgent[$0] ?? 0) > 0 }
            for (k, a) in present.enumerated() {
                let v = d.perAgent[a] ?? 0
                let h = max(1, plotH * CGFloat(Double(v) / Double(maxTotal)))
                let top = y - h
                let isTop = k == present.count - 1
                let seg = CGRect(x: cx - bar / 2, y: top, width: bar, height: max(1, h - (k > 0 ? gap : 0)))
                let r: CGFloat = isTop ? min(4, seg.height) : 0
                let shape = UnevenRoundedRectangle(topLeadingRadius: r, bottomLeadingRadius: 0,
                                                   bottomTrailingRadius: 0, topTrailingRadius: r)
                let fill = fills[a] ?? .neutral
                var segmentContext = ctx
                if hover == i { segmentContext.opacity *= 0.78 }
                segmentContext.fill(shape.path(in: seg), with: fill.shading(in: seg))
                y = top
            }
        }
        // X labels: first, last and a few between; never every bar.
        let labelEvery = max(1, Int(ceil(Double(n) / 6)))
        for (i, d) in days.enumerated() where i % labelEvery == 0 || (i == n - 1 && (n - 1) % labelEvery >= max(2, labelEvery / 2)) {
            let t = Text(d.label).font(.system(size: 10)).foregroundStyle(muted)
            let x = leftAxis + slot * (CGFloat(i) + 0.5)
            ctx.draw(ctx.resolve(t), at: CGPoint(x: min(max(x, leftAxis + 14), leftAxis + plotW - 14), y: topPad + plotH + 11), anchor: .center)
        }
    }
}

/// Values lead, the agent name follows, a short line-key marks the series.
struct UsageReadout: View {
    @Environment(\.renderContext) private var renderContext
    let day: UsageChartDay
    let agents: [String]
    @Environment(\.colorScheme) private var scheme
    @Environment(\.transcriptLook) private var look
    @Environment(\.transcriptPalette) private var providerPalette
    @Environment(\.providerFillGround) private var providerGround
    var body: some View {
        let palette = providerPalette ?? TranscriptPalette.current(dark: scheme == .dark)
        let ground = providerGround ?? providerPalette?.background ?? ProviderIdentityPalette.windowGround(dark: scheme == .dark)
        let _ = RenderWatch.tick("UsageReadout", context: renderContext)
        VStack(alignment: .leading, spacing: 3) {
            Text(day.label).font(.system(size: 11, weight: .semibold))
            ForEach(agents.filter { (day.perAgent[$0] ?? 0) > 0 }, id: \.self) { a in
                HStack(spacing: 6) {
                    Rectangle().fill(UsagePalette.fill(a, dark: scheme == .dark, level: look.colour, palette: palette, background: ground).style).frame(width: 10, height: 2)
                    Text(UsageFormat.tokens(day.perAgent[a] ?? 0)).font(.system(size: 11, weight: .semibold).monospacedDigit())
                    Text(UsageFormat.agent(a)).font(.system(size: 11))
                        .foregroundStyle(ProviderIdentityPalette.textFill(a, dark: scheme == .dark,
                            level: look.colour, background: ground, normal: HomeType.secondaryColor).style)
                }
            }
            if day.total == 0 {
                Text("No tokens").font(.system(size: 11)).foregroundStyle(HomeType.secondaryColor)
            } else {
                HStack(spacing: 6) {
                    Text(UsageFormat.tokens(day.total)).font(.system(size: 11, weight: .semibold).monospacedDigit())
                    Text("total").font(.system(size: 11)).foregroundStyle(HomeType.secondaryColor)
                }
            }
        }
        .padding(8)
        .frame(width: 168, alignment: .leading)
        .background {
            // A gradient text contrast claim needs an actual ground. Keep the
            // existing hover bounds and material for all other readouts.
            if look.colour != .off && agents.contains("gemini") {
                RoundedRectangle(cornerRadius: Radius.sm).fill(Color(nsColor: ground))
            } else {
                RoundedRectangle(cornerRadius: Radius.sm).fill(.regularMaterial)
            }
        }
        .overlay(RoundedRectangle(cornerRadius: Radius.sm).strokeBorder(Color.secondary.opacity(0.2), lineWidth: 1))
    }
}

enum UsageNumbersDoc {
    /// The chart's table-view twin: one monospaced document, one line per day.
    static func attributed(days: [UsageChartDay], agents: [String]) -> AttributedString {
        var out = AttributedString()
        func add(_ s: String, secondary: Bool = false) {
            var a = AttributedString(s + "\n")
            a.font = .system(size: 11, design: .monospaced)
            if secondary { a.foregroundColor = Color.primary.opacity(0.62) }
            out += a
        }
        var head = "Day".padding(toLength: 16, withPad: " ", startingAt: 0)
        for a in agents { head += UsageFormat.agent(a).leftPad(10) }
        head += "Total".leftPad(10)
        add(head, secondary: true)
        for d in days {
            var line = d.label.padding(toLength: 16, withPad: " ", startingAt: 0)
            for a in agents { line += (d.perAgent[a] ?? 0 > 0 ? UsageFormat.tokens(d.perAgent[a] ?? 0) : "-").leftPad(10) }
            line += UsageFormat.tokens(d.total).leftPad(10)
            add(line)
        }
        return out
    }
}

extension String {
    func leftPad(_ width: Int) -> String {
        count >= width ? self : String(repeating: " ", count: width - count) + self
    }
    func clipped(_ width: Int) -> String {
        if count <= width { return padding(toLength: width, withPad: " ", startingAt: 0) }
        return String(prefix(width - 1)) + "…"
    }
}

// MARK: - Table

struct UsageTableCard: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let report: UsageTokens.Report
    let scoped: Bool
    @State private var dimension: UsageDimension = .project
    @State private var sort: UsageSort = .tokens
    @State private var descending = true
    @State private var showAll = false

    static func == (l: Self, r: Self) -> Bool { l.report == r.report && l.scoped == r.scoped }
    static let topN = 8
    /// A hard bound on the document: more than this is never laid out.
    static let docCap = 300

    private var dimensions: [UsageDimension] {
        scoped ? UsageDimension.allCases.filter { $0 != .project } : UsageDimension.allCases
    }

    var body: some View {
        let _ = RenderWatch.tick("UsageTableCard", context: renderContext)
        let dim = dimensions.contains(dimension) ? dimension : (dimensions.first ?? .model)
        let all = UsageTable.sorted(UsageTable.rows(dim, report: report), by: sort, descending: descending)
        let rows = showAll ? Array(all.prefix(Self.docCap)) : Array(all.prefix(Self.topN))
        HomeCard("Where it went", systemImage: "list.number", accessory: {
            HStack(spacing: Space.sm) {
                Picker("By", selection: Binding(get: { dim }, set: { dimension = $0; showAll = false })) {
                    ForEach(dimensions) { Text($0.label).tag($0) }
                }
                .pickerStyle(.menu).labelsHidden().frame(width: 150)
                .accessibilityLabel("Break down by")
                Picker("Sort", selection: $sort) {
                    ForEach(UsageSort.allCases) { Text($0.label).tag($0) }
                }
                .pickerStyle(.menu).labelsHidden().frame(width: 120)
                .accessibilityLabel("Sort by")
                Button { descending.toggle() } label: {
                    Image(systemName: descending ? "arrow.down" : "arrow.up")
                }
                .buttonStyle(.borderless).help(descending ? "Largest first" : "Smallest first")
                .accessibilityLabel(descending ? "Largest first" : "Smallest first")
            }
        }, content: {
            if all.isEmpty {
                Text(emptyText(dim)).font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
            } else {
                ScrollView(.horizontal) {
                    Text(UsageTableDoc.attributed(rows: rows, dimension: dim))
                        .textSelection(.enabled)
                        .tint(Color.primary)
                        .fixedSize(horizontal: true, vertical: true)
                        .padding(.bottom, 6)
                }
                HStack {
                    if all.count > Self.topN {
                        Button(showAll ? "Show top \(Self.topN)" : "Show all \(all.count)") { showAll.toggle() }
                            .controlSize(.small)
                    }
                    if showAll, all.count > Self.docCap {
                        Text("Showing the first \(Self.docCap) of \(all.count).")
                            .font(HomeType.secondary).foregroundStyle(HomeType.secondaryColor)
                    }
                    Spacer(minLength: 0)
                }
                Text(basisNote(dim)).font(.system(size: 11)).foregroundStyle(HomeType.secondaryColor)
                    .fixedSize(horizontal: false, vertical: true)
            }
        })
    }

    private func emptyText(_ dim: UsageDimension) -> String {
        switch dim {
        case .mission, .run:
            guard let r = report.receipts, r.evidence == "reported", !r.truncated else {
                return "Complete run receipts could not be read. These rows cannot establish a complete count."
            }
            return "No run receipts reported for this period. Only runs Commandem dispatched leave one."
        default:
            return "No archive rows reported for this period."
        }
    }

    private func basisNote(_ dim: UsageDimension) -> String {
        if dim.fromReceipts {
            return "Run tokens are the provider-reported input and output, with no cache split, so they are not comparable with the all-agents total. A run that reported nothing shows unknown. Runs not tied to a Mission are grouped, never guessed."
        }
        return "Cost is a Claude list-price estimate; Codex and Gemini dollars are unknown."
    }
}

enum UsageTableDoc {
    static let nameWidth = 26

    static func attributed(rows: [UsageRow], dimension: UsageDimension) -> AttributedString {
        let mono = Font.system(size: 12, design: .monospaced)
        var out = AttributedString()
        func add(_ s: String, link: URL? = nil, dim: Bool = false) {
            var a = AttributedString(s)
            a.font = mono
            if dim { a.foregroundColor = Color.primary.opacity(0.62) }
            if let link { a.link = link; a.underlineStyle = .single }
            out += a
        }
        add(dimension.label.uppercased().clipped(nameWidth) + "  " + "TOKENS".leftPad(8) + "  " + "CACHE".leftPad(6)
            + "  " + "COST".leftPad(9) + "  DETAIL\n", dim: true)
        for r in rows {
            // Only the visible name is the link; the padding after it is not
            // underlined.
            let shown = r.name.clipped(nameWidth)
            let trimmed = String(shown.reversed().drop(while: { $0 == " " }).reversed())
            add(trimmed, link: r.destination)
            add(String(repeating: " ", count: shown.count - trimmed.count))
            let tokens = r.tokens.map(UsageFormat.tokens) ?? "unknown"
            let cache = r.cacheShare.map(UsageFormat.percent) ?? "n/a"
            let cost = r.cost.map(UsageFormat.dollars) ?? "unknown"
            add("  " + tokens.leftPad(8) + "  " + cache.leftPad(6) + "  " + cost.leftPad(9) + "  ")
            add((r.subtitle.isEmpty ? r.detail : r.subtitle + " · " + r.detail) + "\n", dim: true)
        }
        return out
    }
}
