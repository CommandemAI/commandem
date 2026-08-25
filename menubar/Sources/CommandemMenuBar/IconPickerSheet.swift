import SwiftUI
import AppKit

// IconPickerSheet is the project-avatar (pfp) editor: a real emoji PICKER,
// not the bare "type an emoji" text field it replaced (owner: "why isn't
// there an emoji picker when changing project pfp"). Three ways to pick,
// fastest first: tap a curated emoji (applies immediately), type/paste a
// custom one, or open the system Character Viewer for the full set. Clear
// falls back to the name monogram.
//
// It shells `commandem icon <project> <emoji>` / `--clear` through the
// injected closures, so it owns no business logic -- the same shell-back
// contract every dispatch surface here follows.
struct IconPickerSheet: View {
    let project: String
    let current: String?
    let onSet: (String) -> Void
    let onClear: () -> Void
    let onCancel: () -> Void

    @State private var custom: String = ""
    @FocusState private var customFocused: Bool

    // A curated, project-flavoured set: launch/build/tools, then animals,
    // symbols, faces, objects. Enough variety for a quick one-tap pick;
    // the system picker covers everything else.
    private static let curated: [String] = [
        "🚀","🛠️","⚙️","🔧","🔨","🧰","🧪","🔬","🧬","💡","📦","🗂️","📁","📌","📎","🧭",
        "⭐️","🌟","✨","🔥","⚡️","💥","🌈","☁️","🌙","🪐","🛰️","🔭","🎯","🎛️","🕹️","💾",
        "🖥️","💻","⌨️","🖱️","📱","🔌","🔋","📡","🛜","🔒","🔑","🛡️","🧱","🏗️","🏠","🏢",
        "🐛","🐙","🐳","🐬","🦊","🐧","🦉","🦁","🐝","🦄","🌱","🌲","🍀","🌵","🍎","🍕",
        "🎨","🎬","🎵","📷","📊","📈","🗺️","🧩","♻️","✅","❤️","💙","💚","💜","🧡","🖤",
    ]

    private let cols = Array(repeating: GridItem(.flexible(), spacing: 6), count: 10)

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                Text(previewGlyph)
                    .font(.system(size: 30))
                    .frame(width: 44, height: 44)
                    .background(Color.secondary.opacity(0.12))
                    .clipShape(RoundedRectangle(cornerRadius: 10))
                VStack(alignment: .leading, spacing: 2) {
                    Text("Icon for \(project)").font(.headline)
                    Text("Tap an emoji, type one, or use the system picker.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
            }

            ScrollView {
                LazyVGrid(columns: cols, spacing: 6) {
                    ForEach(Self.curated, id: \.self) { e in
                        Button { onSet(e) } label: {
                            Text(e).font(.system(size: 22))
                                .frame(width: 30, height: 30)
                        }
                        .buttonStyle(.plain)
                        .help(e)
                    }
                }
                .padding(.vertical, 2)
            }
            .frame(height: 200)

            HStack(spacing: 8) {
                TextField("Custom emoji", text: $custom)
                    .textFieldStyle(.roundedBorder)
                    .focused($customFocused)
                    .frame(width: 130)
                    .onSubmit(applyCustom)
                Button("System picker…") {
                    customFocused = true
                    NSApp.orderFrontCharacterPalette(nil)
                }
                Spacer()
            }

            HStack {
                Button("Clear", role: .destructive) { onClear() }
                Spacer()
                Button("Cancel", role: .cancel) { onCancel() }
                Button("Set") { applyCustom() }
                    .buttonStyle(.borderedProminent)
                    .disabled(custom.trimmingCharacters(in: .whitespaces).isEmpty)
            }
        }
        .padding(16)
        .frame(width: 420)
    }

    private var previewGlyph: String {
        let c = custom.trimmingCharacters(in: .whitespaces)
        if !c.isEmpty { return c }
        return (current?.isEmpty == false ? current! : String(project.prefix(1)).uppercased())
    }

    private func applyCustom() {
        let e = custom.trimmingCharacters(in: .whitespaces)
        if !e.isEmpty { onSet(e) }
    }
}
