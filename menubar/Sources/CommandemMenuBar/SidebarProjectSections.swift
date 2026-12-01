import SwiftUI

struct SidebarProjectSection: Identifiable {
    let id: String
    let title: String
    let projects: [CommandemProject]

    init(_ title: String, projects: [CommandemProject], id: String? = nil) {
        self.id = id ?? title
        self.title = title
        self.projects = projects
    }

    static func status(
        projects: [CommandemProject],
        pinned: Set<String>,
        waiting: [CommandemProject],
        active: [CommandemProject],
        idle: [CommandemProject],
        arrange: ([CommandemProject]) -> [CommandemProject]
    ) -> [Self] {
        var smartGroups: [String: [CommandemProject]] = [:]
        for project in projects {
            for name in Set(project.smartGroups ?? []) {
                smartGroups[name, default: []].append(project)
            }
        }
        return [
            Self("Pinned", projects: arrange(projects.filter { pinned.contains($0.name) }))
        ] + smartGroups.keys.sorted().map { name in
            Self("◈ " + name, projects: arrange(smartGroups[name] ?? []), id: "smart:" + name)
        } + [
            Self(BucketLabel.attention.long, projects: waiting),
            Self("Active", projects: active),
            Self("Idle", projects: idle)
        ]
    }

    /// A project can belong to several tags or smart groups. The first
    /// visible section owns its avatar, and empty sections leave no divider.
    static func compact(_ sections: [Self], isVisible: (CommandemProject) -> Bool) -> [Self] {
        var seen = Set<String>()
        return sections.compactMap { section in
            let projects = section.projects.filter { isVisible($0) && seen.insert($0.name).inserted }
            guard !projects.isEmpty else { return nil }
            return Self(section.title, projects: projects, id: section.id)
        }
    }
}

struct SidebarRailGroupDivider: View {
    let title: String

    var body: some View {
        Divider()
            .padding(.horizontal, 10)
            .padding(.vertical, 4)
            .contentShape(Rectangle())
            .help(title)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(title)
            .accessibilityAddTraits(.isHeader)
    }
}

struct SidebarRailProjectList<Row: View>: View {
    let sections: [SidebarProjectSection]
    @ViewBuilder let row: (CommandemProject) -> Row

    var body: some View {
        // List ignores hidden indicators with the macOS always-show setting.
        ScrollView(.vertical, showsIndicators: false) {
            LazyVStack(spacing: 0) {
                ForEach(sections) { section in
                    SidebarRailGroupDivider(title: section.title)
                    ForEach(section.projects) { project in
                        row(project)
                    }
                }
            }
        }
        .themedListBackground(.sidebar)
    }
}
