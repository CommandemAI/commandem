import AppKit
import SwiftUI

// ProjectPropertiesSheet is the row context menu's "Properties…" surface: a
// compact, read-mostly summary of a project (name, path, group, tags, git,
// checks) with the two convenient actions that belong next to it -- Rename, and
// jump to the full Config editor. It renders from the live snapshot value it's
// handed, so it owns no polling; deeper editing stays in the Config tab.
struct ProjectPropertiesSheet: View {
    let project: CommandemProject
    let group: String?
    var commandemPath: String? = nil
    @State private var showWatermarkHook = false
    let onRename: () -> Void
    let onChangeIcon: () -> Void
    let onEditManifest: () -> Void
    let onClose: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: Space.sm) {
                ProjectAvatar(project)
                Text(project.name).font(.title2).bold()
                Spacer()
                Button("Done") { onClose() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Divider()

            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    row("Folder", project.workingDir.isEmpty ? "-" : project.workingDir,
                        mono: true, selectable: true)
                    row("Group", group?.isEmpty == false ? group! : "Ungrouped")
                    row("Tags", (project.tags?.isEmpty == false)
                        ? project.tags!.joined(separator: ", ") : "None")
                    if let g = project.git {
                        row("Git", gitSummary(g), mono: true)
                    }
                    if let checks = project.checkResults, !checks.isEmpty {
                        row("Checks", checkSummary(checks))
                    }
                    if let a = project.agent, let t = a.task, !t.isEmpty {
                        row("Agent", t)
                    }
                    Button { showWatermarkHook = true } label: {
                        Label("Watermark hook…", systemImage: "wand.and.stars")
                    }
                    .accessibilityIdentifier("project.watermark-hook")
                }
                .padding()
            }

            Divider()
            HStack(spacing: Space.sm) {
                Button {
                    if !project.workingDir.isEmpty {
                        FileReveal.openFolder(URL(fileURLWithPath: project.workingDir, isDirectory: true))
                    }
                } label: { Label("Open in " + FileReveal.folderDestinationName, systemImage: "folder") }
                    .disabled(project.workingDir.isEmpty)
                Spacer()
                Button { onChangeIcon() } label: { Label("Icon…", systemImage: "face.smiling") }
                Button { onRename() } label: { Label("Rename…", systemImage: "pencil") }
                Button { onEditManifest() } label: { Label("Edit Config…", systemImage: "slider.horizontal.3") }
                    .buttonStyle(.borderedProminent)
            }
            .padding()
        }
        .frame(width: 460, height: 400)
        .sheet(isPresented: $showWatermarkHook) {
            WatermarkHookSettings(project: project.name, commandemPath: commandemPath,
                onClose: { showWatermarkHook = false })
                // A project/source/root change creates a fresh settings owner.
                .id([Data(project.name.utf8), Data((commandemPath ?? "").utf8), Data(project.workingDir.utf8)])
        }
    }

    private func row(_ label: String, _ value: String,
                     mono: Bool = false, selectable: Bool = false) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label.uppercased()).font(.caption2).foregroundStyle(.secondary)
            Text(value)
                .font(mono ? .system(.callout, design: .monospaced) : .callout)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func gitSummary(_ g: GitStatus) -> String {
        var parts: [String] = []
        if let b = g.branch, !b.isEmpty { parts.append(b) }
        parts.append((g.dirty ?? false) ? "dirty" : "clean")
        if let a = g.ahead, a > 0 { parts.append("↑\(a)") }
        if let be = g.behind, be > 0 { parts.append("↓\(be)") }
        return parts.joined(separator: " · ")
    }

    private func checkSummary(_ checks: [CheckResult]) -> String {
        let ok = checks.filter { $0.ok }.count
        return "\(ok)/\(checks.count) passing"
    }
}
