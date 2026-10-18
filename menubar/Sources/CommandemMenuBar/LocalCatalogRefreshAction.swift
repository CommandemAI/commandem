import Combine
import Foundation
import SwiftUI

/// Owns one explicit passive catalog request. Automatic discovery keeps its
/// existing cooldown/single-flight policy; no menu construction starts work.
@MainActor
final class LocalCatalogRefreshAction: ObservableObject {
    static let shared = LocalCatalogRefreshAction()

    @Published private(set) var isRefreshing = false
    private(set) var currentTask: Task<Void, Never>?

    func canRefresh(commandemPath: String?) -> Bool {
        guard let commandemPath, !commandemPath.isEmpty else { return false }
        return !isRefreshing && !ChatProviderModels.isRefreshingLocalCatalog
    }

    /// Returning the tracked task lets callers join the real action. Repeated
    /// manual invocations join it instead of creating another child. An already
    /// running automatic discovery wins its existing guard; no queued-force or
    /// process-tree cancellation guarantee is implied.
    @discardableResult
    func refresh(commandemPath: String?) -> Task<Void, Never>? {
        if let currentTask { return currentTask }
        guard canRefresh(commandemPath: commandemPath), let commandemPath else { return nil }
        isRefreshing = true
        let work = Task { [weak self] in
            await ChatProviderModels.refreshLocal(commandemPath: commandemPath, force: true)
            self?.isRefreshing = false
            self?.currentTask = nil
        }
        currentTask = work
        return work
    }
}

/// The Settings leaf is also mounted directly by the private native fixture;
/// both production placements call the same passive action owner.
struct LocalCatalogRefreshControl: View {
    let commandemPath: String?
    @ObservedObject private var action = LocalCatalogRefreshAction.shared
    // Subscribe even for externally initiated discovery; reading only the
    // static canRefresh predicate would not invalidate this mounted leaf.
    @ObservedObject private var discovery = LocalCatalogRefreshState.shared

    var body: some View {
        HStack(spacing: 6) {
            Button("Refresh models") {
                action.refresh(commandemPath: commandemPath)
            }
            .disabled(discovery.isRefreshing || !action.canRefresh(commandemPath: commandemPath))
            .help("Read the server's current model catalog without changing settings")
            .accessibilityIdentifier("local.models.refresh")
            if action.isRefreshing { ProgressView().controlSize(.small) }
        }
    }
}
