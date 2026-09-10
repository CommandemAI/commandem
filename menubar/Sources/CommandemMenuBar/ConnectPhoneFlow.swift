import SwiftUI

// "Connect your phone" -- the first-class mobile-pairing flow. Before this the
// pieces existed but were a scavenger hunt: the QR was buried in Settings, it
// did nothing until `commandem web --allow-dispatch` was running, and no GUI
// started that server. This one flow does all three: it STARTS an app-
// supervised server (WebServerSupervisor), shows the QR + code (reusing
// PairingSection), and lists paired devices -- with the LAN/Tailscale exposure
// disclosed up front.
//
// HomeConnectPhoneButton is the entry point (its OWN view, so it never grows
// CommandemWindow.body -- the type-check ceiling); it opens ConnectPhonePanel
// as a sheet.

// MARK: - Entry point (Home)

struct HomeConnectPhoneButton: View {
    let model: CommandemModel
    @ObservedObject private var supervisor = WebServerSupervisor.shared
    @State private var showFlow = false

    var body: some View {
        Button { showFlow = true } label: {
            HStack(spacing: 8) {
                Image(systemName: "iphone.gen3.radiowaves.left.and.right")
                    .foregroundStyle(StatusPalette.info)
                VStack(alignment: .leading, spacing: 1) {
                    Text("Connect your phone").font(.subheadline.weight(.semibold))
                    Text(subtitle).font(.caption2).foregroundStyle(.secondary)
                }
                Spacer(minLength: 8)
                if supervisor.state.isActive {
                    Circle()
                        .fill(supervisor.state.boundURL != nil ? StatusPalette.good : StatusPalette.warn)
                        .frame(width: 7, height: 7)
                }
                Image(systemName: "chevron.right").font(.caption2).foregroundStyle(.tertiary)
            }
            .contentShape(Rectangle())
            .padding(Space.md)
            .background(StatusPalette.info.opacity(0.06),
                        in: RoundedRectangle(cornerRadius: Radius.md))
            .overlay(RoundedRectangle(cornerRadius: Radius.md)
                .strokeBorder(StatusPalette.info.opacity(0.28), lineWidth: 1))
        }
        .buttonStyle(.plain)
        .help("Pair a phone to see status and dispatch from anywhere on your network")
        .sheet(isPresented: $showFlow) {
            ConnectPhonePanel(model: model)
        }
    }

    private var subtitle: String {
        switch supervisor.state {
        case .running: return "Server running. Scan to pair."
        case .starting: return "Starting the pairing server…"
        case .failed(let m): return m
        case .stopped: return "Pair to view and dispatch from your phone"
        }
    }
}

// MARK: - The flow panel (sheet)

struct ConnectPhonePanel: View {
    let model: CommandemModel
    @ObservedObject private var supervisor = WebServerSupervisor.shared
    @Environment(\.dismiss) private var dismiss

    // The advertised bound URL (Tailscale MagicDNS else <hostname>.local:7375),
    // resolved once via `commandem pair --show-url` (the Go derivation), with a
    // Swift fallback. Used both to start the server and to DISCLOSE the address.
    @State private var boundURL = ""

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            HStack {
                Image(systemName: "iphone.gen3.radiowaves.left.and.right")
                    .font(.title2).foregroundStyle(StatusPalette.info)
                Text("Connect your phone").font(.title2.weight(.semibold))
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }

            disclosure
            serverControls

            if supervisor.state.boundURL != nil {
                Divider()
                // Requirement 3: reuse the existing QR + code + device-list
                // rendering. It arms a single-use code and renders its own QR;
                // the device appears in its list once the phone scans.
                PairingSection(model: model)
            }

            Spacer(minLength: 0)
        }
        .padding(Space.lg)
        .frame(width: 560, height: 640)
        .task { await resolveURL() }
        // Poll loopback reachability while the server is meant to be up, so the
        // status flips starting -> running when the port actually answers.
        // Slow (~1.5s), assigns state only on change (the supervisor guards it).
        .task(id: supervisor.state.isActive) {
            guard supervisor.state.isActive else { return }
            while !Task.isCancelled && supervisor.state.isActive {
                let up = await Self.reachable()
                supervisor.noteReachable(up)
                try? await Task.sleep(nanoseconds: 1_500_000_000)
            }
        }
    }

    // The load-bearing security disclosure: the explicit Start press is the
    // authorization (no second modal), but the exposure MUST be stated, and the
    // exact bound address shown. No secret values are ever displayed.
    private var disclosure: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label("This exposes dispatch on your network", systemImage: "exclamationmark.shield")
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(StatusPalette.warn)
            Text("Starting the server makes Commandem reachable over your LAN and Tailscale with dispatch enabled, so a paired phone can run mutating actions (ack, snooze, open, run, stop, kill) on your projects. Pairing uses a single-use code; only devices you pair get a token.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack(spacing: 4) {
                Text("Bound address:").font(.caption).foregroundStyle(.secondary)
                Text(boundURL.isEmpty ? "resolving…" : boundURL)
                    .font(.system(.caption, design: .monospaced))
                    .textSelection(.enabled)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(Space.md)
        .background(StatusPalette.warn.opacity(0.08),
                    in: RoundedRectangle(cornerRadius: Radius.md))
    }

    private var serverControls: some View {
        HStack(spacing: Space.md) {
            statusChip
            Spacer()
            switch supervisor.state {
            case .stopped, .failed:
                Button {
                    supervisor.start(commandemPath: model.commandemPath,
                                     boundURL: boundURL.isEmpty ? WebBoundURL.fallback() : boundURL)
                } label: {
                    Label("Start pairing server", systemImage: "play.fill")
                }
                .buttonStyle(.borderedProminent)
                .disabled(model.commandemPath == nil)
            case .starting:
                ProgressView().controlSize(.small)
                Button("Stop", role: .destructive) { supervisor.stop() }
            case .running:
                Button("Stop server", role: .destructive) { supervisor.stop() }
            }
        }
    }

    private var statusChip: some View {
        HStack(spacing: 6) {
            Circle()
                .fill(chipColor)
                .frame(width: 8, height: 8)
            Text(supervisor.state.label).font(.callout)
            if let u = supervisor.state.boundURL {
                Text(u).font(.system(.caption, design: .monospaced))
                    .foregroundStyle(.secondary).textSelection(.enabled)
            }
        }
    }
    private var chipColor: Color {
        switch supervisor.state {
        case .running: return StatusPalette.good
        case .starting: return StatusPalette.warn
        case .failed: return StatusPalette.bad
        case .stopped: return .secondary
        }
    }

    private func resolveURL() async {
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["pair", "--show-url"])
        let u = r.output.trimmingCharacters(in: .whitespacesAndNewlines)
        let next = (r.ok && !u.isEmpty) ? u : WebBoundURL.fallback()
        if next != boundURL { boundURL = next }
    }

    // reachable probes the loopback root (the static shell is PUBLIC, no auth),
    // off the main actor with a short timeout. A 2xx/3xx/4xx answer means the
    // server is up (even a 401 proves it bound); only a connection failure is
    // "not up".
    static func reachable() async -> Bool {
        var req = URLRequest(url: URL(string: "http://127.0.0.1:7375/")!)
        req.timeoutInterval = 2
        req.httpMethod = "HEAD"
        let cfg = URLSessionConfiguration.ephemeral
        cfg.timeoutIntervalForRequest = 2
        let session = URLSession(configuration: cfg)
        do {
            let (_, resp) = try await session.data(for: req)
            return (resp as? HTTPURLResponse) != nil
        } catch {
            return false
        }
    }
}
