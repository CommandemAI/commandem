import Foundation
import Observation

@MainActor @Observable final class ChatTabCaptionRevision {
    static let shared = ChatTabCaptionRevision()
    var generation = 0
}

/// Local presentation only. These keys never replace a chat namespace or an
/// announce handle. Writes occur only on explicit Rename Tab / fixture actions.
@MainActor enum ChatTabCaptionPrefs {
    nonisolated static func key(_ namespace: String) -> String {
        "commandem.chatTabCaption." + Data(namespace.utf8).base64EncodedString()
    }
    nonisolated static func storedCaption(for namespace: String) -> String? {
        guard let raw = TestPrefsOverride.defaults.string(forKey: key(namespace)),
              raw.utf8.prefix(1025).count <= 1024 else { return nil }
        let value = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        return value.isEmpty ? nil : value
    }
    /// Shared by tab chips, note cards and @ suggestions. A custom caption is
    /// independent of routing; Local automatic identity comes from cached facts.
    nonisolated static func presentationCaption(project: String, namespace: String, agent: String) -> String? {
        if let custom = storedCaption(for: namespace) { return custom }
        guard agent == "local" else { return nil }
        let configured = ChatModelPrefs.model(for: project, agent: agent, preferenceKey: namespace)
        return LocalModelTabCache.shared.identity(configured: configured, namespace: namespace).title
    }
    static func name(for namespace: String) -> ChatTabShortLabel.Name {
        _ = ChatTabCaptionRevision.shared.generation
        return storedCaption(for: namespace).map(ChatTabShortLabel.Name.custom) ?? .automatic
    }
    @discardableResult static func set(_ caption: String?, for namespace: String) -> Bool {
        let value = caption?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        guard !namespace.isEmpty, value.utf8.prefix(1025).count <= 1024 else { return false }
        let previous = storedCaption(for: namespace)
        if previous == (value.isEmpty ? nil : value) { return true }
        if value.isEmpty { TestPrefsOverride.defaults.removeObject(forKey: key(namespace)) }
        else { TestPrefsOverride.defaults.set(value, forKey: key(namespace)) }
        ChatTabCaptionRevision.shared.generation &+= 1
        MentionDirectory.shared.refreshCaptions()
        return true
    }
}
