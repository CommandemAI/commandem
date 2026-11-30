import AppKit
import SwiftUI

struct CoordinationTileData: Equatable {
    let project: String
    let slots: [WorkbenchLane]?
    enum Squadron: Equatable {
        case unknown, none, detailUnavailable
        case observed(SquadronJSON)
    }
    var squadron: Squadron = .unknown
}

// One bounded, selectable text document. Nil from an older CLI means unknown;
// a member's reported status never substitutes for an observed workbench state.
enum CoordinationDocument {
    static let identifier = "coordination.document"
    static let slotCap = 24
    static let memberCap = 24

    static func lines(_ data: CoordinationTileData) -> [String] {
        var out = ["Coordination · \(fact(data.project, cap: 50))", "Workbenches"]
        if let slots = data.slots {
            if slots.isEmpty { out.append("No workbenches") }
            for slot in slots.prefix(slotCap) {
                let owner = ownerLabel(slot.owner)
                let state = fact(slot.state, cap: 24)
                var fields = [fact(slot.agent, cap: 40), "owner \(owner)", "state \(state)"]
                if let age = ageLabel(slot.age_seconds) { fields.append("age \(age)") }
                if let task = value(slot.task) { fields.append("task \(fact(task, cap: 85))") }
                if fields.count == 3 { fields.append("task and age unavailable") }
                out.append(fields.joined(separator: " · "))
            }
            if slots.count > slotCap { out.append("\(slots.count - slotCap) additional workbenches") }
        } else {
            out.append("Workbench details unavailable")
        }
        switch data.squadron {
        case .observed(let squadron):
            let source = squadron.open == false ? "Latest squadron" : "Latest open squadron"
            out += ["\(source) · \(fact(squadron.title.isEmpty ? squadron.id : squadron.title, cap: 64))",
                    closeLabel(squadron)]
            for member in squadron.members.prefix(memberCap) {
                let current = value(member.last_commit?.sha)
                let departed = value(member.departure_head)
                let head = current.map { "head \(fact($0, cap: 12))" }
                    ?? departed.map { "departure head \(fact($0, cap: 12))" } ?? "head unknown"
                out.append("\(fact(member.id, cap: 42)) · \(head) · workbench \(fact(member.workspace?.state, cap: 24))")
            }
            if squadron.members.count > memberCap { out.append("\(squadron.members.count - memberCap) additional members") }
        case .none: out.append("No open or recently closed squadron found")
        case .unknown: out.append("Squadron status unknown")
        case .detailUnavailable: out.append("Squadron detail unavailable")
        }
        return out
    }

    private static func closeLabel(_ squadron: SquadronJSON) -> String {
        if squadron.open == false { return "Squadron closed" }
        if squadron.auto_close_queue_pending == true { return "Auto-close waiting · unfinished planned tasks" }
        if let blocker = squadron.auto_close_blockers?.first {
            let more = (squadron.auto_close_blockers?.count ?? 1) - 1
            let suffix = more > 0 ? " (+\(more) more)" : ""
            return "Auto-close waiting · \(fact(blocker.member, cap: 42)) · \(fact(blocker.reason, cap: 100))\(suffix)"
        }
        if squadron.auto_close_ready == true {
            guard let deferral = squadron.auto_close_deferred else { return "Auto-close ready" }
            let reason = deferral.whole_tick ? "Lookout skipped the tick due to load" : "deferred by Lookout load"
            var label = "Auto-close ready · \(reason)"
            if let load = deferral.load_per_core, let limit = deferral.reconciliation_limit_per_core {
                label += String(format: " (%.1f per core, reconciliation limit %.1f)", load, limit)
            }
            return label
        }
        return "Auto-close status unknown"
    }

    private static func ownerLabel(_ owner: WorkbenchLane.Owner?) -> String {
        switch (value(owner?.agent), value(owner?.account)) {
        case (let agent?, let account?): return "\(fact(agent, cap: 30)) (\(fact(account, cap: 42)))"
        case (let agent?, nil): return fact(agent, cap: 42)
        case (nil, let account?): return fact(account, cap: 42)
        default: return "unknown"
        }
    }

    private static func ageLabel(_ seconds: Int?) -> String? {
        guard let seconds, seconds >= 0 else { return nil }
        if seconds < 60 { return "\(seconds)s" }
        if seconds < 3600 { return "\(seconds / 60)m" }
        if seconds < 86_400 { return "\(seconds / 3600)h" }
        return "\(seconds / 86_400)d"
    }

    private static func value(_ text: String?) -> String? {
        guard let text else { return nil }
        let value = text.trimmingCharacters(in: .whitespacesAndNewlines)
        return value.isEmpty ? nil : value
    }

    private static func fact(_ text: String?, cap: Int) -> String {
        guard let text = value(text) else { return "unknown" }
        return BridgeDoc.clip(text.components(separatedBy: .newlines).joined(separator: " "), cap)
    }
}

struct CoordinationTileDocument: View {
    let lines: [String]
    @Environment(\.overviewAppearance) private var appearance

    init(lines: [String]) { self.lines = lines }
    init(data: CoordinationTileData) { self.init(lines: CoordinationDocument.lines(data)) }

    var body: some View {
        let paragraph: NSParagraphStyle = {
            let style = NSMutableParagraphStyle()
            style.lineSpacing = 4
            return style
        }()
        let text = NSAttributedString(string: lines.joined(separator: "\n"), attributes: [
            .font: NSFont.systemFont(ofSize: 11.5),
            .foregroundColor: NSColor(appearance.primary),
            .paragraphStyle: paragraph,
        ])
        PaneTextDocument(text: text, identifier: CoordinationDocument.identifier)
            .frame(height: min(CGFloat(lines.count * 18 + 28), 232))
            .overviewCardSurface()
    }
}

@MainActor
struct CoordinationTile: View {
    let project: String?
    let commandemPath: String?
    let workbenches: WorkbenchLaneCache?

    #if DEBUG
    static var liveFixture: CoordinationTileData?
    #endif

    private var preview: CoordinationTileData? {
        #if DEBUG
        Self.liveFixture
        #else
        nil
        #endif
    }

    private struct Request: Equatable {
        let project: String
        let squadronID: String?
        let commandemPath: String
    }

    @State private var lastProject: String?
    @State private var received: (request: Request, squadron: CoordinationTileData.Squadron)?

    var body: some View {
        if let preview {
            CoordinationTileDocument(data: preview)
        } else if let workbenches, let request = request(workbenches) {
            let slots = workbenches.lanes[request.project]
            let squadron = received?.request == request ? received?.squadron ?? .unknown : .unknown
            CoordinationTileDocument(data: CoordinationTileData(project: request.project, slots: slots, squadron: squadron))
                .task(id: request) { await load(request, workbenches: workbenches) }
        } else if workbenches != nil && commandemPath != nil {
            CoordinationTileDocument(lines: ["Select a project to see workbench and squadron coordination."])
        }
    }

    private func request(_ workbenches: WorkbenchLaneCache) -> Request? {
        guard let commandemPath else { return nil }
        let open = SquadronStore.shared.openSquadrons
        guard let named = project ?? open.first?.project ?? lastProject, !named.isEmpty else { return nil }
        let scope = workbenches.lanes.first(where: { base, lanes in
            lanes.contains { $0.projectName(base: base) == named }
        })?.key ?? named
        return Request(project: scope, squadronID: open.first(where: { $0.project == scope })?.id,
                       commandemPath: commandemPath)
    }

    private func load(_ request: Request, workbenches: WorkbenchLaneCache) async {
        if lastProject != request.project { lastProject = request.project }
        while !Task.isCancelled {
            workbenches.fetchIfNeeded(project: request.project, commandemPath: request.commandemPath)
            let squadron = await CoordinationTileData.loadSquadron(
                commandemPath: request.commandemPath, project: request.project, activeID: request.squadronID
            )
            guard !Task.isCancelled else { return }
            if received?.request != request || received?.squadron != squadron {
                received = (request, squadron)
            }
            do { try await Task.sleep(for: .seconds(60)) }
            catch { return }
        }
    }
}

extension CoordinationTileData {
    static func loadSquadron(commandemPath: String, project: String, activeID: String?) async -> Squadron {
        let id: String
        if let activeID {
            id = activeID
        } else {
            guard let boards = await SquadronStore.load(
                commandemPath: commandemPath, brief: true, replay: true,
                project: project, closedLimit: 1
            ), !Task.isCancelled else { return .unknown }
            let scoped = boards.filter { $0.project == project }
            guard let newest = scoped.first(where: { $0.open != false }) ?? scoped.first else { return .none }
            id = newest.id
        }
        guard let detail = await SquadronStore.loadDetail(
            commandemPath: commandemPath, project: project, id: id, includeClosed: true
        ) else { return .detailUnavailable }
        return .observed(detail)
    }
}
