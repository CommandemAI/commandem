#if DEBUG
import XCTest
@testable import CommandemMenuBar

/// Registration only; actual PNG inventory/decoding is a separate owned run.
final class ProviderHueFinalMatrixCatalogTests: XCTestCase {
    func testFiniteMatrixReusesNativeAndSidebarEvidenceAndRegistersOnlyMissingConsumers() {
        var expected = Set<String>()
        for level in ["off", "calm", "balanced", "vivid"] {
            for theme in ["light", "dark"] {
                for look in ["conversation", "page", "console"] {
                    expected.insert("provider-final-doc-\(look)-\(level)-\(theme).png")
                }
                expected.insert("provider-final-usage-\(level)-\(theme).png")
            }
        }
        let entries = ProviderHueFinalMatrixCatalog.entries
        XCTAssertEqual(entries.count, 32)
        XCTAssertEqual(Set(entries.map(\.name)), expected)
        XCTAssertTrue(Set(entries.map(\.name)).isDisjoint(with: Set(BadgeIconSnapshotCatalog.names)))
        XCTAssertEqual(BadgeIconSnapshotCatalog.names.count, 56)
        for entry in entries {
            let document = entry.name.hasPrefix("provider-final-doc-")
            XCTAssertEqual(entry.width, document ? 980 : 1120)
            XCTAssertEqual(entry.height, document ? 760 : 520)
        }
    }
}
#endif
