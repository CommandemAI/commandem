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
    enum CodingKeys: String, CodingKey {
        case url, code, payload
        case expiresAt = "expires_at"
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
                    Text("Generates a single-use code (valid 2 min). Open the Commandem iOS app and scan the QR, or type the URL + code by hand.")
                        .font(.caption).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                    if let p = pairing {
                        Divider()
                        Text("URL:  \(p.url)").font(.system(.caption, design: .monospaced)).textSelection(.enabled)
                        Text("Code: \(p.code)").font(.system(.callout, design: .monospaced)).bold().textSelection(.enabled)
                        if let exp = p.expiresAt {
                            Text("Expires \(exp)").font(.caption2).foregroundStyle(.secondary)
                        }
                    }
                }
                if let p = pairing, let img = Self.qrImage(from: p.payload) {
                    Image(nsImage: img)
                        .interpolation(.none)
                        .resizable()
                        .frame(width: 132, height: 132)
                        .background(Color.white)
                        .cornerRadius(6)
                        .overlay(RoundedRectangle(cornerRadius: 6).stroke(.quaternary))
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

    private func armPairing() {
        Task {
            busy = true; status = ""
            let args = ["pair", "--json"] + (deviceName.isEmpty ? [] : ["--name", deviceName])
            let r = await CommandemExec.capture(commandemPath: model.commandemPath, args)
            if r.ok, let data = r.output.data(using: .utf8),
               let info = try? JSONDecoder().decode(PairInfo.self, from: data) {
                pairing = info
                status = "Scan the QR with the Commandem app. The web server must be running (`commandem web --token-file … --allow-dispatch`)."
            } else {
                status = "Couldn't arm pairing: \(r.output.trimmingCharacters(in: .whitespacesAndNewlines))"
            }
            busy = false
        }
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
