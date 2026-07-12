import SwiftUI

// MonitorView shows `commandem monitor --json` -- HTTP health check
// results for projects with a health_url configured. Reached from the
// toolbar antenna icon; surfaces up/down status, latency, and error
// details per endpoint.
struct MonitorView: View {
    @ObservedObject var model: CommandemModel
    @Environment(\.dismiss) private var dismiss

    @State private var report: CommandemMonitor.Report?
    @State private var loading = true
    @State private var lastError: String?
    @State private var lastUpdated: Date?

    private var upCount: Int {
        (report?.results ?? []).filter { $0.status == MonitorStatus.up.rawValue }.count
    }
    private var totalCount: Int {
        (report?.results ?? []).count
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Image(systemName: "antenna.radiowaves.left.and.right")
                    .font(.title2)
                Text("Monitor").font(.title2).bold()
                Spacer()
                if loading {
                    ProgressView().controlSize(.small)
                }
                if let d = lastUpdated {
                    Text("Checked \(formatMonitorTime(d))")
                        .font(.caption2).foregroundStyle(.secondary)
                }
                Button {
                    Task { await refresh() }
                } label: { Image(systemName: "arrow.clockwise") }
                .buttonStyle(.borderless).help("Refresh health checks")
                .accessibilityLabel("Refresh health checks")
                .keyboardShortcut("r", modifiers: .command)
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding()

            if let r = report, !r.results.isEmpty {
                HStack(spacing: 14) {
                    Text("\(r.results.count) endpoint(s)")
                    Text("\(upCount)/\(totalCount) up")
                        .foregroundStyle(upCount == totalCount ? StatusPalette.good : StatusPalette.warn)
                }
                .font(.caption)
                .padding(.horizontal)
                .padding(.bottom, Space.sm)
            }

            Divider()

            if let err = lastError {
                VStack(spacing: Space.sm) {
                    Text(err).font(.caption).foregroundStyle(.red)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Button("Retry") { Task { await refresh() } }
                }
                .padding()
                Spacer()
            } else if loading && report == nil {
                ProgressView().controlSize(.small)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let r = report {
                if r.results.isEmpty {
                    ContentUnavailableCompat(
                        title: "No monitored endpoints",
                        systemImage: "antenna.radiowaves.left.and.right",
                        description: "Add health_url to a project's commandem.toml to monitor it here.")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 0) {
                            ForEach(r.results) { result in
                                monitorRow(result)
                                Divider()
                            }
                        }
                    }
                }
            } else {
                ContentUnavailableCompat(
                    title: "No monitor data",
                    systemImage: "antenna.radiowaves.left.and.right",
                    description: "Could not load health check results.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            linksSection
        }
        .frame(minWidth: 720, idealWidth: 720, minHeight: 480, idealHeight: 480)
        .task { await refresh() }
    }

    // Projects whose last link-check found broken links (cached from the
    // stream snapshot; not re-run here -- running the hooks is the job of
    // `commandem links` / its launchd schedule). Errored runs are excluded.
    private var brokenLinkProjects: [CommandemProject] {
        model.projects.filter { $0.links?.ok == false && $0.links?.errored != true }
    }

    @ViewBuilder
    private var linksSection: some View {
        let broken = brokenLinkProjects
        if !broken.isEmpty {
            Divider()
            HStack {
                Image(systemName: "link").foregroundStyle(.orange)
                SectionHeader("Broken links")
                Spacer()
                Text("\(broken.count) project(s)").font(.caption).foregroundStyle(.secondary)
            }
            .padding(.horizontal, 14).padding(.top, 10).padding(.bottom, 2)
            ForEach(broken) { p in
                HStack(spacing: Space.sm) {
                    Circle().fill(StatusPalette.bad).frame(width: 9, height: 9).accessibilityHidden(true)
                    Text(p.name).font(.callout).bold()
                    Spacer()
                    if let n = p.links?.brokenCount, n > 0 {
                        Text("\(n) broken").font(.caption.monospacedDigit()).foregroundStyle(StatusPalette.bad)
                    }
                    Text("commandem links \(p.name)")
                        .font(.caption2.monospaced()).foregroundStyle(.tertiary)
                        .textSelection(.enabled)
                }
                .padding(.horizontal, 14).padding(.vertical, 6)
                .background(StatusPalette.bad.opacity(0.06))
                .accessibilityElement(children: .combine)
                .accessibilityLabel("\(p.name): broken links")
            }
        }
    }

    @ViewBuilder
    private func monitorRow(_ r: CommandemMonitor.CheckResult) -> some View {
        let isDown = r.status == MonitorStatus.down.rawValue
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack(spacing: Space.sm) {
                Circle()
                    .fill(monitorDotColor(r.status))
                    .frame(width: 9, height: 9)
                    .accessibilityHidden(true)
                Text(r.project).font(.callout).bold()
                Spacer()
                Text(r.status)
                    .font(.caption.monospaced())
                    .padding(.horizontal, 6).padding(.vertical, 1)
                    .background(monitorDotColor(r.status).opacity(0.18),
                                in: Capsule())
                    .foregroundStyle(monitorDotColor(r.status))
                if r.status == MonitorStatus.up.rawValue {
                    Text("\(r.latencyMS)ms")
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(.secondary)
                }
            }
            HStack(spacing: 6) {
                Text(r.url)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Spacer()
                Text(monitorShortTime(r.checkedAt))
                    .font(.caption2)
                    .foregroundStyle(.tertiary)
            }
            if isDown, let err = r.error, !err.isEmpty {
                Text(err)
                    .font(.caption)
                    .foregroundStyle(.red)
                    .lineLimit(2)
                    .truncationMode(.tail)
            }
            // Per-check breakdown for a multi-endpoint project (status /
            // body / SSL across each [[check]]), so it's clear which one
            // failed.
            if let checks = r.checks, checks.count > 1 {
                ForEach(checks) { sc in
                    HStack(spacing: 6) {
                        Circle()
                            .fill(monitorDotColor(sc.status))
                            .frame(width: 6, height: 6)
                            .accessibilityHidden(true)
                        Text(sc.name ?? sc.url)
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                            .lineLimit(1).truncationMode(.middle)
                        Spacer()
                        if let e = sc.error, !e.isEmpty {
                            Text(e).font(.caption2).foregroundStyle(.red)
                                .lineLimit(1).truncationMode(.tail)
                        } else if let code = sc.statusCode {
                            Text("\(code)").font(.caption2.monospacedDigit())
                                .foregroundStyle(.tertiary)
                        }
                    }
                    .padding(.leading, 17)
                }
            }
        }
        .padding(.horizontal, 14).padding(.vertical, Space.sm)
        .background(isDown ? StatusPalette.bad.opacity(0.06) : Color.clear)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(r.project): \(r.status)")
    }

    private func monitorDotColor(_ status: String) -> Color {
        switch MonitorStatus(rawValue: status) {
        case .up:   return StatusPalette.good
        case .down: return StatusPalette.bad
        default:    return .secondary  // .unknown / nil (unrecognized wire string)
        }
    }

    private func formatMonitorTime(_ date: Date) -> String {
        dialogsShortTimeFmt.string(from: date)
    }

    private func refresh() async {
        loading = true
        lastError = nil
        let r = await CommandemMonitor.fetch(commandemPath: model.commandemPath)
        if let r {
            report = r
            lastUpdated = Date()
        } else {
            lastError = "commandem monitor --json failed or returned no output."
        }
        loading = false
    }
}
