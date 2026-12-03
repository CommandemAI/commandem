import AppKit
import SwiftUI

// MonitorView is the fleet-wide operational workspace. It renders the computed
// `commandem observe --json` projection; runs, receipts, health, approvals, and
// notifications remain canonical in their existing stores.
struct MonitorView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    var previewSnapshot: CommandemMonitor.Snapshot? = nil
    var previewSelectedID: String? = nil
    var initialScope: CommandemMonitor.Scope? = nil
    /// Bumped by the window on every request to open Monitor. A change applies
    /// `initialScope` to the already-mounted view (its `.task` ran once, at
    /// mount); the filter text and quick filter are left alone.
    var scopeRequest: Int = 0
    /// Set when hosted as a main-window work pane (a stable reference, not a
    /// closure: see WorkPaneHost). The chrome then owns the title and Done.
    var paneHost: WorkPaneHost? = nil
    @Environment(\.dismiss) private var dismiss

    private var inPane: Bool { paneHost != nil }
    private func close() { if let paneHost { paneHost.close() } else { dismiss() } }
    /// Scope rail (172) + a usable table + the inspector (310) need this much;
    /// a narrower pane scrolls horizontally rather than clipping.
    static let paneMinContentWidth: CGFloat = 900

    @State private var paneGeneration: Int? = nil
    @State private var snapshot: CommandemMonitor.Snapshot?
    @State private var loading = true
    @State private var lastError: String?
    @State private var selectedID: String?
    @State private var searchText = ""
    @State private var committedQuery = ""
    @State private var projection = SignalsProjection()
    @State private var signalDocument = SignalsDoc.Document()
    @State private var pageStart = 0
    @State private var quickFilterRaw = ""
    @State private var pendingAction: CommandemMonitor.ActionPlan?
    @State private var actionInFlight: String?
    @State private var actionOutcome: MonitorActionOutcome?
    @State private var rerouteSignal: CommandemMonitor.Signal?
    // @State seeded from (and written back to) the same defaults key rather than
    // @AppStorage: an @AppStorage in a body subscribes it to EVERY defaults
    // write, and this view now lives in the main window.
    @State private var scopeRaw = TestPrefsOverride.defaults.string(forKey: "commandem.monitor.scope")
        ?? CommandemMonitor.Scope.all.rawValue

    private var scope: CommandemMonitor.Scope {
        CommandemMonitor.Scope(rawValue: scopeRaw) ?? .all
    }
    private var quickFilter: CommandemMonitor.QuickFilter? {
        CommandemMonitor.QuickFilter(rawValue: quickFilterRaw)
    }
    private var allSignals: [CommandemMonitor.Signal] { snapshot?.signals ?? [] }
    private var visibleSignals: [CommandemMonitor.Signal] { projection.visible }
    private var selectedSignal: CommandemMonitor.Signal? {
        guard let selectedID else { return nil }
        return allSignals.first { $0.id == selectedID }
    }
    private var counts: CommandemMonitor.OperationalCounts {
        projection.counts
    }
    private var sourceErrors: [(String, String)] {
        (snapshot?.sources ?? [:]).compactMap { name, status in
            status.error.map { (name, $0) }
        }.sorted { $0.0 < $1.0 }
    }
    private var staleSources: [String] {
        (snapshot?.sources ?? [:]).compactMap { name, status in
            guard status.error == nil,
                  let deadline = ISODateCache.parse(status.freshUntil), deadline < Date() else { return nil }
            return name
        }.sorted()
    }

    private func sourceHealth(_ snapshot: CommandemMonitor.Snapshot) -> CommandemMonitor.SourceHealth? {
        CommandemMonitor.sourceHealth(errors: sourceErrors, staleSources: staleSources,
                                      generatedAt: snapshot.generatedAt, title: sourceTitle)
    }

    var body: some View {
        let _ = RenderWatch.tick("MonitorView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            header
            operationalStrip
            sourceLine
            sourceHealthLine
            actionOutcomeLine
            Divider()
            if let lastError, snapshot == nil {
                ContentUnavailableCompat(
                    title: "\(ProductWorkspace.monitor.title) unavailable",
                    systemImage: "exclamationmark.triangle",
                    description: lastError) {
                        Button("Retry") { Task { await refresh() } }
                    }
            } else if loading && snapshot == nil {
                ProgressView("Collecting operational signals…")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if allSignals.isEmpty, let snapshot, snapshot.droppedSignals > 0 {
                // Nothing readable but rows were dropped: a failed read, not "no signals".
                ContentUnavailableCompat(
                    title: "\(ProductWorkspace.monitor.title) could not read its signals",
                    systemImage: "exclamationmark.triangle",
                    description: CommandemMonitor.unreadableNotice(dropped: snapshot.droppedSignals, readable: 0)?.text
                        ?? "Signals could not be read.") {
                        Button("Retry") { Task { await refresh() } }
                    }
            } else if allSignals.isEmpty {
                ContentUnavailableCompat(
                    title: "No operational signals",
                    systemImage: "antenna.radiowaves.left.and.right",
                    description: "\(ProductWorkspace.monitor.title) found no runs, services, health findings, notifications, capacity, or receipts.")
            } else {
                workRow.paneHorizontallyScrollable(minWidth: Self.paneMinContentWidth, enabled: inPane)
            }
        }
        .frame(minWidth: inPane ? nil : 980, idealWidth: inPane ? nil : 1180,
               maxWidth: inPane ? .infinity : nil,
               minHeight: inPane ? nil : 570, idealHeight: inPane ? nil : 680,
               maxHeight: inPane ? .infinity : nil)
        .task {
            if let initialScope { scopeRaw = initialScope.rawValue }
            if let previewSnapshot {
                snapshot = previewSnapshot
                // The visual contract exercises the densest guarded-action
                // state (approval/deny/open), not only a passive source link.
                selectedID = previewSelectedID
                    ?? previewSnapshot.signals.first(where: { $0.actions.count >= 3 })?.id
                    ?? previewSnapshot.signals.first?.id
                loading = false
                rebuildProjection()
                return
            }
            if let streamed = model.monitorSnapshot {
                snapshot = streamed; loading = false
                selectedID = streamed.signals.first?.id
                rebuildProjection()
            } else {
                await refresh()
            }
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 30_000_000_000)
                if Task.isCancelled { break }
                await refresh()
            }
        }
        .onChange(of: scopeRequest) { _ in
            if let initialScope { scopeRaw = initialScope.rawValue }
        }
        .onChange(of: scopeRaw) { _ in
            TestPrefsOverride.defaults.set(scopeRaw, forKey: "commandem.monitor.scope")
            rebuildProjection()
        }
        .onAppear {
            paneGeneration = paneHost?.claimMount()
            // Esc clears the filter first; the next Esc closes the pane.
            paneHost?.escapeConsumer = {
                guard !searchText.isEmpty else { return false }
                searchText = ""
                return true
            }
        }
        .onDisappear { paneHost?.reset(generation: paneGeneration) }
        .onChange(of: quickFilterRaw) { _ in rebuildProjection() }
        .onChange(of: selectedID) { _ in rebuildDocument() }
        .onChange(of: model.monitorSnapshot) { streamed in
            guard previewSnapshot == nil, let streamed, streamed != snapshot else { return }
            snapshot = streamed; loading = false; lastError = nil
            rebuildProjection()
            if selectedID == nil { selectedID = streamed.signals.first?.id }
        }
        .task(id: searchText) {
            do { try await Task.sleep(nanoseconds: 250_000_000) } catch { return }
            guard committedQuery != searchText else { return }
            committedQuery = searchText
            rebuildProjection()
        }
        .alert(item: $pendingAction) { plan in
            Alert(
                title: Text(plan.confirmationTitle),
                message: Text(plan.detail + "\n\nTarget: " + plan.target),
                primaryButton: plan.destructive
                    ? .destructive(Text(plan.title)) { Task { await execute(plan) } }
                    : .default(Text(plan.title)) { Task { await execute(plan) } },
                secondaryButton: .cancel())
        }
        .sheet(item: $rerouteSignal) { signal in
            MonitorRerouteSheet(model: model, signal: signal) { outcome in
                actionOutcome = outcome
                Task { await refresh() }
            }
        }
    }

    private var workRow: some View {
        HStack(spacing: 0) {
            scopeRail
            Divider()
            signalTable
            if let selectedSignal {
                Divider()
                inspector(selectedSignal)
            }
        }
    }

    @ViewBuilder private var sourceHealthLine: some View {
        if let snapshot,
           let notice = CommandemMonitor.unreadableNotice(dropped: snapshot.droppedSignals,
                                                          readable: snapshot.signals.count) {
            monitorBanner(
                icon: notice.failed ? "xmark.octagon.fill" : "exclamationmark.triangle.fill",
                message: notice.text,
                color: notice.failed ? StatusPalette.bad : StatusPalette.warn)
        }
        if let lastError, snapshot != nil {
            monitorBanner(
                icon: "arrow.triangle.2.circlepath.circle.fill",
                message: "Refresh failed. Showing the last successful snapshot. \(lastError)",
                color: StatusPalette.warn)
        } else if let snapshot, let health = sourceHealth(snapshot) {
            monitorBanner(
                icon: sourceErrors.isEmpty ? "clock.arrow.circlepath" : "exclamationmark.triangle.fill",
                message: health.banner,
                color: sourceErrors.isEmpty ? .secondary : StatusPalette.warn)
        }
    }

    private func monitorBanner(icon: String, message: String, color: Color) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.xs) {
            Image(systemName: icon)
            Text(message).lineLimit(2)
            Spacer()
        }
        .font(.caption).foregroundStyle(color)
        .padding(.horizontal, Space.lg).padding(.vertical, Space.xs)
        .background(color.opacity(0.08))
    }

    private var header: some View {
        HStack(spacing: Space.sm) {
            if !inPane {
                Image(systemName: ProductWorkspace.monitor.systemImage)
                    .font(.title2).foregroundStyle(StatusPalette.info)
            }
            VStack(alignment: .leading, spacing: 1) {
                if !inPane { Text(ProductWorkspace.monitor.title).font(.title2).bold() }
                Text("What is happening, what changed, and what is safe to do next")
                    .font(.caption).foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            Spacer()
            HStack(spacing: Space.xs) {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                TextField("Filter signals", text: $searchText).textFieldStyle(.plain)
                if !searchText.isEmpty {
                    Button { searchText = "" } label: {
                        Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain).help("Clear signal filter")
                }
            }
            .padding(.horizontal, Space.sm)
            .frame(width: 220, height: 28)
            .background(RoundedRectangle(cornerRadius: Radius.sm)
                .fill(Color.secondary.opacity(0.10)))
            if loading { ProgressView().controlSize(.small) }
            if scope == .providers, let paneHost {
                Button("Usage details") { paneHost.handoff(.pane(.usage)) }
                    .help("Subscription quota and per-provider usage")
            }
            Button { Task { await refresh() } } label: { Image(systemName: "arrow.clockwise") }
                .buttonStyle(.borderless).help("Refresh all \(ProductWorkspace.monitor.title) sources")
                .modifier(PaneAwareRefreshShortcut(inPane: inPane))
            if !inPane { Button("Done") { dismiss() }.keyboardShortcut(.cancelAction) }
        }
        .padding(.horizontal, Space.lg).padding(.vertical, Space.md)
    }

    @ViewBuilder private var operationalStrip: some View {
        // Eight metric chips need ~880pt; scroll them in a narrow pane
        // instead of wrapping their labels.
        metricStrip.paneHorizontallyScrollable(minWidth: 880, enabled: inPane, showsIndicators: false)
    }

    private var metricStrip: some View {
        // Only what is non-zero gets a chip; the real failure number is the
        // heaviest. All zero reads as one quiet line, not six zeros.
        let chips: [(String, Int, CommandemMonitor.QuickFilter, String, Color)] = [
            ("Failed", counts.failed, .failed, "xmark.octagon.fill", StatusPalette.bad),
            ("Down", counts.down, .down, "heart.slash", StatusPalette.bad),
            ("Offline", counts.offline, .offline, "wifi.slash", StatusPalette.bad),
            ("Approval", counts.approval, .approval, "person.crop.circle.badge.exclamationmark", StatusPalette.warn),
            ("Limited", counts.limited, .limited, "gauge.with.dots.needle.67percent", StatusPalette.warn),
            ("Running", counts.running, .running, "bolt.fill", StatusPalette.info),
            ("Queued", counts.queued, .queued, "clock", .secondary),
        ].filter { $0.1 > 0 }
        return HStack(spacing: Space.sm) {
            if chips.isEmpty {
                Text("Nothing running, queued or waiting.")
                    .font(.caption).foregroundStyle(.secondary)
                    .accessibilityIdentifier("monitor.strip.quiet")
                Spacer()
            } else {
                ForEach(chips, id: \.0) { c in metric(c.0, c.1, c.2, c.3, c.4) }
            }
        }
        .padding(.horizontal, Space.lg).padding(.bottom, Space.sm)
    }

    private func metric(_ label: String, _ count: Int, _ filter: CommandemMonitor.QuickFilter,
                        _ icon: String, _ color: Color) -> some View {
        Button {
            quickFilterRaw = quickFilterRaw == filter.rawValue ? "" : filter.rawValue
        } label: {
            HStack(spacing: 5) {
                Image(systemName: icon).font(.caption2).foregroundStyle(count > 0 ? color : .secondary)
                Text("\(count)").font(.caption.monospacedDigit()).fontWeight(.semibold)
                Text(label).font(.caption2).foregroundStyle(.secondary).lineLimit(1)
            }
            .fontWeight(filter == .failed ? .bold : .regular)
            .padding(.horizontal, Space.sm).padding(.vertical, 6)
            .frame(maxWidth: .infinity)
            .background(RoundedRectangle(cornerRadius: Radius.sm)
                .fill(quickFilterRaw == filter.rawValue ? color.opacity(0.14) : Color.secondary.opacity(0.06)))
            .overlay(RoundedRectangle(cornerRadius: Radius.sm)
                .strokeBorder(quickFilterRaw == filter.rawValue ? color.opacity(0.45) : Color.clear))
        }
        .buttonStyle(.plain)
        .help("Show \(label.lowercased()) signals" + (filter == .failed || filter == .running || filter == .queued ? ". Run signals: every run the queue still keeps (no time window)." : ""))
    }

    @ViewBuilder private var sourceLine: some View {
        HStack(spacing: Space.sm) {
            if let snapshot {
                Text("\(snapshot.sources.count) sources")
                Text("·")
                Text("\(allSignals.count) signals")
                Text("·")
                Text("captured \(monitorAgo(snapshot.generatedAt))")
                if let slowest = snapshot.sources.max(by: { $0.value.durationMS < $1.value.durationMS }) {
                    Text("·")
                    Text("slowest \(sourceTitle(slowest.key)) \(slowest.value.durationMS)ms")
                }
                Spacer()
                if let line = CommandemMonitor.hiddenLine(snapshot.sources) {
                    Text(line).lineLimit(1)
                        .help(CommandemMonitor.hiddenHelp)
                    Text("·")
                }
                if let bad = CommandemMonitor.invalidConfigLine(snapshot.sources) {
                    Text(bad).foregroundStyle(StatusPalette.warn)
                    Text("·")
                }
                if counts.stale > 0 {
                    // Quiet by design: stale signals are history, not a headline.
                    Button {
                        quickFilterRaw = quickFilterRaw == CommandemMonitor.QuickFilter.stale.rawValue
                            ? "" : CommandemMonitor.QuickFilter.stale.rawValue
                    } label: {
                        Text("\(counts.stale.formatted()) older, not counted above")
                            .underline(quickFilter == .stale)
                    }
                    .buttonStyle(.plain).help("Show signals past their freshness deadline. They stay in their scope, ranked last.")
                    Text("·")
                }
                if let health = sourceHealth(snapshot) {
                    Label(health.label, systemImage: sourceErrors.isEmpty ? "clock.arrow.circlepath" : "exclamationmark.triangle.fill")
                        .foregroundStyle(sourceErrors.isEmpty ? Color.secondary : StatusPalette.warn)
                        .help(health.banner)
                } else {
                    Label("All sources current", systemImage: "checkmark.circle.fill")
                        .foregroundStyle(StatusPalette.good)
                }
            }
        }
        .font(.caption2).foregroundStyle(.secondary)
        .padding(.horizontal, Space.lg).padding(.bottom, Space.sm)
    }

    @ViewBuilder private var actionOutcomeLine: some View {
        if let outcome = actionOutcome {
            HStack(spacing: Space.xs) {
                Image(systemName: outcome.succeeded ? "checkmark.circle.fill" : "xmark.octagon.fill")
                Text(outcome.message).lineLimit(2)
                Spacer()
                Button { actionOutcome = nil } label: { Image(systemName: "xmark") }
                    .buttonStyle(.plain).help("Dismiss action result")
            }
            .font(.caption)
            .foregroundStyle(outcome.succeeded ? StatusPalette.good : StatusPalette.bad)
            .padding(.horizontal, Space.lg).padding(.vertical, Space.xs)
            .background((outcome.succeeded ? StatusPalette.good : StatusPalette.bad).opacity(0.08))
        }
    }

    private var scopeRail: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 2) {
                Text("SCOPE").font(.caption2).fontWeight(.semibold)
                    .foregroundStyle(.tertiary).padding(.horizontal, Space.sm)
                scopeButton("All systems", .all, "square.stack.3d.up", count: allSignals.count)
                scopeButton("Needs action", .action, "exclamationmark.circle", count: count(in: .action))
                scopeButton("Run signals", .runs, "bolt.horizontal.circle", count: count(in: .runs))
                scopeButton("Providers", .providers, "gauge.with.dots.needle.67percent", count: count(in: .providers))
                scopeButton("Privacy", .privacy, "lock.shield", count: count(in: .privacy))
                scopeButton("Outposts", .fleet, "network", count: count(in: .fleet))
                scopeButton("Services", .services, "antenna.radiowaves.left.and.right", count: count(in: .services))
                scopeButton("Projects", .projects, "folder", count: count(in: .projects))
                Divider().padding(.vertical, Space.xs)
                Text("SOURCES").font(.caption2).fontWeight(.semibold)
                    .foregroundStyle(.tertiary).padding(.horizontal, Space.sm)
                ForEach((snapshot?.sources.keys.sorted() ?? []), id: \.self) { name in
                    let status = snapshot?.sources[name]
                    let stale = status.flatMap { ISODateCache.parse($0.freshUntil) }.map { $0 < Date() } ?? true
                    HStack(spacing: 6) {
                        Circle().fill(status?.error != nil ? StatusPalette.bad
                                          : (stale ? StatusPalette.warn : StatusPalette.good))
                            .frame(width: 6, height: 6)
                        Text(sourceTitle(name)).lineLimit(1)
                        Spacer()
                        Text("\(status?.count ?? 0)").font(.caption2.monospacedDigit()).foregroundStyle(.secondary)
                    }
                    .font(.caption2).padding(.horizontal, Space.sm).padding(.vertical, 3)
                    .help(status?.error ?? "Captured in \(status?.durationMS ?? 0)ms")
                }
            }
            .padding(.vertical, Space.sm)
        }
        .frame(width: 172, alignment: .topLeading)
    }

    private func scopeButton(_ title: String, _ value: CommandemMonitor.Scope,
                             _ icon: String, count: Int) -> some View {
        Button {
            scopeRaw = value.rawValue
            quickFilterRaw = ""
        } label: {
            HStack(spacing: 6) {
                Image(systemName: icon).frame(width: 14)
                Text(title).lineLimit(1)
                Spacer(minLength: 2)
                Text("\(count)").font(.caption2.monospacedDigit()).foregroundStyle(.secondary)
            }
            .font(.caption).padding(.horizontal, Space.sm).padding(.vertical, 5)
            .contentShape(Rectangle())
            .background(scope == value ? Color.accentColor.opacity(0.14) : Color.clear)
            .cornerRadius(Radius.sm)
        }
        .buttonStyle(.plain).padding(.horizontal, 3)
    }

    private var signalTable: some View {
        VStack(alignment: .leading, spacing: 0) {
            signalTableHeader
            if visibleSignals.isEmpty {
                ContentUnavailableCompat(
                    title: "No matching signals",
                    systemImage: "line.3.horizontal.decrease.circle",
                    description: "Clear the scope, metric, or text filter to see more operational evidence.")
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                        Text(signalDocument.before)
                        if let signal = signalDocument.selected {
                            SelectedSignalRow(signal: signal, onOpen: { open(signal) }).equatable()
                        }
                        Text(signalDocument.after)
                    }
                    .font(.caption).textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading).padding(Space.sm)
                    .environment(\.openURL, OpenURLAction { url in
                        guard url.scheme == "commandem-signal",
                              let index = Int(url.lastPathComponent),
                              visibleSignals.indices.contains(index) else { return .discarded }
                        let signal = visibleSignals[index]
                        if url.host == "select" { selectedID = signal.id }
                        else if url.host == "open" { open(signal) }
                        return .handled
                    })
                }
                .onMoveCommand { direction in moveSelection(direction) }
                HStack {
                    Button("Previous") { pageStart = max(0, pageStart - SignalsDoc.maxRows); selectedID = nil; rebuildDocument() }
                        .disabled(pageStart == 0)
                    Text("\(pageStart + 1)–\(pageStart + signalDocument.shown) of \(visibleSignals.count)").font(.caption)
                    Button("Next") { pageStart += signalDocument.shown; selectedID = nil; rebuildDocument() }
                        .disabled(pageStart + signalDocument.shown >= visibleSignals.count)
                }.padding(Space.sm)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var signalTableHeader: some View {
        HStack {
            Text("Signals")
            Spacer()
            Text("Select a title to inspect")
        }
        .font(.caption2).fontWeight(.semibold).foregroundStyle(.secondary)
        .padding(.horizontal, Space.sm).padding(.vertical, 7)
        .background(Color.secondary.opacity(0.07))
    }

    private func inspector(_ signal: CommandemMonitor.Signal) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.md) {
                HStack {
                    Label(sourceTitle(signal.kind), systemImage: kindIcon(signal.kind))
                        .font(.caption).foregroundStyle(.secondary)
                    Spacer()
                    Button { selectedID = nil } label: { Image(systemName: "xmark") }
                        .buttonStyle(.plain).help("Close inspector")
                }
                Text(signal.summary).font(.headline).fixedSize(horizontal: false, vertical: true)
                HStack(spacing: 6) {
                    Text(signal.isStaleNow(at: Date()) ? "STALE · was \(signal.severity)" : signal.severity.uppercased())
                    Text(signal.state)
                }
                .font(.caption2.monospaced()).foregroundStyle(severityColor(signal.isStaleNow(at: Date()) ? "stale" : signal.severity))

                inspectorSection("OBSERVATION") {
                    Text(signal.evidence.isEmpty ? "The source reported this state without a detail string." : signal.evidence)
                }
                if let gate = signal.gate {
                    inspectorSection("GATE RESULT") {
                        Text("\(gate.contractID) · \(gate.status)")
                            .font(.caption.monospaced()).foregroundStyle(severityColor(signal.severity))
                        Text(gate.contractRevision).font(.caption2.monospaced())
                            .foregroundStyle(.secondary).lineLimit(1)
                        ForEach(gate.claims) { claim in
                            VStack(alignment: .leading, spacing: 3) {
                                HStack {
                                    Text(claim.status.uppercased()).font(.caption2.monospaced())
                                    Text(claim.statement).font(.caption)
                                }
                                if let detail = claim.detail, !detail.isEmpty {
                                    Text(detail).font(.caption2).foregroundStyle(.secondary)
                                }
                                ForEach(claim.checks) { check in
                                    Text("\(check.checkID) · \(check.status) · \(check.durationMS) ms" +
                                         (check.evidenceIDs.isEmpty ? "" : " · evidence \(check.evidenceIDs.joined(separator: ", "))"))
                                        .font(.caption2.monospaced()).foregroundStyle(.secondary)
                                }
                            }
                            .padding(.vertical, 2)
                        }
                        ForEach(gate.protectedInputs) { input in
                            Text("Protected \(input.kind) · \(input.path ?? "captured input") · \(input.status)")
                                .font(.caption2).foregroundStyle(input.status == "unchanged" ? .secondary : StatusPalette.bad)
                        }
                        ForEach(gate.limitations, id: \.self) { limitation in
                            Text("Does not prove · \(limitation)")
                                .font(.caption2).foregroundStyle(.secondary)
                        }
                        if gate.legacy != nil {
                            Text("Legacy verifier facts are shown as unknown-contract evidence, never promoted to an evidence-backed pass.")
                                .font(.caption2).foregroundStyle(StatusPalette.warn)
                        }
                    }
                }
                inspectorSection("CAUSE") {
                    if let key = signal.correlationKey, !key.isEmpty {
                        let related = allSignals.filter { $0.id != signal.id && $0.correlationKey == key }
                        Text("Cause unknown. Deterministic rule: \(correlationRule(key)). Shared identity relates \(related.count + 1) signal\(related.isEmpty ? "" : "s") but does not prove a mechanism.")
                        Text(key).font(.caption2.monospaced()).foregroundStyle(.secondary)
                        ForEach(related.prefix(6)) { item in
                            Button { selectedID = item.id; rebuildDocument() } label: {
                                Text("\(item.state) · \(item.summary)").font(.caption).lineLimit(1)
                            }.buttonStyle(.plain)
                        }
                    } else {
                        Text("Cause unknown. No deterministic correlation key was supplied.")
                    }
                }
                let transitions = model.monitorTransitions.filter {
                    $0.signalID == signal.id || ($0.correlationKey != nil && $0.correlationKey == signal.correlationKey)
                }
                if !transitions.isEmpty {
                    inspectorSection("RAW TRANSITIONS") {
                        ForEach(transitions.suffix(8).reversed()) { transition in
                            Text("\(transition.operation) · \(transition.signalID) · \(transition.observedAt)")
                                .font(.caption2.monospaced()).textSelection(.enabled)
                        }
                        Text("Ordered stream events; removal records recovery without deleting prior evidence.")
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                }
                inspectorSection("FRESHNESS") {
                    Text("Observed \(monitorAgo(signal.observedAt))")
                    Text(signal.isStaleNow(at: Date())
                         ? "Stale. Its freshness deadline has passed."
                         : (signal.ageUnknown == true
                            ? "Age unknown. The source recorded no timestamp."
                            : (signal.unconfirmed == true
                               ? "Last known \(signal.state), checked \(monitorAgo(signal.observedAt)). Not rechecked since; this still counts until a newer sample says otherwise."
                               : "Current through \(monitorShortTime(signal.freshUntil)).")))
                        .foregroundStyle(signal.isStaleNow(at: Date()) || signal.unconfirmed == true ? StatusPalette.warn : .secondary)
                    if let status = snapshot?.sources[signal.source] {
                        Text("\(sourceTitle(signal.source)) collected \(status.count) signal\(status.count == 1 ? "" : "s") in \(status.durationMS)ms.")
                            .foregroundStyle(.secondary)
                        if let error = status.error { Text(error).foregroundStyle(StatusPalette.bad) }
                    }
                }
                if CommandemMonitor.sourceRoute(for: signal) != .unavailable {
                    inspectorSection("SOURCE") {
                        Button { open(signal) } label: {
                            Label("Open canonical source", systemImage: "arrow.up.forward.app")
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        .buttonStyle(.borderedProminent)
                        Text("Review the object that produced this signal before acting.")
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                }
                if !signal.references.isEmpty {
                    inspectorSection("REFERENCES") {
                        ForEach(signal.references) { ref in
                            let route = CommandemMonitor.sourceRoute(for: ref, project: signal.project)
                            if route == .unavailable {
                                referenceLabel(ref)
                            } else {
                                Button { open(route, signalKind: signal.kind) } label: {
                                    HStack {
                                        referenceLabel(ref)
                                        Spacer(minLength: Space.xs)
                                        Image(systemName: "arrow.up.forward")
                                            .font(.caption2).foregroundStyle(.tertiary)
                                    }
                                    .contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                                .help("Open this \(sourceTitle(ref.kind).lowercased()) reference")
                            }
                        }
                    }
                }
                let mutationActions = signal.actions.filter { $0 != CommandemMonitor.ActionID.open.rawValue }
                if !mutationActions.isEmpty {
                    inspectorSection("SAFE ACTIONS") {
                        let plans = CommandemMonitor.actionPlans(
                            for: signal, snoozeDuration: SnoozePrefs.defaultDuration)
                            .filter { $0.action != .open }
                        let canReroute = signal.actions.contains(CommandemMonitor.ActionID.reroute.rawValue)
                        if plans.isEmpty && !canReroute {
                            Text("No executable action has enough target information.")
                                .font(.caption2).foregroundStyle(.secondary)
                        } else {
                            ForEach(plans) { plan in
                                Button {
                                    request(plan, for: signal)
                                } label: {
                                    HStack {
                                        Image(systemName: actionIcon(plan.action))
                                        Text(plan.title)
                                        Spacer()
                                        Text(plan.target).font(.caption2.monospaced())
                                            .foregroundStyle(.secondary).lineLimit(1)
                                    }
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                }
                                .buttonStyle(.bordered)
                                .tint(plan.destructive ? StatusPalette.bad : nil)
                                .disabled(actionInFlight != nil)
                                .help(plan.detail)
                            }
                            if canReroute {
                                Button { rerouteSignal = signal } label: {
                                    HStack {
                                        Image(systemName: actionIcon(.reroute))
                                        Text("Reroute…")
                                        Spacer()
                                        Text(signal.account ?? "Account")
                                            .font(.caption2.monospaced()).foregroundStyle(.secondary)
                                    }.frame(maxWidth: .infinity, alignment: .leading)
                                }
                                .buttonStyle(.bordered)
                                .help("Choose an explicit destination Account and stage a new queued run. Nothing starts until the runner.")
                            }
                        }
                        Text("Mutations preview the exact target, use existing guarded commands, and report success or failure before All signals refreshes.")
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                }
            }
            .font(.callout)
            .padding(Space.md)
        }
        .frame(width: 310, alignment: .topLeading)
    }

    private func referenceLabel(_ ref: CommandemMonitor.Reference) -> some View {
        HStack {
            Text(sourceTitle(ref.kind)).foregroundStyle(.secondary)
            Text(ref.id).font(.caption.monospaced()).lineLimit(1)
        }
    }

    private func inspectorSection<Content: View>(_ title: String,
                                                  @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            Text(title).font(.caption2).fontWeight(.semibold).foregroundStyle(.tertiary)
            content()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func count(in scope: CommandemMonitor.Scope) -> Int {
        projection.scopes[scope] ?? 0
    }

    private func rebuildProjection() {
        projection.update(allSignals, scope: scope, quickFilter: quickFilter, query: committedQuery)
        pageStart = 0
        keepSelectionVisible()
        rebuildDocument()
    }

    private func rebuildDocument() {
        if let selectedID, let index = visibleSignals.firstIndex(where: { $0.id == selectedID }),
           index < pageStart || index >= pageStart + signalDocument.shown {
            pageStart = index
        }
        signalDocument = SignalsDoc.build(visibleSignals, selectedID: selectedID, start: pageStart)
    }

    private func keepSelectionVisible() {
        guard let selectedID, !visibleSignals.contains(where: { $0.id == selectedID }) else { return }
        self.selectedID = visibleSignals.first?.id
    }

    private func moveSelection(_ direction: MoveCommandDirection) {
        guard !visibleSignals.isEmpty else { selectedID = nil; return }
        let current = selectedID.flatMap { id in visibleSignals.firstIndex { $0.id == id } } ?? 0
        switch direction {
        case .up: selectedID = visibleSignals[max(0, current - 1)].id
        case .down: selectedID = visibleSignals[min(visibleSignals.count - 1, current + 1)].id
        default: break
        }
    }

    private func open(_ signal: CommandemMonitor.Signal) {
        open(CommandemMonitor.sourceRoute(for: signal), signalKind: signal.kind)
    }

    private func open(_ route: CommandemMonitor.SourceRoute, signalKind: String) {
        switch route {
        case .receipt(let receipt):
            paneHost?.handoff(.receipts(filter: receipt))
        case .replay(let runID):
            paneHost?.handoff(.replayFrom(runID: runID, back: .monitor))
        case .externalURL(let raw):
            if let url = URL(string: raw) { LinkOpen.open(url) }
        case .approvals:
            paneHost?.handoff(.approvals)
        case .runs:
            paneHost?.handoff(.pane(.bridge))
        case .profiles:
            paneHost?.handoff(.sheet(.profiles))
        case .board(let project):
            ChatRegistry.shared.viewState(for: project).tab = .board
            model.navigate(to: project, reason: "opened \(signalKind) signal from All signals")
            close()
        case .project(let project):
            model.navigate(to: project, reason: "opened \(signalKind) signal from All signals")
            close()
        case .unavailable:
            actionOutcome = MonitorActionOutcome(
                succeeded: false, message: "Open failed: this signal has no canonical source target.")
        }
    }

    private func request(_ plan: CommandemMonitor.ActionPlan,
                         for signal: CommandemMonitor.Signal) {
        switch plan.effect {
        case .openSource:
            open(signal)
        case .command:
            pendingAction = plan
        }
    }

    @MainActor private func execute(_ plan: CommandemMonitor.ActionPlan) async {
        guard actionInFlight == nil else { return }
        guard case .command(let arguments) = plan.effect else { return }
        actionInFlight = plan.id
        defer { actionInFlight = nil }
        if arguments.count == 3, arguments[0] == "approve", arguments[1] == "--run" {
            let project = selectedSignal?.project ?? plan.target
            let result = await model.approveAgentRun(runID: arguments[2], project: project)
            actionOutcome = MonitorActionOutcome(
                succeeded: result.accepted,
                message: result.accepted
                    ? "\(plan.title) accepted for \(plan.target)."
                    : "\(plan.title) failed for \(plan.target): \(String(result.output.prefix(180)))")
            if result.accepted { await refresh() }
            return
        }
        let result = await CommandemExec.capture(commandemPath: model.commandemPath, arguments)
        if result.ok {
            actionOutcome = MonitorActionOutcome(
                succeeded: true, message: "\(plan.title) succeeded for \(plan.target).")
            model.flash("\(plan.title) succeeded for \(plan.target)")
            await refresh()
        } else {
            let detail = result.combined.trimmingCharacters(in: .whitespacesAndNewlines)
            actionOutcome = MonitorActionOutcome(
                succeeded: false,
                message: "\(plan.title) failed for \(plan.target): \(detail.isEmpty ? "command exited \(result.exitCode)" : String(detail.prefix(180)))")
        }
    }

    private func refresh() async {
        loading = true
        let next = await CommandemMonitor.fetchSnapshot(commandemPath: model.commandemPath)
        if let next {
            if model.monitorSnapshot != next { model.monitorSnapshot = next }
            if next != snapshot { snapshot = next; rebuildProjection() }
            if selectedID == nil { selectedID = next.signals.first?.id }
            lastError = nil
        } else {
            lastError = "commandem observe --json failed or returned an incompatible snapshot. Existing signals remain visible when available."
        }
        loading = false
    }
}

private func correlationRule(_ key: String) -> String {
    if key.hasPrefix("quota:") { return "same provider Account and quota window" }
    if key.hasPrefix("node:") { return "same execution node" }
    if key.hasPrefix("approval:") { return "same approval identity" }
    if key.hasPrefix("privacy:") { return "same project, provider, and Account privacy decision" }
    if key.hasPrefix("project:") { return "same project identity" }
    return "exact source-supplied identity"
}

struct MonitorActionOutcome: Equatable {
    let succeeded: Bool
    let message: String
}

private struct MonitorRerouteSheet: View {
    struct AccountIndex: Decodable { let agent: String; let accounts: [Account] }
    struct Account: Decodable, Identifiable { let name: String; let managed: Bool; var id: String { name } }

    let model: CommandemModel
    let signal: CommandemMonitor.Signal
    let onComplete: (MonitorActionOutcome) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var accounts: [Account] = []
    @State private var selected = ""
    @State private var loading = true
    @State private var errorText: String?
    @State private var applying = false

    private var provider: String { signal.agent ?? signal.provider ?? "" }
    private var runID: String { signal.references.first(where: { $0.kind == "run" })?.id ?? "" }
    private var sourceAccount: String {
        let account = signal.account?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return account.isEmpty ? "default" : account
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            Label("Reroute queued retry", systemImage: "arrow.triangle.branch").font(.title2.bold())
            Text("Source run \(runID) used \(provider)/\(sourceAccount). Choose the exact destination Account. This stages a new run for review; it does not start execution.")
                .foregroundStyle(.secondary).textSelection(.enabled)
            if loading { ProgressView("Loading \(provider) Accounts…") }
            else if let errorText { Text(errorText).foregroundStyle(StatusPalette.bad) }
            else if accounts.isEmpty { Text("No alternate Accounts are configured for this provider.").foregroundStyle(.secondary) }
            else {
                Picker("Destination Account", selection: $selected) {
                    ForEach(accounts) { account in Text(account.name + (account.managed ? " · isolated" : "")).tag(account.name) }
                }
                Text("Result: retry --run \(runID) --account \(selected)").font(.caption.monospaced()).foregroundStyle(.secondary)
            }
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }
                Button("Stage Reroute") { Task { await apply() } }
                    .buttonStyle(.borderedProminent).disabled(selected.isEmpty || applying)
            }
        }
        .padding().frame(width: 520)
        .task { await load() }
    }

    private func load() async {
        guard !provider.isEmpty, !runID.isEmpty else { errorText = "This signal has no provider or source-run identity."; loading = false; return }
        let result = await CommandemExec.capture(commandemPath: model.commandemPath,
                                                  ["account", "--agent", provider, "list", "--json"])
        guard result.ok, let data = result.output.data(using: .utf8),
              let decoded = try? JSONDecoder().decode(AccountIndex.self, from: data) else {
            errorText = result.combined.isEmpty ? "Accounts could not be loaded." : result.combined
            loading = false; return
        }
        accounts = decoded.accounts.filter { $0.name.caseInsensitiveCompare(sourceAccount) != .orderedSame }
        selected = accounts.first?.name ?? ""
        loading = false
    }

    private func apply() async {
        applying = true
        let result = await CommandemExec.capture(commandemPath: model.commandemPath,
                                                  ["retry", "--run", runID, "--account", selected, "--json"])
        applying = false
        if result.ok {
            dismiss()
            onComplete(MonitorActionOutcome(succeeded: true, message: "Reroute staged for \(runID) on \(provider)/\(selected); nothing starts until the runner."))
        } else {
            errorText = result.combined.isEmpty ? "Reroute failed with exit \(result.exitCode)." : result.combined
        }
    }
}

func monitorAge(_ ts: String, now: Date = Date()) -> String {
    guard let date = ISODateCache.parse(ts) else { return "?" }
    let seconds = max(0, Int(now.timeIntervalSince(date)))
    if seconds < 60 { return "now" }
    if seconds < 3_600 { return "\(seconds / 60)m" }
    if seconds < 86_400 { return "\(seconds / 3_600)h" }
    return "\(seconds / 86_400)d"
}

func monitorAgo(_ ts: String, now: Date = Date()) -> String {
    let age = monitorAge(ts, now: now)
    return age == "now" || age == "?" ? age : age + " ago"
}

private func severityColor(_ severity: String) -> Color {
    switch severity {
    case "critical": return StatusPalette.bad
    case "warning": return StatusPalette.warn
    case "healthy": return StatusPalette.good
    default: return StatusPalette.info
    }
}

private func kindIcon(_ kind: String) -> String {
    switch kind {
    case "run": return "bolt.horizontal.circle"
    case "approval": return "person.crop.circle.badge.exclamationmark"
    case "node": return "network"
    case "capacity": return "gauge.with.dots.needle.67percent"
    case "quota": return "gauge.with.dots.needle.67percent"
    case "service": return "antenna.radiowaves.left.and.right"
    case "project-health": return "cross.case"
    case "message": return "message"
    case "attention": return "bell"
    case "receipt": return "doc.text.magnifyingglass"
    default: return "circle"
    }
}

private func sourceTitle(_ raw: String) -> String {
    raw.replacingOccurrences(of: "-", with: " ")
        .split(separator: " ").map { $0.prefix(1).uppercased() + $0.dropFirst() }.joined(separator: " ")
}

private func resourceLabel(_ signal: CommandemMonitor.Signal) -> String {
    if let project = signal.project, !project.isEmpty { return project }
    if let node = signal.node, !node.isEmpty { return node }
    if let provider = signal.provider {
        return signal.account.map { provider + " · " + $0 } ?? provider
    }
    return signal.source
}

private func actionIcon(_ action: CommandemMonitor.ActionID) -> String {
    switch action {
    case .open: return "arrow.up.forward.app"
    case .approve: return "checkmark.circle"
    case .deny: return "xmark.circle"
    case .stop: return "stop.fill"
    case .retry: return "arrow.clockwise"
    case .snooze: return "clock"
    case .markRead: return "checkmark.message"
    case .reroute: return "arrow.triangle.branch"
    case .contextTaskOnly: return "doc.text"
    case .contextReviewed: return "arrow.triangle.merge"
    case .contextCancel: return "xmark.octagon"
    }
}
