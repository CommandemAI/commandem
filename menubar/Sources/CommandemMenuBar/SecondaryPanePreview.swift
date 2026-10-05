import Foundation

/// A preview borrows the secondary slot. Its first origin survives replacement
/// previews; an explicit layout change discards it. Optional content is part
/// of the origin so an implicit companion and a hidden slot remain distinct.
struct SecondaryPanePreview {
    struct Layout: Equatable {
        var content: PaneContent?
        var followsSelection: Bool
        var companionHidden: Bool
        var durableContent: String
    }

    private(set) var origin: Layout?
    private var restoring: Layout?

    mutating func open(_ content: PaneContent, from layout: Layout) -> PaneContent {
        switch content {
        case .file, .image:
            if origin == nil, layout.content != content { origin = layout }
            restoring = nil
        case .project:
            discard()
        }
        return content
    }

    mutating func close() -> Layout? {
        guard let layout = origin else { return nil }
        origin = nil
        restoring = layout
        return layout
    }

    /// Consume the restore echo before the window's durable-layout observer
    /// treats it as a fresh project selection or a whole-pane dismissal.
    mutating func observe(_ content: PaneContent?) -> Layout? {
        if let layout = restoring, layout.content == content {
            restoring = nil
            return layout
        }
        switch content {
        case .file, .image: break
        case .project, nil: discard()
        }
        return nil
    }

    mutating func followSelection(_ selection: String, previous: String?) {
        guard var layout = origin, case .project(let pinned)? = layout.content,
              CommandemWindowView.secondPaneShouldFollow(
                follows: layout.followsSelection, sel: selection,
                lastProject: previous, pinned: pinned) else { return }
        layout.content = .project(selection)
        layout.durableContent = PaneContent.project(selection).encoded
        origin = layout
    }

    mutating func discard() {
        origin = nil
        restoring = nil
    }
}
