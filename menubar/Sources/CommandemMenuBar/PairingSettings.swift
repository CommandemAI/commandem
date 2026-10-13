import AppKit
import CoreImage
import CoreImage.CIFilterBuiltins
import SwiftUI

// Devices & pairing: the Mac-side GUI for `commandem pair`. Shell-the-CLI, no
// business logic Swift-side -- "Pair a device" shells `pair --json` (the code is
// armed server-side, single-use, TTL'd), and the panel renders its OWN crisp QR
// from the returned payload so a phone can scan without a terminal. The device
// list + revoke are `pair --list --json` / `pair --revoke <name>`.
//
// The web server must be running for a scan to complete (the phone POSTs
// /api/pair); the panel says so rather than letting a scan silently fail.

struct PairInfo: Decodable {
    let url: String
    let code: String
    let payload: String
    let expiresAt: String?
    let ttlSeconds: Int?
    enum CodingKeys: String, CodingKey {
        case url, code, payload
        case expiresAt = "expires_at"
        case ttlSeconds = "ttl_seconds"
    }
}

struct PairedDevice: Decodable, Identifiable {
    let name: String
    let created: String
    let lastSeen: String?
    var id: String { name }
    enum CodingKeys: String, CodingKey {
        case name, created
        case lastSeen = "last_seen"
    }
}

struct PairingSection: View {
    let model: CommandemModel
    @State private var pairing: PairInfo?
    @State private var countdown: PairingCountdownPolicy.State?
    @State private var devices: [PairedDevice] = []
    @State private var status = ""
    @State private var busy = false
    @State private var deviceName = "iPhone"

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            // Pair a new device.
            HStack(alignment: .top, spacing: 16) {
                VStack(alignment: .leading, spacing: 8) {
                    HStack {
                        TextField("Device name", text: $deviceName)
                            .frame(maxWidth: 160)
                        Button("Pair a device…") { armPairing() }.disabled(busy)
                        if busy { ProgressView().controlSize(.small) }
                    }
                    Text("Generates a single-use code (valid 5 min). Open the Commandem iOS app and scan the QR, or type the URL + code by hand. Left open, Commandem refreshes it automatically.")
                        .font(.caption).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                    if let p = pairing {
                        Divider()
                        Text("URL:  \(p.url)").font(.system(.caption, design: .monospaced)).textSelection(.enabled)
                        Text("Code: \(p.code)").font(.system(.callout, design: .monospaced)).bold().textSelection(.enabled)
                    }
                }
                if let countdown {
                    // The ticking leaf: countdown text, QR (dimmed once
                    // inactive), and the cap-reached "Generate new code"
                    // button. Everything time-dependent lives IN this leaf
                    // (PairingCountdownView owns its own per-second .task
                    // loop) so this pane's body never re-renders on the
                    // clock -- CLAUDE.md's render-performance doctrine.
                    PairingCountdownView(
                        state: countdown,
                        deviceNames: devices.map(\.name),
                        qrImage: pairing.flatMap { Self.qrImage(from: $0.payload) },
                        onAutoRearmDue: { await autoRearmCode() },
                        onPaired: { name in status = "Paired \(name)." },
                        onGenerateNewCode: { armPairing() }
                    )
                }
            }

            Divider()

            // Paired devices.
            HStack {
                Text("Paired devices").font(.subheadline.weight(.medium))
                Spacer()
                Button("Refresh") { Task { await reloadDevices() } }.disabled(busy)
            }
            if devices.isEmpty {
                Text("No paired devices yet.").font(.caption).foregroundStyle(.secondary)
            } else {
                ForEach(devices) { d in
                    HStack {
                        VStack(alignment: .leading, spacing: 1) {
                            Text(d.name).font(.body)
                            Text(d.lastSeen.map { "Last seen \($0)" } ?? "Never seen since pairing")
                                .font(.caption2).foregroundStyle(.secondary)
                        }
                        Spacer()
                        Button(role: .destructive) { revoke(d.name) } label: {
                            Image(systemName: "trash")
                        }.buttonStyle(.borderless).disabled(busy)
                    }
                    .padding(.vertical, 2)
                }
            }

            if !status.isEmpty {
                Text(status).font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        // Snapshot fixtures must stay deterministic and must never read the
        // owner's paired-device ledger into an image artifact.
        .task { if !isSnapshotting { await reloadDevices() } }
        // While a pairing session is armed, poll the device list at a modest
        // 3s cadence so PairingCountdownView notices a newly-paired device
        // promptly (it compares against devices.map(\.name) every tick).
        // Keyed on "is a session active" rather than the countdown VALUE, so
        // this loop keeps running across an auto-rearm instead of
        // restarting every 5 minutes. Snapshot fixtures never poll live
        // state.
        .task(id: countdown != nil) {
            guard countdown != nil, !isSnapshotting else { return }
            while !Task.isCancelled {
                do {
                    try await Task.sleep(nanoseconds: 3_000_000_000)
                } catch {
                    return
                }
                guard !Task.isCancelled else { return }
                await reloadDevices()
            }
        }
    }

    // qrImage renders the pairing payload to a crisp black/white QR (CoreImage,
    // no dependency). Scaled up nearest-neighbour so the modules stay sharp.
    static func qrImage(from string: String) -> NSImage? {
        let filter = CIFilter.qrCodeGenerator()
        filter.message = Data(string.utf8)
        filter.correctionLevel = "M"
        guard let ci = filter.outputImage else { return nil }
        let scaled = ci.transformed(by: CGAffineTransform(scaleX: 10, y: 10))
        let ctx = CIContext()
        guard let cg = ctx.createCGImage(scaled, from: scaled.extent) else { return nil }
        return NSImage(cgImage: cg, size: NSSize(width: scaled.extent.width, height: scaled.extent.height))
    }

    /// armPairing is the MANUAL path: "Pair a device…" and "Generate new
    /// code" both call it, and both mean "start a fresh pairing session" --
    /// a fresh baseline (so an already-paired device from a PRIOR session
    /// can't falsely trigger success again) and a reset auto-refresh cap.
    private func armPairing() {
        Task {
            busy = true; status = ""
            let args = ["pair", "--json"] + (deviceName.isEmpty ? [] : ["--name", deviceName])
            let r = await CommandemExec.capture(commandemPath: model.commandemPath, args)
            if r.ok, let data = r.output.data(using: .utf8),
               let info = try? JSONDecoder().decode(PairInfo.self, from: data) {
                pairing = info
                countdown = .initial(
                    expiresAt: Date().addingTimeInterval(TimeInterval(info.ttlSeconds ?? 300)),
                    currentDeviceNames: devices.map(\.name))
                status = "Scan the QR with the Commandem app. The web server must be running (`commandem web --token-file … --allow-dispatch`)."
            } else {
                status = "Couldn't arm pairing: \(r.output.trimmingCharacters(in: .whitespacesAndNewlines))"
            }
            busy = false
        }
    }

    /// autoRearmCode is the AUTOMATIC path PairingCountdownView calls when a
    /// code expires and the auto-refresh cap hasn't been reached. Unlike
    /// armPairing(), it ADVANCES the existing countdown state
    /// (afterAutoRearm) rather than resetting it -- the whole point of the
    /// cap is that it must not reset on every refresh, and the baseline
    /// must stay "devices present when this SESSION started", not "devices
    /// present at the last refresh".
    private func autoRearmCode() async {
        guard let current = countdown else { return }
        busy = true
        let args = ["pair", "--json"] + (deviceName.isEmpty ? [] : ["--name", deviceName])
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, args)
        if r.ok, let data = r.output.data(using: .utf8),
           let info = try? JSONDecoder().decode(PairInfo.self, from: data) {
            pairing = info
            countdown = current.afterAutoRearm(
                expiresAt: Date().addingTimeInterval(TimeInterval(info.ttlSeconds ?? 300)))
        } else {
            status = "Couldn't refresh the pairing code automatically: \(r.output.trimmingCharacters(in: .whitespacesAndNewlines))"
        }
        busy = false
    }

    private func revoke(_ name: String) {
        Task {
            busy = true
            let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["pair", "--revoke", name])
            status = r.ok ? "Revoked \(name)." : "Failed to revoke \(name): \(r.output.trimmingCharacters(in: .whitespacesAndNewlines))"
            await reloadDevices()
            busy = false
        }
    }

    private func reloadDevices() async {
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["pair", "--list", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8) else { return }
        struct Envelope: Decodable { let devices: [PairedDevice]? }
        if let env = try? JSONDecoder().decode(Envelope.self, from: data) {
            devices = env.devices ?? []
        }
    }
}
