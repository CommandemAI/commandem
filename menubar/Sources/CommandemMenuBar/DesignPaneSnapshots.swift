#if DEBUG
import AppKit
import SwiftUI

enum DesignPaneSnapshotCatalog {
    static let names = ["design-pane-light.png", "design-pane-dark.png", "design-pane-empty-dark.png",
                        "design-pane-tab-light.png", "design-pane-tab-dark.png"]
    static let storageNames = ["storage-settings-light.png", "storage-settings-dark.png"]
}

extension Snapshot {
    /// A drawn stand-in for a screen: bars and a button, no real capture.
    static func designFixtureImage(buttonShift: Int, name: String) -> DesignImage? {
        let width = 480, height = 300
        guard let context = CGContext(
            data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: width * 4,
            space: CGColorSpaceCreateDeviceRGB(), bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
        else { return nil }
        context.setFillColor(CGColor(red: 0.95, green: 0.96, blue: 0.98, alpha: 1))
        context.fill(CGRect(x: 0, y: 0, width: width, height: height))
        context.setFillColor(CGColor(red: 0.16, green: 0.2, blue: 0.3, alpha: 1))
        context.fill(CGRect(x: 0, y: height - 44, width: width, height: 44))
        context.setFillColor(CGColor(red: 0.78, green: 0.8, blue: 0.85, alpha: 1))
        for row in 0..<4 { context.fill(CGRect(x: 24, y: height - 90 - row * 34, width: 300 - row * 40, height: 14)) }
        context.setFillColor(CGColor(red: 0.1, green: 0.45, blue: 0.9, alpha: 1))
        context.fill(CGRect(x: 330 + buttonShift, y: 30, width: 110, height: 34))
        return context.makeImage().map { DesignImage(name: name, thumbnail: $0) }
    }

    static func designFixtureDraft() -> DesignPaneDraft {
        let draft = DesignPaneDraft()
        guard let reference = designFixtureImage(buttonShift: 0, name: "reference.png"),
              let build = designFixtureImage(buttonShift: -36, name: "Commandem window 14:32:10") else { return draft }
        draft.setImage(reference, for: .reference)
        draft.setImage(build, for: .evidence)
        draft.addAnnotation(slot: .evidence, rect: CGRect(x: 0.58, y: 0.74, width: 0.36, height: 0.2))
        if let id = draft.selectedAnnotation { draft.setNote("Button sits 36 px left of the reference.", for: id) }
        draft.addAnnotation(slot: .reference, rect: CGRect(x: 0.04, y: 0.2, width: 0.66, height: 0.14))
        draft.note = "Match the reference spacing."
        draft.setDiff(DesignDiff.compare(before: reference, after: build))
        draft.brief = DesignHandoff.brief(
            note: draft.note, annotations: draft.annotations,
            images: [.reference: reference, .evidence: build], diff: draft.diff)
        draft.project = "Synthetic workspace"
        return draft
    }

    @MainActor
    static func designFixtureLibrary() -> DesignLibraryModel {
        let names = ["Brand wordmark.png", "Linear settings screenshot.png", "Notes app sidebar.png"]
        let entries = names.enumerated().map { index, name in
            DesignLibraryModel.Entry(
                item: DesignLibraryIndex.Item(id: "fixture-\(index)", name: name, file: "", bytes: 120_000, added: Double(index)),
                thumbnail: designFixtureImage(buttonShift: index * -20, name: name)?.thumbnail)
        }
        return DesignLibraryModel(previewEntries: entries,
                                  tokens: DesignLibraryIndex.Tokens(name: "tokens.css", file: "", bytes: 2_400))
    }

    static func renderStorageSettingsSamples(into dir: String) {
        let report = StorageReport(categories: [
            StorageCategory(kind: .designDrafts, title: "Design drafts", bytes: 6_400_000, files: 5,
                            limits: StorageInventory.limitsText(.designDrafts), children: [
                                StorageEntry(key: "a", title: "Commandem", bytes: 4_200_000, files: 3),
                                StorageEntry(key: "b", title: "Pathem", bytes: 2_200_000, files: 2)]),
            StorageCategory(kind: .library, title: "Design reference library", bytes: 18_500_000, files: 9,
                            limits: StorageInventory.limitsText(.library), children: []),
            StorageCategory(kind: .chatPreviews, title: "Chat image previews", bytes: 41_000_000, files: 212,
                            limits: StorageInventory.limitsText(.chatPreviews), children: []),
        ])
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("storage-settings-\(suffix)", into: dir, size: CGSize(width: 620, height: 340)) {
                StorageSettingsSection(model: StorageModel(previewReport: report), startExpanded: true)
                    .padding(20)
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    static func renderDesignPaneSamples(into dir: String) {
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("design-pane-\(suffix)", into: dir, size: CGSize(width: 900, height: 1500)) {
                DesignPaneView(draft: designFixtureDraft()).preferredColorScheme(dark ? .dark : .light)
            }
        }
        // The tab as a project shows it: seeded draft, saved note, the References picker open.
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("design-pane-tab-\(suffix)", into: dir, size: CGSize(width: 900, height: 1700)) {
                DesignPaneView(draft: designFixtureDraft(), project: "Synthetic workspace",
                               library: designFixtureLibrary(), previewPickerOpen: true)
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
        shot("design-pane-empty-dark", into: dir, size: CGSize(width: 900, height: 620)) {
            DesignPaneView(draft: DesignPaneDraft()).preferredColorScheme(.dark)
        }
    }
}
#endif
