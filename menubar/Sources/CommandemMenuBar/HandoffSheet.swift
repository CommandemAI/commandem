import SwiftUI

// HandoffSheet: enter the task to hand from one project to another. Dispatches
// `commandem handoff <to> <task> --from <from>` (staged, pull-based -- nothing
// runs until the runner). Shell-the-CLI; no business logic Swift-side.
struct HandoffSheet: View {
    let from: String
    let to: String
    @Binding var task: String
    var onSend: () -> Void
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Hand off to \(to)").font(.headline)
            Text("From \(from). The task is staged as an unattended run on \(to) with this project's context attached, and a note is posted to the board. Nothing runs until the runner.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            TextField("Task (e.g. add a retry to the fetch loop)", text: $task, axis: .vertical)
                .textFieldStyle(.roundedBorder)
                .lineLimit(2...6)
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }
                Button("Hand off") {
                    onSend()
                    dismiss()
                }
                .keyboardShortcut(.defaultAction)
                .disabled(task.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
        .padding(16)
        .frame(width: 380)
    }
}
