import SwiftUI

// OpenBuffers: the recent-files strip above the file pane (minor-edit
// parity 2/5). Quick-open answers "get me to a file"; this answers "get me
// BACK to the file I was just in" -- the other half of not feeling like a
// detour. Deliberately NOT VS Code's tab machinery: no drag, no pinning,
// no per-tab state. A short MRU list of (project, path), the newest first,
// with the dirty marker the pane already tracks.
//
// Cross-project by design: the fleet is the unit here, so switching from
// commandem's chat.go back to beacon's monitor.py is one click, which no
// per-project tab bar could do.
@MainActor
final class OpenBuffers: ObservableObject {
    static let shared = OpenBuffers()

    struct Buffer: Identifiable, Equatable {
        let project: String
        let path: String       // repo-relative
        var id: String { project + "\u{1}" + path }
        var name: String { (path as NSString).lastPathComponent }
    }

    /// MRU, newest first. Bounded: this is a strip, not a session store.
    @Published private(set) var buffers: [Buffer] = []
    /// Paths with unsaved edits (the pane reports; the strip renders a dot).
    @Published private(set) var dirty: Set<String> = []

    static let maxBuffers = 8

    func touch(project: String, path: String) {
        let b = Buffer(project: project, path: path)
        buffers.removeAll { $0.id == b.id }
        buffers.insert(b, at: 0)
        if buffers.count > Self.maxBuffers {
            let dropped = buffers.suffix(from: Self.maxBuffers)
            for d in dropped { dirty.remove(d.id) }
            buffers = Array(buffers.prefix(Self.maxBuffers))
        }
    }

    func close(_ b: Buffer) {
        buffers.removeAll { $0.id == b.id }
        dirty.remove(b.id)
    }

    func setDirty(project: String, path: String, _ isDirty: Bool) {
        let id = Buffer(project: project, path: path).id
        if isDirty { dirty.insert(id) } else { dirty.remove(id) }
    }

    func isDirty(_ b: Buffer) -> Bool { dirty.contains(b.id) }
}

// The strip itself. Equatable-friendly leaf: it observes only the buffer
// list, so a chat token or a status tick never re-renders it.
struct OpenBuffersStrip: View {
    @Environment(\.renderContext) private var renderContext
    @ObservedObject var store = OpenBuffers.shared
    let current: OpenBuffers.Buffer?
    let onOpen: (OpenBuffers.Buffer) -> Void

    var body: some View {
        let _ = RenderWatch.tick("OpenBuffersStrip", context: renderContext)
        if store.buffers.count > 1 {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 4) {
                    ForEach(store.buffers) { b in
                        let isCurrent = b.id == current?.id
                        HStack(spacing: 4) {
                            Text(b.name)
                                .font(.caption)
                                .lineLimit(1)
                            if store.isDirty(b) {
                                Circle().fill(StatusPalette.warn).frame(width: 5, height: 5)
                            }
                            Button {
                                store.close(b)
                            } label: {
                                Image(systemName: "xmark").font(.system(size: 8))
                            }
                            .buttonStyle(.plain)
                            .foregroundStyle(.tertiary)
                        }
                        .padding(.horizontal, 7).padding(.vertical, 3)
                        .background(isCurrent ? Color.accentColor.opacity(0.18) : Color.secondary.opacity(0.08),
                                    in: RoundedRectangle(cornerRadius: 5))
                        .contentShape(Rectangle())
                        .onTapGesture { onOpen(b) }
                        .help("\(b.project) · \(b.path)")
                    }
                }
                .padding(.horizontal, Space.sm).padding(.vertical, 3)
            }
            .frame(height: 24)
            Divider()
        }
    }
}
