import Foundation

/// Convenience choices over captured local metadata, never authentication or
/// authorization. Nil catalogs are unavailable; empty catalogs were read.
struct CollaborationDestinationReferenceChoices: Equatable {
    let projects: Catalog
    let profiles: Catalog

    init(projectNames: [String]? = nil, profileReferences: [String]? = nil) {
        projects = Catalog(references: projectNames)
        profiles = Catalog(references: profileReferences)
    }

    struct Option: Identifiable, Equatable {
        let reference: String
        let id: String
        let label: String

        static func == (lhs: Self, rhs: Self) -> Bool {
            lhs.id == rhs.id && lhs.reference.utf8.elementsEqual(rhs.reference.utf8) && lhs.label == rhs.label
        }
    }

    struct Catalog: Equatable {
        static let customID = "custom-reference"
        static let maxReferenceBytes = 4096
        let available: Bool
        let options: [Option]
        let omittedCount: Int

        init(references: [String]?) {
            guard let references else {
                available = false
                options = []
                omittedCount = 0
                return
            }
            available = true
            var byBytes: [Data: String] = [:]
            var omitted = 0
            for value in references {
                guard !value.isEmpty, value.utf8.count <= Self.maxReferenceBytes,
                      value == value.trimmingCharacters(in: .whitespacesAndNewlines),
                      !value.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains) else {
                    omitted += 1
                    continue
                }
                byBytes[Data(value.utf8)] = value
            }
            // Swift String equality is canonical-equivalence equality. Count
            // those groups for display, but never use it for reference identity.
            var equivalentCounts: [String: Int] = [:]
            for value in byBytes.values { equivalentCounts[value, default: 0] += 1 }
            var equivalentIndexes: [String: Int] = [:]
            options = byBytes.keys.sorted { $0.lexicographicallyPrecedes($1) }.map { bytes in
                let reference = byBytes[bytes]!
                equivalentIndexes[reference, default: 0] += 1
                let marker = equivalentCounts[reference, default: 0] > 1
                    ? " (UTF-8 variant \(equivalentIndexes[reference]!))" : ""
                let display = reference.count > 80 ? String(reference.prefix(80)) + "…" : reference
                return Option(reference: reference, id: "reference:" + bytes.base64EncodedString(),
                              label: display + marker)
            }
            omittedCount = omitted
        }

        func option(exactReference: String) -> Option? {
            options.first { $0.reference.utf8.elementsEqual(exactReference.utf8) }
        }

        func selectedID(for reference: String) -> String {
            option(exactReference: reference)?.id ?? Self.customID
        }

        /// A stale menu action cannot pick another value or resurrect a default.
        func reference(forSelectedID id: String, preserving currentReference: String) -> String {
            options.first { $0.id == id }?.reference ?? currentReference
        }

        var status: String {
            if !available { return "Catalog unavailable. Enter an exact custom reference." }
            let omissions = omittedCount == 0 ? "" : "\(omittedCount) invalid catalog reference(s) omitted. Custom references are not changed."
            if options.isEmpty {
                return "No selectable references in this catalog. Custom references remain available."
                    + (omissions.isEmpty ? "" : " " + omissions)
            }
            return omissions
        }

        func currentReferenceStatus(_ reference: String) -> String {
            guard !reference.isEmpty, option(exactReference: reference) == nil else { return "" }
            return "Current reference is not in the available choices. Its exact value is preserved."
        }
    }
}
