import AppKit
import SwiftUI

/// A separate existing-Comment flow. Selecting a destination or mounting this
/// sheet reads local metadata; only the explicit approval callback sends content.
struct SavedCommentDeliverySheet: View {
    @StateObject private var model: SavedCommentDeliveryModel
    @State private var acknowledged = false
    @State private var privateSyncEnabled = false
    @State private var privacyMode = PrivacyMode.standard.rawValue
    let selection: SavedCommentDeliverySelection
    let close: () -> Void

    init(selection: SavedCommentDeliverySelection, commandemPath: String,
         runner: LocalCommentSyncRunner? = nil, close: @escaping () -> Void) {
        self.selection = selection
        self.close = close
        _model = StateObject(wrappedValue: SavedCommentDeliveryModel(
            selection: selection, commandemPath: commandemPath, runner: runner))
    }

    var body: some View {
        SavedCommentDeliveryContent(
            selectionLabel: selection.target.contextLabel,
            commentID: selection.commentID, revision: selection.revision,
            choices: model.choices, selectedChoiceID: model.selectedChoiceID,
            sourceBody: model.plan?.sourceBody, reviewText: model.plan?.reviewText,
            deliveryDigest: model.plan?.approvalDigest, allowed: model.plan?.allowed ?? false,
            reviewActive: model.reviewActive,
            resultText: model.result.map {
                "Operation: \($0.operationID)\nRemote Comment: \($0.remoteID)\nRemote revision: \($0.remoteRevision)"
            },
            privacyMode: privacyMode, acknowledged: $acknowledged,
            privateSyncEnabled: $privateSyncEnabled, working: model.working,
            phase: model.phase, error: model.error, unconfirmed: model.unconfirmed,
            reload: {
                let currentPrivacy = effectivePrivacy
                privacyMode = currentPrivacy
                Task { await model.loadCatalog(privacyMode: currentPrivacy) }
            }, select: { model.select(choiceID: $0) },
            preview: {
                let currentPrivacy = effectivePrivacy
                privacyMode = currentPrivacy
                let capturedAcknowledgement = acknowledged
                let capturedPrivateSync = privateSyncEnabled
                Task {
                    await model.preview(privacyMode: currentPrivacy,
                        acknowledged: capturedAcknowledgement,
                        privateSyncEnabled: capturedPrivateSync)
                }
            }, apply: {
                let currentPrivacy = effectivePrivacy
                privacyMode = currentPrivacy
                let capturedAcknowledgement = acknowledged
                let capturedPrivateSync = privateSyncEnabled
                Task {
                    _ = await model.apply(privacyMode: currentPrivacy,
                        acknowledged: capturedAcknowledgement,
                        privateSyncEnabled: capturedPrivateSync)
                }
            }, close: { model.cancel(); close() })
        .task {
            let currentPrivacy = effectivePrivacy
            privacyMode = currentPrivacy
            await model.loadCatalog(privacyMode: currentPrivacy)
        }
        .onChange(of: acknowledged) { _, _ in model.invalidate() }
        .onChange(of: privateSyncEnabled) { _, _ in model.invalidate() }
        .onReceive(NotificationCenter.default.publisher(for: .commandemPrivacyModeChanged)) { _ in
            let currentPrivacy = effectivePrivacy
            guard currentPrivacy != privacyMode else { return }
            privacyMode = currentPrivacy
            model.invalidate()
        }
        .interactiveDismissDisabled(model.phase == .apply)
        .onDisappear { model.cancel() }
    }

    private var effectivePrivacy: String {
        PrivacyModePrefs.effective(project: selection.target.project).rawValue
    }
}

/// Value-only content for retained snapshots and actual native control tests.
/// The CLI owns all eligibility and delivery decisions. Render bounds never
/// modify the original reviewed plan forwarded by the model.
struct SavedCommentDeliveryContent: View {
    let selectionLabel: String
    let commentID: String
    let revision: String
    let choices: [SavedCommentDeliveryChoice]
    let selectedChoiceID: UUID?
    let sourceBody: String?
    let reviewText: String?
    let deliveryDigest: String?
    let allowed: Bool
    var reviewActive: Bool = true
    let resultText: String?
    let privacyMode: String
    @Binding var acknowledged: Bool
    @Binding var privateSyncEnabled: Bool
    let working: Bool
    let phase: SavedCommentDeliveryPhase
    let error: String?
    let unconfirmed: Bool
    let reload: () -> Void
    let select: (UUID?) -> Void
    let preview: () -> Void
    let apply: () -> Void
    let close: () -> Void

    private var locked: Bool { working || unconfirmed || resultText != nil }
    private var hasReview: Bool { sourceBody != nil && reviewText != nil && deliveryDigest != nil }
    private var hasChoice: Bool { choices.contains { $0.id == selectedChoiceID } }
    private var canPreview: Bool {
        !locked && hasChoice && acknowledged && privacyMode != "incognito"
    }
    private var canApply: Bool {
        !working && resultText == nil && hasReview && reviewActive && allowed && acknowledged
            && privacyMode != "incognito"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Label(resultText == nil ? "Review saved delivery" : "Comment delivery confirmed",
                  systemImage: resultText == nil ? "paperplane" : "checkmark.circle")
                .font(.title3.weight(.semibold))
            Text("Existing Comment · Local Markdown")
                .font(.subheadline.weight(.medium))
            Text("Choose saved configuration, review its current native Comment snapshot, then explicitly approve delivery.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)

            HStack(spacing: 10) {
                Picker("Saved destination", selection: Binding(
                    get: { selectedChoiceID }, set: select)) {
                    Text("Choose a saved destination").tag(nil as UUID?)
                    ForEach(choices) { choice in
                        Text(SavedCommentDeliveryDocument.choiceLabel(choice)).tag(Optional(choice.id))
                    }
                }
                .pickerStyle(.menu)
                .disabled(locked)
                .accessibilityIdentifier("collaboration.saved-comment.destination")
                Button("Refresh destinations", systemImage: "arrow.clockwise") {
                    guard !locked, privacyMode != "incognito" else { return }
                    reload()
                }
                    .disabled(locked || privacyMode == "incognito")
                    .accessibilityIdentifier("collaboration.saved-comment.refresh")
            }
            if choices.isEmpty && !working && privacyMode != "incognito" {
                Text("No eligible saved destination is available for this exact project. Configure a destination in Collaboration adapters, then refresh.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if privacyMode == "incognito" {
                Text("Incognito blocks persistent Comment reads and delivery. The current Comment and saved configuration are kept.")
                    .font(.caption).foregroundStyle(.orange)
                    .fixedSize(horizontal: false, vertical: true)
            }
            VStack(alignment: .leading, spacing: 6) {
                Toggle("I acknowledge this destination and its outbound privacy review.", isOn: $acknowledged)
                    .toggleStyle(.checkbox)
                    .accessibilityIdentifier("collaboration.saved-comment.acknowledge")
                Toggle("Enable private-content sync for this review.", isOn: $privateSyncEnabled)
                    .toggleStyle(.checkbox)
                    .accessibilityIdentifier("collaboration.saved-comment.private-sync")
                Text("These choices do not send content. Project privacy: \(privacyMode).")
                    .font(.caption2).foregroundStyle(.secondary)
            }
            .disabled(locked)

            let document = SavedCommentDeliveryDocument.make(
                selectionLabel: selectionLabel, commentID: commentID, revision: revision,
                sourceBody: sourceBody, reviewText: reviewText, deliveryDigest: deliveryDigest,
                resultText: resultText)
            DecoratedDocView(text: document.text, onLink: { _ in true })
                .accessibilityIdentifier("collaboration.saved-comment.review")
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .overlay(RoundedRectangle(cornerRadius: Radius.sm)
                    .strokeBorder(Color.secondary.opacity(0.2)))
            if document.bounded {
                Text("Display is bounded to 48 KiB. The complete original reviewed plan is preserved for delivery. Control characters are escaped for display.")
                    .font(.caption2).foregroundStyle(.orange)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if unconfirmed {
                Text("Delivery is unconfirmed and may have completed. Retrying uses this exact reviewed plan and operation identity. Inspect Sync Activity before starting a new review. Closing does not undo delivery.")
                    .font(.caption).foregroundStyle(.orange)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("collaboration.saved-comment.unconfirmed")
            }
            if let error {
                Text(SavedCommentDeliveryDocument.display(error, limit: 2048).text)
                    .font(.caption).foregroundStyle(.red)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("collaboration.saved-comment.error")
            }
            Text("Delivery sends the reviewed snapshot and does not recheck native currentness. Preview again to send later edits. No binding or native Comment is created or changed.")
                .font(.caption2).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Divider()
            HStack {
                Button(resultText == nil ? "Close" : "Done") {
                    guard phase != .apply else { return }
                    close()
                }
                    .keyboardShortcut(.cancelAction)
                    .disabled(phase == .apply)
                    .accessibilityIdentifier("collaboration.saved-comment.close")
                Spacer()
                if working {
                    ProgressView().controlSize(.small)
                    Text(phase == .apply ? "Delivering…" : phase == .preview ? "Reading review…" : "Reading destinations…")
                        .font(.caption).foregroundStyle(.secondary)
                }
                if resultText == nil {
                    Button(hasReview ? "Preview again" : "Review Comment") {
                        guard canPreview else { return }
                        preview()
                    }
                        .disabled(!canPreview)
                        .accessibilityIdentifier("collaboration.saved-comment.preview")
                    if hasReview {
                        Button(unconfirmed ? "Retry exact reviewed delivery" : "Send reviewed Comment") {
                            guard canApply else { return }
                            apply()
                        }
                            .buttonStyle(.borderedProminent)
                            .disabled(!canApply)
                            .accessibilityIdentifier("collaboration.saved-comment.apply")
                            .accessibilityLabel(unconfirmed
                                ? "Retry delivery of this exact reviewed Comment and destination"
                                : "Approve and send this exact reviewed Comment to the saved destination")
                    }
                }
            }
        }
        .padding(20)
        .frame(width: 700, height: 640)
    }
}

enum SavedCommentDeliveryDocument {
    static let byteLimit = 48 * 1024
    struct Presentation {
        let text: NSAttributedString
        let bounded: Bool
    }
    struct Display {
        let text: String
        let bounded: Bool
    }

    static func make(selectionLabel: String, commentID: String, revision: String,
                     sourceBody: String?, reviewText: String?, deliveryDigest: String?,
                     resultText: String?) -> Presentation {
        let output = NSMutableAttributedString()
        var remaining = byteLimit
        var bounded = false
        func append(_ raw: String, font: NSFont, color: NSColor = .labelColor, limit: Int? = nil) {
            let value = display(raw, limit: min(remaining, limit ?? remaining))
            remaining -= value.text.utf8.count
            bounded = bounded || value.bounded
            output.append(NSAttributedString(string: value.text, attributes: [
                .font: font, .foregroundColor: color,
            ]))
        }
        let bodyFont = NSFont.systemFont(ofSize: 12)
        let metaFont = NSFont.monospacedSystemFont(ofSize: 10, weight: .regular)
        append("Target: \(selectionLabel)\nComment: \(commentID)\nSelected revision: \(revision)\n\n",
               font: metaFont, color: .secondaryLabelColor, limit: 4096)
        if let deliveryDigest {
            append("Complete delivery approval: \(deliveryDigest)\n", font: metaFont, limit: 160)
        }
        append("Source capture and native-state proofs are point-in-time observations, separate from delivery approval. They are not authenticated proofs or an atomic cross-store snapshot.\n\n",
               font: metaFont, color: .secondaryLabelColor)
        if let resultText {
            append("Confirmed delivery\n", font: NSFont.systemFont(ofSize: 12, weight: .semibold))
            append(resultText + "\n", font: metaFont, limit: 8192)
        }
        if let sourceBody {
            append("Authoritative captured Comment\n", font: NSFont.systemFont(ofSize: 12, weight: .semibold))
            append(sourceBody, font: bodyFont, limit: 24 * 1024)
            append("\n\n", font: bodyFont)
        } else {
            append("The complete native Comment is read only when you request its delivery review. Its displayed thread summary is not reconstructed into a Source.\n\n",
                   font: bodyFont, color: .secondaryLabelColor)
        }
        if let reviewText {
            append("Captured destination and review evidence\n", font: NSFont.systemFont(ofSize: 12, weight: .semibold))
            append(reviewText + "\n\n", font: metaFont)
        }
        return Presentation(text: output, bounded: bounded)
    }

    static func choiceLabel(_ choice: SavedCommentDeliveryChoice) -> String {
        func field(_ value: String, limit: Int) -> String {
            let shown = display(value, limit: limit)
            return shown.text.replacingOccurrences(of: "\n", with: "\\n")
                .replacingOccurrences(of: "\t", with: "\\t") + (shown.bounded ? "…" : "")
        }
        return "\(field(choice.profile, limit: 80)) · \(field(choice.bindingID, limit: 80)) · \(field(choice.directory, limit: 120))"
    }

    /// Scalar iteration bounds both bytes and pathological combining sequences.
    /// The native source and raw approval remain unchanged outside this display.
    static func display(_ value: String, limit: Int) -> Display {
        var output = ""
        var used = 0
        for scalar in value.unicodeScalars {
            let unsafe = (scalar.value < 0x20 && scalar.value != 0x0a && scalar.value != 0x09)
                || (0x7f...0x9f).contains(scalar.value)
                || (0x202a...0x202e).contains(scalar.value)
                || (0x2066...0x2069).contains(scalar.value)
            let piece = unsafe ? "\\u{\(String(scalar.value, radix: 16))}" : String(scalar)
            guard used + piece.utf8.count <= limit else { return Display(text: output, bounded: true) }
            output += piece
            used += piece.utf8.count
        }
        return Display(text: output, bounded: false)
    }
}
