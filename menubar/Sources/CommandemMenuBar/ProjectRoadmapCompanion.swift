import SwiftUI

/// Shared by the real companion branch and its finite mounted fixtures. News
/// stays below the existing pane host boundary, never in that host's identity.
struct ProjectRoadmapCompanion: View {
    let project: String
    let model: CommandemModel
    let full: Bool
    let onClose: () -> Void
    let onOpenFull: () -> Void
    var preview: RoadmapPreview? = nil
    var previewSelect: Int? = nil
    var newsConfiguration: ProjectNewsViewConfiguration? = nil
    /// Forces the full-companion Roadmap's starting tab (Mission:
    /// m-6719091c, Phase B); unused by the glance branch, which has no
    /// tabs. Fixture-only -- never set by a real call site.
    var previewTab: RoadmapTab? = nil

    var body: some View {
        let _ = CompanionRenderer.note(full: full)
        if full {
            RoadmapView(project: project, model: model, preview: preview,
                previewSelect: previewSelect, previewTab: previewTab,
                findPaneKey: ChatRegistry.storageKey(for: project, secondary: true),
                newsConfiguration: newsConfiguration)
        } else {
            RoadmapGlanceView(project: project, model: model,
                onClose: onClose, onOpenFull: onOpenFull, preview: preview,
                newsConfiguration: newsConfiguration)
        }
    }
}
