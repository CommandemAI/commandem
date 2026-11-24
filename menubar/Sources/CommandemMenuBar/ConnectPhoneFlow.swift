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
    private let preview: Bool
    @ObservedObject private var supervisor = WebServerSupervisor.shared
    @Environment(\.dismiss) private var dismiss

    // The advertised bound URL (Tailscale MagicDNS else <hostname>.local:7375),
    // resolved once via `commandem pair --show-url` (the Go derivation), with a
    // Swift fallback. Used both to start the server and to DISCLOSE the address.
    @State private var boundURL = ""
    @AppStorage(WebServerPrefs.keepAvailableKey) private var keepAvailable = false
    @AppStorage(WebServerPrefs.allowLANKey) private var allowLAN = false

    // The advertised URL falls back to <hostname>.local when no Tailscale name
    // resolved; that address is only reachable with local network access on.
    private var tailscaleMissing: Bool {
        !boundURL.isEmpty && (boundURL.contains(".local:") || boundURL.contains("localhost"))
    }

    init(model: CommandemModel, preview: Bool = false) {
        self.model = model
        self.preview = preview
        _boundURL = State(initialValue: preview ? "http://studio.local:7375" : "")
    }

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
            Toggle("Allow devices on my local network", isOn: Binding(
                get: { preview ? false : allowLAN },
                set: { enabled in
                    guard !preview else { return }
                    allowLAN = enabled
                    // The bind is fixed at launch: restart so the change applies.
                    if supervisor.state.isActive {
                        supervisor.stop()
                        supervisor.start(
                            commandemPath: model.commandemPath,
                            boundURL: boundURL.isEmpty ? WebBoundURL.fallback() : boundURL,
                            allowLAN: enabled)
                    }
                }))
                .disabled(model.commandemPath == nil && !preview)
            Text("Off by default: only this Mac and Tailscale can connect. Turning it on lets any device on your local network reach the server over plain HTTP; the bearer token is still required.")
                .font(.caption).foregroundStyle(.secondary)
            Toggle("Keep phone access available", isOn: Binding(
                get: { preview ? false : keepAvailable },
                set: { enabled in
                    guard !preview else { return }
                    keepAvailable = enabled
                    if enabled {
                        supervisor.start(
                            commandemPath: model.commandemPath,
                            boundURL: boundURL.isEmpty ? WebBoundURL.fallback() : boundURL,
                            allowLAN: allowLAN)
                    } else {
                        supervisor.stop()
                    }
                }))
                .disabled(model.commandemPath == nil && !preview)
            Text("When enabled, Commandem restores this supervised server after the Mac app launches. Turning it off stops phone access now; paired-device tokens remain revocable below.")
                .font(.caption).foregroundStyle(.secondary)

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
        .task { if !preview { await resolveURL() } }
    }

    // The load-bearing security disclosure: the explicit Start press is the
    // authorization (no second modal), but the exposure MUST be stated, and the
    // exact bound address shown. No secret values are ever displayed.
    private var disclosure: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label("This exposes dispatch on your network", systemImage: "exclamationmark.shield")
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(StatusPalette.warn)
            Text("Starting the server makes Commandem reachable on this Mac and over Tailscale (not your local network unless you turn that on below) with dispatch enabled, so a paired phone can run mutating actions (ack, snooze, open, run, stop, kill) on your projects. Pairing uses a single-use code; only devices you pair get a token.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack(spacing: 4) {
                Text("Bound address:").font(.caption).foregroundStyle(.secondary)
                Text(boundURL.isEmpty ? "resolving…" : boundURL)
                    .font(.system(.caption, design: .monospaced))
                    .textSelection(.enabled)
            }
            if allowLAN {
                // Plain HTTP on the local network: the pairing code and bearer
                // token cross it unencrypted. Say so where the address shows.
                Text("Local network access is on. Connections on your local network use plain HTTP, so the pairing code and tokens are not encrypted in transit. Use it only on a network you trust.")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(StatusPalette.warn)
                    .fixedSize(horizontal: false, vertical: true)
            } else if tailscaleMissing {
                Text("Tailscale was not detected, so phone access works on this Mac only. Start Tailscale, or turn on local network access below.")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(StatusPalette.warn)
                    .fixedSize(horizontal: false, vertical: true)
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
                                     boundURL: boundURL.isEmpty ? WebBoundURL.fallback() : boundURL,
                                     allowLAN: allowLAN)
                } label: {
                    Label("Start pairing server", systemImage: "play.fill")
                }
                .buttonStyle(.borderedProminent)
                .disabled(model.commandemPath == nil && !preview)
            case .starting:
                ProgressView().controlSize(.small)
                Button("Stop", role: .destructive) { stopServer() }
            case .running:
                Button("Stop server", role: .destructive) { stopServer() }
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
        supervisor.updateBoundURL(next)
    }

    private func stopServer() {
        // A visible Stop is durable. Without this, the toggle could remain on
        // beside a stopped server and silently restart it on the next launch.
        keepAvailable = false
        supervisor.stop()
    }
}
