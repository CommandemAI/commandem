import AppKit
import SwiftUI

// PinnedLinksPaneView: per-project pinned URLs (phase 288 UI) -- quick access to a
// project's docs / dashboards / tickets. Shell-the-CLI: reads pinned_links from
// `manifest <project> --json`, adds/removes by writing the changed list back
// through `manifest --write` (comment-preserving, Go-side). Clicking a link
// opens it in the default browser.
struct PinnedLinksPaneView: View {
    let project: String
    let model: CommandemModel

    @State private var links: [String] = []
    @State private var draft = ""
    @State private var busy = false
    @State private var loaded = false

    var body: some View {
        VStack(spacing: 0) {
            if links.isEmpty && loaded {
                VStack(spacing: 8) {
                    Image(systemName: "link").font(.largeTitle).foregroundStyle(.secondary)
                    Text("No pinned links for \(project) yet.").foregroundStyle(.secondary)
                    Text("Pin the URLs you open for this project — docs, a dashboard, the tracker.")
                        .font(.caption).foregroundStyle(.tertiary)
                        .multilineTextAlignment(.center)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity).padding()
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 4) {
                        ForEach(links, id: \.self) { url in
                            LinkRow(url: url, busy: busy) { remove(url) }
                        }
                    }
                    .padding(12)
                }
            }
            Divider()
            HStack(spacing: 8) {
                TextField("Add a URL…", text: $draft)
                    .textFieldStyle(.roundedBorder)
                    .onSubmit(add)
                Button("Pin", action: add)
                    .disabled(busy || !isValidURL(draft))
            }
            .padding(10)
            .themedSurface(.surface, fallback: .bar)
        }
        .task(id: project) { await reload() }
    }

    // LinkRow is an equatable child (render doctrine): value data only, the
    // closure excluded from ==, so a poll tick never re-renders every row.
    private struct LinkRow: View, Equatable {
        let url: String
        let busy: Bool
        let onRemove: () -> Void
        static func == (a: LinkRow, b: LinkRow) -> Bool { a.url == b.url && a.busy == b.busy }
        var body: some View {
            HStack(spacing: 6) {
                Image(systemName: "link").font(.caption).foregroundStyle(.secondary)
                Button(url) { if let u = URL(string: url) { NSWorkspace.shared.open(u) } }
                    .buttonStyle(.link)
                    .lineLimit(1).truncationMode(.middle)
                Spacer()
                Button(role: .destructive) { onRemove() } label: {
                    Image(systemName: "xmark.circle.fill").font(.caption)
                }.buttonStyle(.borderless).disabled(busy)
            }
        }
    }

    private func isValidURL(_ s: String) -> Bool {
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let u = URL(string: t), let scheme = u.scheme else { return false }
        return (scheme == "http" || scheme == "https") && u.host != nil
    }

    private func add() {
        let url = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard isValidURL(url), !links.contains(url) else { return }
        draft = ""
        write(links + [url])
    }

    private func remove(_ url: String) { write(links.filter { $0 != url }) }

    // write persists the new list through `manifest --write` (JSON patch on stdin).
    private func write(_ newLinks: [String]) {
        Task {
            busy = true
            let payload = ["pinned_links": newLinks]
            if let data = try? JSONSerialization.data(withJSONObject: payload),
               let json = String(data: data, encoding: .utf8) {
                _ = await CommandemExec.capture(commandemPath: model.commandemPath,
                                                ["manifest", project, "--write"], stdin: json)
            }
            await reload()
            busy = false
        }
    }

    private func reload() async {
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                            ["manifest", project, "--json"])
        if r.ok, let data = r.output.data(using: .utf8) {
            struct Envelope: Decodable { let manifest: Manifest? }
            struct Manifest: Decodable { let pinnedLinks: [String]?
                enum CodingKeys: String, CodingKey { case pinnedLinks = "pinned_links" } }
            if let env = try? JSONDecoder().decode(Envelope.self, from: data) {
                links = env.manifest?.pinnedLinks ?? []
            }
        }
        loaded = true
    }
}
