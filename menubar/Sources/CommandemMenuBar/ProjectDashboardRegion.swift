// Renders bounded dashboard facts and forwards scoped Find requests.
import AppKit
import Combine
import SwiftUI

/// Root owns controller identity, exact executable/mount context, selected-tab
/// and app/window visibility admission, invalidation, hide and deactivation.
/// This view never configures or changes the controller's visible lifetime.
@MainActor
struct ProjectDashboardRegion: View {
    let project: String
    @ObservedObject var controller: ProjectDashboardLoading.Controller
    let findPaneKey: String?
    let onOpenMissions: () -> Void
    let onOpenNews: () -> Void
    @Environment(\.colorScheme) private var colorScheme
    @StateObject private var memo = DashboardRegionMemo()
    @State private var query = ""
    @State private var findRequest: ProjectDashboardDocument.FindRequest? = nil
    @State private var findIssuer = UUID()
    @State private var findRevision: UInt64 = 0
    @FocusState private var findFocused: Bool

    init(project: String, controller: ProjectDashboardLoading.Controller,
         findPaneKey: String?, onOpenMissions: @escaping () -> Void,
         onOpenNews: @escaping () -> Void) {
        self.project = project
        _controller = ObservedObject(wrappedValue: controller)
        self.findPaneKey = findPaneKey
        self.onOpenMissions = onOpenMissions
        self.onOpenNews = onOpenNews
    }

    private var admitted: Bool {
        guard controller.isVisible, let context = controller.context else { return false }
        return context.project.utf8.elementsEqual(project.utf8)
    }
    private var displayed: ProjectDashboardSnapshot? {
        guard admitted, let value = controller.value,
              value.project.name.utf8.elementsEqual(project.utf8) else { return nil }
        return value
    }
    private var status: String {
        guard admitted else { return "Overview unavailable for this project" }
        if controller.phase == .waitingCleanup { return "Waiting for the current read to close" }
        if controller.failure != nil {
            return displayed == nil ? "Overview could not be loaded" : "Refresh unavailable; showing the previous observation"
        }
        return controller.phase == .loading ? "Refreshing saved observations…" : "Saved records, not live status"
    }
    private func headerValue(_ value: String?, bytes: Int = 96) -> String {
        guard let value, !value.isEmpty else { return "Unknown" }
        return ProjectDashboardDocument.bounded(value, bytes: bytes)
    }
    private var projectGitSummary: String {
        let name = headerValue(project)
        guard let git = displayed?.health.project?.git else { return name + " · Saved Git: Unknown" }
        let changes = git.dirtyFileCount.map(String.init) ?? "Unknown"
        return ProjectDashboardDocument.bounded(name + " · Branch: " + headerValue(git.branch)
            + " · Saved tree: " + (git.dirty ? "modified" : "clean")
            + " · Changes: " + changes + " · Ahead: \(git.ahead) · Behind: \(git.behind)", bytes: 384)
    }
    private var healthSourceSummary: String {
        guard let value = displayed else { return "Saved health: not available" }
        // Healthy and fresh says only how long ago; a problem says so plainly.
        let h = value.health
        let age = ProjectDashboardPresentation.age(h.asOf, now: Date())
        switch h.status.rawValue {
        case "available": return age.map { "Updated \($0)" } ?? "Saved health"
        case "stale": return "Saved health may be out of date" + (age.map { " (updated \($0))" } ?? "")
        case "missing": return "No saved health yet"
        default: return "Saved health: " + headerValue(h.status.rawValue, bytes: 48)
        }
    }
    private var style: ProjectDashboardDocument.Style {
        .init(key: .init("dashboard-region-system-v1-" + (colorScheme == .dark ? "dark" : "light")),
              body: .systemFont(ofSize: 12), heading: .systemFont(ofSize: 13, weight: .semibold),
              primary: .labelColor, secondary: .secondaryLabelColor,
              warning: .systemOrange, link: .controlAccentColor)
    }
    private func requestFind(_ step: Int) {
        guard displayed != nil, findRevision < UInt64.max - 1 else { return }
        let nextRevision = findRevision + 1
        guard let request = memo.requestFind(query, step: step, issuer: findIssuer,
            revision: nextRevision, project: project, controller: controller) else { return }
        findRevision = nextRevision
        findRequest = request
    }
    private func openFind() {
        guard displayed != nil else { return }
        findFocused = true // Existing mounted field; never focus a window.
    }
    private func invoke(_ invocation: ProjectDashboardDocument.Invocation) {
        guard let destination = memo.destination(invocation, project: project, controller: controller) else { return }
        switch destination {
        case .missions: onOpenMissions()
        case .news: onOpenNews()
        }
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Text("Overview").font(.headline)
                Text(status).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                Spacer(minLength: 8)
                Button { if admitted { controller.refresh() } } label: {
                    Label("Refresh", systemImage: "arrow.clockwise")
                }
                .disabled(!admitted || controller.phase == .waitingCleanup)
                .accessibilityIdentifier("project.dashboard.refresh")
            }
            .padding(.horizontal, 12)
            .frame(height: 36)
            VStack(alignment: .leading, spacing: 2) {
                Text(projectGitSummary).font(.caption).lineLimit(1)
                Text(healthSourceSummary).font(.caption2).foregroundStyle(.secondary).lineLimit(1)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 12).frame(height: 42)
            Divider()
            HStack(spacing: 8) {
                TextField("Find in Overview", text: Binding(get: { query }, set: { next in
                    let bounded = ProjectDashboardDocument.bounded(next, bytes: 256)
                    guard !query.utf8.elementsEqual(bounded.utf8) else { return }
                    query = bounded; requestFind(0) // Field editing intent only.
                }))
                    .textFieldStyle(.roundedBorder).focused($findFocused)
                    .onSubmit { requestFind(1) }
                    .accessibilityIdentifier("project.dashboard.find")
                Button { requestFind(-1) } label: { Image(systemName: "chevron.up") }
                    .help("Previous match")
                Button { requestFind(1) } label: { Image(systemName: "chevron.down") }
                    .help("Next match")
            }
            .disabled(displayed == nil || findRevision >= UInt64.max - 1)
            .help(findRevision >= UInt64.max - 1 ? "Find is unavailable for this Overview session." : "Find in Overview")
            .padding(.horizontal, 12)
            .frame(height: 38)
            Divider()
            // One document host, with no outer ScrollView or row view tree.
            ZStack {
                if let value = displayed, let context = controller.context {
                    ProjectDashboardDocument(
                        input: memo.input(value, context: context, controller: controller),
                        style: style, onAction: invoke, onFind: openFind, findRequest: findRequest)
                } else {
                    Text(status).font(.callout).foregroundStyle(.secondary)
                        .padding(16).frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityIdentifier("project.dashboard.region")
        .onChange(of: controller.context) { _, _ in
            query = ""; findRequest = nil; findFocused = false
        }
        .onReceive(NotificationCenter.default.publisher(for: .commandemRoadmapFind)) { note in
            guard let key = findPaneKey, let target = note.userInfo?["pane"] as? String,
                  key.utf8.elementsEqual(target.utf8) else { return }
            openFind()
        }
        .onDisappear {
            // Local presentation retirement only; root owns the controller.
            memo.retire(); query = ""; findRequest = nil; findFocused = false
        }
    }
}

/// Non-publishing bounded presentation memo; mutating it creates no SwiftUI
/// state publication during render. Its keys are UI tokens, never source IDs.
@MainActor
private final class DashboardRegionMemo: ObservableObject {
    typealias Document = ProjectDashboardDocument
    typealias Controller = ProjectDashboardLoading.Controller
    enum Destination { case missions, news }
    private var context: Controller.Context?
    private var owner: ObjectIdentifier?
    private var serial: Int?
    private var snapshot: ProjectDashboardSnapshot?
    private var cached: Document.Input?
    private var projectKey = Document.Key(UUID().uuidString)
    private let missionsKey = Document.Key("local-missions")
    private let newsKey = Document.Key("local-news")

    func input(_ value: ProjectDashboardSnapshot, context: Controller.Context,
               controller: Controller) -> Document.Input {
        let sameScope = self.context == context && owner == ObjectIdentifier(controller)
        let nextSerial = controller.counts.valuePublications
        if sameScope, serial == nextSerial, snapshot == value, let cached { return cached }
        if !sameScope { projectKey = Document.Key(UUID().uuidString) }
        self.context = context; owner = ObjectIdentifier(controller)
        serial = nextSerial; snapshot = value
        let navigation: [Document.Section: Document.Action] = [
            .needsYou: .init(id: .init("unavailable-inbox"), title: "Open Inbox", enabled: false,
                            unavailableReason: "An exact-project Inbox destination is unavailable"),
            .tracker: .init(id: .init("unavailable-lane"), title: "Open existing lane", enabled: false,
                           unavailableReason: "The exact existing lane and native route are not bound; Steer and Stop are unavailable"),
            .nowNext: .init(id: missionsKey, title: "Open Missions", enabled: true, unavailableReason: nil),
            .news: .init(id: newsKey, title: "Open News", enabled: true, unavailableReason: nil),
            .health: .init(id: .init("unavailable-health"), title: "Open Health", enabled: false,
                          unavailableReason: "An exact-project Health destination is unavailable")
        ]
        // observed_at is currently part of Snapshot equality. A collection-only
        // change advances this token and re-renders; no semantic suppression claim.
        let next = ProjectDashboardPresentation.make(value, project: projectKey,
            publication: .init(UUID().uuidString), navigation: navigation)
        cached = next
        return next
    }
    func destination(_ invocation: Document.Invocation, project: String,
                     controller: Controller) -> Destination? {
        guard controller.isVisible, let current = controller.context,
              current.project.utf8.elementsEqual(project.utf8), context == current,
              owner == ObjectIdentifier(controller), serial == controller.counts.valuePublications,
              let value = controller.value, value.project.name.utf8.elementsEqual(project.utf8),
              snapshot == value, let cached,
              cached.project == invocation.project, cached.publication == invocation.publication,
              let section = cached.sections.first(where: { $0.section == invocation.section }),
              section.blocks.contains(where: {
                  $0.id == invocation.block && $0.action?.id == invocation.action
                      && $0.action?.enabled == true && $0.action?.unavailableReason == nil
              }) else { return nil }
        switch invocation.section {
        case .nowNext where invocation.action == missionsKey: return .missions
        case .news where invocation.action == newsKey: return .news
        default: return nil // No run/receipt/lane/provider/URL/Steer/Stop dispatch.
        }
    }
    func requestFind(_ query: String, step: Int, issuer: UUID, revision: UInt64, project: String,
                     controller: Controller) -> Document.FindRequest? {
        guard revision > 0, revision < UInt64.max,
              controller.isVisible, let current = controller.context,
              current.project.utf8.elementsEqual(project.utf8), context == current,
              owner == ObjectIdentifier(controller), serial == controller.counts.valuePublications,
              let value = controller.value, value.project.name.utf8.elementsEqual(project.utf8),
              snapshot == value, let cached else { return nil }
        return .init(id: UUID(), issuer: issuer, revision: revision, project: cached.project,
                     query: Document.bounded(query, bytes: 256), step: step)
    }
    func retire() {
        cached = nil; snapshot = nil; context = nil; owner = nil; serial = nil
        projectKey = Document.Key(UUID().uuidString)
    }
}
