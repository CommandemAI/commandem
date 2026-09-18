import Foundation

struct HomeWidget: Identifiable, Equatable {
    /// compact = small controls; regular = natural; wide = spans both Home
    /// columns. None sets a minimum height: an empty section collapses so
    /// the masonry skips it.
    enum Size: String, CaseIterable { case compact, regular, wide }
    let id: String
    let title: String
    /// Retained for the layout tests' registry fixtures; not a layout floor.
    let minHeight: Double
    var sizes: [Size] = Size.allCases
    var defaultVisible: Bool = true
}

enum HomeWidgetRegistry {
    static let all: [HomeWidget] = [
        HomeWidget(id: "fleet", title: "Fleet", minHeight: 120),
        HomeWidget(id: "committee", title: "Committee audit", minHeight: 120),
        HomeWidget(id: "approvals", title: "Approvals", minHeight: 120),
        HomeWidget(id: "chats", title: "Live chats", minHeight: 120),
        HomeWidget(id: "messages", title: "Messages", minHeight: 120),
        HomeWidget(id: "memory", title: "Recent lessons", minHeight: 120),
        HomeWidget(id: "flow", title: "Live flow", minHeight: 120),
        HomeWidget(id: "branches", title: "Branches", minHeight: 120),
        HomeWidget(id: "usage", title: "Usage", minHeight: 120),
        HomeWidget(id: "inbox", title: "Inbox", minHeight: 120),
        HomeWidget(id: "nextaction", title: "Next action", minHeight: 120),
        HomeWidget(id: "stalled", title: "Stalled", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "repos", title: "Repositories", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "reminders", title: "Reminders", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "machine", title: "Machine and CLIs", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "monitors", title: "Monitors and deploys", minHeight: 120, defaultVisible: false),
        HomeWidget(id: "spend", title: "Spend", minHeight: 120, defaultVisible: false),
    ]
}

/// Order is array order. The same compact wire string is accepted by settings.toml.
struct HomeLayout: Equatable {
    static let key = "commandem.homeWidgets"
    struct Item: Identifiable, Equatable {
        let id: String
        var visible = true
        var size: HomeWidget.Size = .regular
    }
    var items: [Item]

    init(items: [Item] = []) { self.items = items }
    init(encoded: String) {
        items = encoded.split(separator: ",").compactMap { entry in
            let fields = entry.split(separator: ":", omittingEmptySubsequences: false)
            guard fields.count == 3, ["true", "false"].contains(fields[1]),
                  let size = HomeWidget.Size(rawValue: String(fields[2])) else { return nil }
            return Item(id: String(fields[0]), visible: fields[1] == "true", size: size)
        }
    }
    var encoded: String {
        items.map { "\($0.id):\($0.visible):\($0.size.rawValue)" }.joined(separator: ",")
    }
    func normalized(registry: [HomeWidget] = HomeWidgetRegistry.all) -> HomeLayout {
        var seen = Set<String>()
        let known = Set(registry.map(\.id))
        var result = items.filter { known.contains($0.id) && seen.insert($0.id).inserted }
        result += registry.filter { !seen.contains($0.id) }.map { Item(id: $0.id, visible: $0.defaultVisible) }
        return HomeLayout(items: result)
    }
    static func migrate(legacyOrder: String, legacyHidden: String = "",
                        registry: [HomeWidget] = HomeWidgetRegistry.all) -> HomeLayout {
        func list(_ raw: String) -> [String] {
            raw.split { $0 == "," || $0 == "\n" }.map { $0.trimmingCharacters(in: .whitespaces) }
        }
        let hidden = Set(list(legacyHidden))
        var layout = HomeLayout(items: (["inbox", "nextaction"] + list(legacyOrder)).map { Item(id: $0) }).normalized(registry: registry)
        for i in layout.items.indices where hidden.contains(layout.items[i].id) {
            layout.items[i].visible = false
        }
        return layout
    }
    func mounted(registry: [HomeWidget] = HomeWidgetRegistry.all) -> [Item] {
        normalized(registry: registry).items.filter(\.visible)
    }
    mutating func move(from offsets: IndexSet, to destination: Int) {
        guard destination >= 0, destination <= items.count,
              offsets.allSatisfy({ items.indices.contains($0) }) else { return }
        let moving = offsets.sorted().map { items[$0] }
        let target = destination - offsets.filter { $0 < destination }.count
        items = items.enumerated().filter { !offsets.contains($0.offset) }.map(\.element)
        items.insert(contentsOf: moving, at: target)
    }
    mutating func move(_ id: String, by delta: Int) {
        guard let index = items.firstIndex(where: { $0.id == id }),
              items.indices.contains(index + delta) else { return }
        let item = items.remove(at: index)
        items.insert(item, at: index + delta)
    }
    mutating func toggle(_ id: String) {
        guard let index = items.firstIndex(where: { $0.id == id }) else { return }
        items[index].visible.toggle()
    }
    mutating func resize(_ id: String, to size: HomeWidget.Size) {
        guard let index = items.firstIndex(where: { $0.id == id }) else { return }
        items[index].size = size
    }
}
