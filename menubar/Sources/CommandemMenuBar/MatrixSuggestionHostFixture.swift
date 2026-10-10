#if DEBUG
import Foundation
import SwiftUI

/// Explicit admission for mounted action tests, never an installed-app path.
/// Both the fake transport and journal must resolve under the same temporary
/// fixture root. The callback receives the real pane with mounted State storage.
@MainActor
final class MatrixSuggestionHostFixture {
    let directory: URL
    let executable: URL
    let mounted: (ChatPaneView) -> Void
    let bound: ((ObjectIdentifier) -> Void)?

    init(directory: URL, executable: URL, bound: ((ObjectIdentifier) -> Void)? = nil,
         mounted: @escaping (ChatPaneView) -> Void) {
        self.directory = directory
        self.executable = executable
        self.mounted = mounted
        self.bound = bound
    }

    func observe(_ pane: ChatPaneView) {
        guard admits(pane) else { return }
        mounted(pane)
    }

    func observeBinding(_ chat: CommandemChat, pane: ChatPaneView) {
        guard admits(pane) else { return }
        bound?(ObjectIdentifier(chat))
    }

    private func admits(_ pane: ChatPaneView) -> Bool {
        guard NSClassFromString("XCTestCase") != nil,
              let journal = InteractionEventJournal.pathOverride else { return false }
        let root = directory.resolvingSymlinksInPath().standardizedFileURL.path
        let temporary = FileManager.default.temporaryDirectory
            .resolvingSymlinksInPath().standardizedFileURL.path
        let transport = executable.resolvingSymlinksInPath().standardizedFileURL.path
        guard root.hasPrefix(temporary + "/"),
              transport.hasPrefix(root + "/"),
              pane.model.commandemPath == executable.path,
              journal.resolvingSymlinksInPath().standardizedFileURL.path.hasPrefix(root + "/")
        else { return false }
        return true
    }
}

private struct MatrixSuggestionHostFixtureKey: EnvironmentKey {
    static let defaultValue: MatrixSuggestionHostFixture? = nil
}

extension EnvironmentValues {
    var matrixSuggestionHostFixture: MatrixSuggestionHostFixture? {
        get { self[MatrixSuggestionHostFixtureKey.self] }
        set { self[MatrixSuggestionHostFixtureKey.self] = newValue }
    }
}
#endif
