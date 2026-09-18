import Foundation
import SwiftUI

struct MachineWidgetProcess: Decodable, Equatable {
    let pid: Int
    let cpu_pct: Double
    let rss_mb: Double
    let command: String
    let ours: Bool
}
struct MachineWidgetPressure: Decodable, Equatable {
    let load_per_core: Double
    let mem_used_pct: Double
    let saturated: Bool
    var top: [MachineWidgetProcess]?
}
struct MachineWidgetRow: Decodable, Equatable {
    let name: String
    var installed: String? = nil
    var latest: String? = nil
    let behind: Bool
    let status: String
    var note: String? = nil
}
struct MachinePressureEnvelope: Decodable { let pressure: MachineWidgetPressure }
struct MachineCLIsEnvelope: Decodable { let clis: [MachineWidgetRow]? }
struct MachineWidgetData: Equatable {
    let pressure: MachineWidgetPressure?
    let clis: [MachineWidgetRow]?
}
enum MachineWidgetDocument {
    static func render(_ rows: MachineWidgetData) -> AttributedString {
        var doc = AttributedString()
        if let p = rows.pressure {
            doc.append(AttributedString(String(format: "Load/core %.2f · memory %.0f%% · %@\n", p.load_per_core, p.mem_used_pct, p.saturated ? "SATURATED" : "comfortable")))
            for process in (p.top ?? []).prefix(3) {
                doc.append(AttributedString(String(format: "%@ [%d] · %.0f%% CPU · %.0f MB%@\n", process.command, process.pid, process.cpu_pct, process.rss_mb, process.ours ? " · ours" : "")))
            }
        } else { doc.append(AttributedString("Machine pressure unavailable.\n")) }
        if let clis = rows.clis {
            if clis.isEmpty { doc.append(AttributedString("No CLI status available.\n")) }
            for cli in clis {
                doc.append(AttributedString("\(cli.name) · \(cli.installed ?? "not installed") · latest \(cli.latest ?? "unknown") · \(cli.behind ? "update available" : "no known drift") · \(cli.status)\(cli.note.map { " · " + $0 } ?? "")\n"))
            }
        } else { doc.append(AttributedString("CLI status unavailable.\n")) }
        return doc
    }
}

struct MachineWidget: View {
    let rows: MachineWidgetData?
    let onOpen: () -> Void
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button(action: onOpen) { Label("Machine and CLIs", systemImage: "desktopcomputer") }.buttonStyle(.plain)
            Text(rows.map { MachineWidgetDocument.render($0) } ?? AttributedString("Machine and CLIs unavailable. Waiting for local data."))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
        }.padding(12)
    }
}
