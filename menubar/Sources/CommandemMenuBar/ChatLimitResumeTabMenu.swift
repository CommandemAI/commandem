import Foundation

@MainActor
enum ChatLimitResumeTabMenu {
    static func item(chat: CommandemChat) -> DeferredMenu.Item {
        let key = chat.registryPreferenceKey
        let enabled = ChatLimitResumePrefs.enabled(for: key)
        let global = TestPrefsOverride.defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool ?? true
        return .init(title: "Resume after limit (this tab)", checked: enabled,
                     disabled: key.isEmpty || !global) {
            guard !key.isEmpty, chat.registryPreferenceKey == key,
                  TestPrefsOverride.defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool != false else { return }
            let next = !ChatLimitResumePrefs.enabled(for: key)
            ChatLimitResumePrefs.setEnabled(next, for: key)
            if !next { chat.cancelLimitResume(source: .optOut) }
        }
    }
}
