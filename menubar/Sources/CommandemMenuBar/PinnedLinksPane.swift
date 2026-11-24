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
    var findPaneKey: String? = nil

    @State private var links: [String] = []
    @State private var draft = ""
    @State private var busy = false
    @State private var loaded = false
    @State private var showsFind = false
    @State private var findQuery = ""
    @State private var findRequest = 0
    @State private var findPage = 0
    @State private var findMemo = PinnedLinksFind.Memo()

    var body: some View {
        let matching = findMemo.matches(in: links, query: findQuery)
        let page = PinnedLinksFind.page(matching, number: findPage, busy: busy)
        VStack(spacing: 0) {
            if showsFind {
                PaneFilterBar(placeholder: "Filter pinned URLs…", query: $findQuery, request: findRequest) {
                    showsFind = false; findPage = 0
                }
                Divider()
            }
            if links.isEmpty && loaded {
                VStack(spacing: 8) {
                    Image(systemName: "link").font(.largeTitle).foregroundStyle(.secondary)
                    Text("No pinned links for \(project) yet.").foregroundStyle(.secondary)
                    Text("Pin the URLs you open for this project, such as docs, a dashboard, the tracker.")
                        .font(.caption).foregroundStyle(.tertiary)
                        .multilineTextAlignment(.center)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity).padding()
            } else {
                if loaded && matching.isEmpty {
                    Text("No pinned URLs match this filter.")
                        .foregroundStyle(.secondary).padding()
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    PaneTextDocument(text: page.text, identifier: "links.find.document",
                                     linkMenuTarget: { linkTarget($0) }, onLink: activate)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
                if page.count > 1 {
                    HStack(spacing: 10) {
                        Text("Showing \(page.first + 1)-\(page.first + page.entries.count) of \(page.matchingCount) matching URLs")
                            .font(.caption).foregroundStyle(.secondary)
                        Spacer()
                        Button("Previous page") { findPage = page.number - 1 }
                            .disabled(page.number == 0).accessibilityIdentifier("links.find.previous")
                        Button("Next page") { findPage = page.number + 1 }
                            .disabled(page.number + 1 >= page.count).accessibilityIdentifier("links.find.next")
                    }
                    .padding(8)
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
        .onPaneFind(paneKey: findPaneKey, tab: .links) { showsFind = true; findRequest &+= 1 }
        .onChange(of: findQuery) { findPage = 0 }
    }

    /// The pinned-link action URLs are internal; the menu works on the URL they
    /// stand for. Remove links get no Open With menu.
    private func linkTarget(_ action: URL) -> LinkOpen.Target? {
        guard case .open(let original)? = PinnedLinksFind.resolve(action, in: links),
              let url = URL(string: original) else { return nil }
        return LinkOpen.classify(url)
    }

    /// A pinned link is whatever the owner pinned: usually a web page, but a
    /// mailto:, a file or an application scheme pins just as well. It goes
    /// through LinkOpen's one decision, which classifies first, so only a web
    /// link uses the web default (the first Open With version sent every
    /// pinned URL to the chosen browser).
    @MainActor
    @discardableResult
    static func openPinned(_ original: String, flash: @escaping (String) -> Void,
                           defaults: UserDefaults = TestPrefsOverride.defaults) -> LinkOpen.Outcome {
        guard let url = URL(string: original) else { return .notHandled }
        return LinkOpen.open(url, flash: flash, defaults: defaults)
    }

    private func activate(_ action: URL) {
        switch PinnedLinksFind.resolve(action, in: links) {
        case .open(let original):
            Self.openPinned(original, flash: { model.flash($0) })
        case .remove(let original):
            if !busy { remove(original) }
        case nil:
            break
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

    static func removing(_ original: String, from links: [String]) -> [String] {
        PinnedLinksFind.removing(original, from: links)
    }
    private func remove(_ url: String) { write(Self.removing(url, from: links)) }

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
