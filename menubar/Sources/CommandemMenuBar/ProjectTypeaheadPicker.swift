import SwiftUI

// ProjectTypeaheadPicker is a filterable project chooser: a bordered button
// that opens a popover with a search field + a scrollable, type-filtered list.
// Replaces a plain SwiftUI Picker (a flat dropdown of every project), which is
// unusable once the registry has more than a handful of projects. Typing filters
// by case-insensitive substring; Return commits the top match. Reusable -- any
// surface that needs "pick one project" can adopt it (Home inlet today).
struct ProjectTypeaheadPicker: View {
    let projects: [String]
    @Binding var selection: String          // project name; "" == none picked
    var placeholder: String = "pick a project…"

    @State private var open = false
    @State private var query = ""
    @FocusState private var searchFocused: Bool

    private var matches: [String] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        return q.isEmpty ? projects : projects.filter { $0.lowercased().contains(q) }
    }

    var body: some View {
        Button {
            open = true
        } label: {
            HStack(spacing: 4) {
                Text(selection.isEmpty ? placeholder : selection)
                    .foregroundStyle(selection.isEmpty ? .secondary : .primary)
                    .lineLimit(1).truncationMode(.middle)
                Spacer(minLength: 4)
                Image(systemName: "chevron.up.chevron.down")
                    .font(.caption2).foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.bordered)
        .accessibilityLabel(selection.isEmpty ? "Pick a project" : "Project: \(selection)")
        .popover(isPresented: $open, arrowEdge: .bottom) {
            VStack(spacing: 0) {
                HStack(spacing: 4) {
                    Image(systemName: "magnifyingglass")
                        .font(.caption).foregroundStyle(.secondary)
                    TextField("Filter projects", text: $query)
                        .textFieldStyle(.plain)
                        .focused($searchFocused)
                        .onSubmit { if let first = matches.first { commit(first) } }
                }
                .padding(8)
                Divider()
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        if matches.isEmpty {
                            Text("No matches")
                                .font(.caption).foregroundStyle(.secondary)
                                .padding(8)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        ForEach(matches, id: \.self) { name in
                            Button { commit(name) } label: {
                                HStack {
                                    Text(name).lineLimit(1).truncationMode(.middle)
                                    Spacer(minLength: 4)
                                    if name == selection {
                                        Image(systemName: "checkmark")
                                            .font(.caption).foregroundStyle(.tint)
                                    }
                                }
                                .contentShape(Rectangle())
                                .padding(.horizontal, 8).padding(.vertical, 5)
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
                .frame(maxHeight: 240)  // bounded-scroller: registry-count cheap rows, own popover host
            }
            .frame(width: 260)
            .onAppear { searchFocused = true }
        }
    }

    private func commit(_ name: String) {
        selection = name
        query = ""
        open = false
    }
}
