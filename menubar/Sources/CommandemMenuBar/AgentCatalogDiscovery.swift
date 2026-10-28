import Foundation
import AgentCatalogContract

/// Resolves declaration data only. This does not invoke a command, discover a
/// model, certify support, or add providers to the app's existing roster.
enum AgentCatalogDiscovery {
    /// Returns the declared argv only after it matches the selected provider's
    /// one permitted read-only Commandem discovery shape. The caller retains
    /// ownership of the already-resolved Commandem executable and transport.
    static func arguments(from data: Data, selectedID: String) -> [String]? {
        guard data.count <= 1_048_576, validAgentID(selectedID),
              let response = try? JSONDecoder().decode(AgentCatalogResponse.self, from: data),
              response.schemaVersion == 1,
              let catalog = response.catalog, catalog.count <= 64 else {
            return nil
        }

        var seen = Set<String>()
        for entry in catalog {
            guard validAgentID(entry.id), seen.insert(entry.id).inserted else { return nil }
        }
        let selected = catalog.filter { $0.id == selectedID }
        guard selected.count == 1 else { return nil }
        let models = selected[0].models
        guard let declaredStatic = models.`static`, declaredStatic.count <= 256,
              let efforts = models.effortLevels, efforts.count <= 32,
              let arguments = models.discoverCmd,
              arguments == ["model", "--agent", selectedID, "--json"] else {
            return nil
        }

        // These arrays are not used to synthesize a fallback model or effort.
        // Validate bounded declaration contents while preserving empty arrays.
        var staticIDs = Set<String>()
        for option in declaredStatic {
            guard validToken(option.id, maximumBytes: 128),
                  staticIDs.insert(option.id).inserted,
                  boundedText(option.label, maximumBytes: 256) else { return nil }
        }
        var effortIDs = Set<String>()
        for effort in efforts {
            guard validToken(effort, maximumBytes: 64),
                  effortIDs.insert(effort).inserted else { return nil }
        }
        return arguments
    }

    private static func validAgentID(_ value: String) -> Bool {
        guard value.utf8.count <= 64 else { return false }
        return value.range(of: "\\A[a-z][a-z0-9-]{0,63}\\z", options: .regularExpression) != nil
    }

    private static func validToken(_ value: String, maximumBytes: Int) -> Bool {
        guard value.utf8.count <= maximumBytes else { return false }
        return value.range(of: "\\A[a-z0-9][a-z0-9._:-]*\\z", options: .regularExpression) != nil
    }

    private static func boundedText(_ value: String, maximumBytes: Int) -> Bool {
        !value.isEmpty && value.utf8.count <= maximumBytes
            && value.trimmingCharacters(in: .whitespacesAndNewlines) == value
            && !value.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) })
    }
}
