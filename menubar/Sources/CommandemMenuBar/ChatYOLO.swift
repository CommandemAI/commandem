import AppKit
import Foundation

/// YOLO for a Claude Custom auto tab (Mission m-9f0d252a). The app is the
/// owner's channel: it writes `{"type":"yolo",...}` on the chat process's
/// stdin. The Go gate holds YOLO in memory, writes the record, enforces the
/// expiry, and refuses agent runs, plugins and non-Custom-auto tabs.
/// Text comes from contract/vocab.json `yolo_labels` (pinned by a test).
enum ChatYOLO {
    static let labels: [String: String] = [
        "toggle": "YOLO",
        "sheet_title": "Turn on YOLO?",
        "sheet_body": "Agents will run blocked commands without asking, including other agent tools, history rewrites, remote shells, cloud tools, and changes to git hooks and agent settings. Your Deny rules still apply. Publishing and going public stay blocked when Commandem recognizes them. Erasing your home folder or a disk and changing Commandem's own permission files still ask you first. YOLO ends if Commandem restarts. Publishing checks are best effort: they read shell commands by name, so agent and MCP tools are not checked.",
        "sheet_confirm": "Turn on YOLO",
        "sheet_cancel": "Cancel",
        "ends_1h": "In 1 hour",
        "ends_4h": "In 4 hours",
        "ends_none": "When I turn it off",
    ]

    /// The row shows only where the gate can admit YOLO: a Claude chat in
    /// bypassPermissions launched with the full (Custom auto) tier, never in an
    /// unattended agent run. Mirrors internal/agents yoloAdmitted.
    static func available(agent: String, mode: String, autonomy: String?, unattended: Bool) -> Bool {
        agent == "claude" && mode == "bypassPermissions" && autonomy == "full" && !unattended
    }

    /// Any YOLO notice except the start notice means YOLO is off for this tab.
    static func endsYOLO(_ notice: String) -> Bool {
        notice.hasPrefix("YOLO") && !notice.hasPrefix("YOLO is on")
    }

    /// The stdin line. `expiry` is one of 1h, 4h, none (until_i_leave needs
    /// the heartbeat, which is not sent yet, so it is not offered).
    static func line(on: Bool, expiry: YOLOExpiryVocab, id: String, now: Date) -> Data {
        var payload: [String: Any] = ["type": "yolo", "op": on ? "on" : "off"]
        if on {
            let iso = ISO8601DateFormatter()
            var grant: [String: Any] = ["id": id, "scope": YOLOScopeVocab.tab.rawValue,
                                        "created_at": iso.string(from: now)]
            switch expiry {
            case .oneHour: grant["expires_at"] = iso.string(from: now.addingTimeInterval(3600))
            case .fourHours: grant["expires_at"] = iso.string(from: now.addingTimeInterval(4 * 3600))
            case .none, .untilILeave: break
            }
            payload["grant"] = grant
        }
        var data = (try? JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys])) ?? Data()
        data.append(0x0A)
        return data
    }

    /// The owner's confirmation. Returns the chosen expiry, or nil on cancel.
    @MainActor static func confirm() -> YOLOExpiryVocab? {
        let alert = NSAlert()
        alert.messageText = labels["sheet_title"] ?? ""
        alert.informativeText = labels["sheet_body"] ?? ""
        let choices: [(String, YOLOExpiryVocab)] = [
            (labels["ends_1h"] ?? "", .oneHour), (labels["ends_4h"] ?? "", .fourHours),
            (labels["ends_none"] ?? "", .none)]
        let popup = NSPopUpButton(frame: NSRect(x: 0, y: 0, width: 220, height: 24), pullsDown: false)
        popup.addItems(withTitles: choices.map(\.0))
        alert.accessoryView = popup
        alert.addButton(withTitle: labels["sheet_confirm"] ?? "")
        alert.addButton(withTitle: labels["sheet_cancel"] ?? "")
        guard alert.runModal() == .alertFirstButtonReturn else { return nil }
        return choices[max(0, popup.indexOfSelectedItem)].1
    }
}

extension CommandemChat {
    /// Turns YOLO on (after the owner confirms) or off for this tab.
    @MainActor func toggleYOLO() {
        guard !CommandemChat.isUnattendedAgentRun else { return }
        let line: Data
        if yoloActive {
            line = ChatYOLO.line(on: false, expiry: .none, id: "", now: Date())
            yoloActive = false
        } else {
            guard let expiry = ChatYOLO.confirm() else { return }
            line = ChatYOLO.line(on: true, expiry: expiry, id: "yolo-" + UUID().uuidString, now: Date())
            yoloActive = true
        }
        if !writeControlLine(line) { yoloActive = false }
    }

    /// A YOLO end notice from the gate turns the menu check off.
    func noteYOLONotice(_ text: String) {
        if ChatYOLO.endsYOLO(text) { yoloActive = false }
    }
}
