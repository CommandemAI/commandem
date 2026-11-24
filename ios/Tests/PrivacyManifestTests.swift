import Foundation
import XCTest

// App Store Connect rejects a build that calls a "required-reason" API
// without declaring why in PrivacyInfo.xcprivacy. This reads the sources for
// the spellings that reach those APIs and requires a declared, valid reason
// for each category in use. It failed on the tree it was written against
// (file timestamps and system uptime were undeclared).
final class PrivacyManifestTests: XCTestCase {
    /// Required-reason API categories, the source spellings that reach them,
    /// and the reason codes Apple accepts for each.
    private static let requiredReasonAPIs: [(category: String, needles: [String], reasons: Set<String>)] = [
        ("NSPrivacyAccessedAPICategoryUserDefaults",
         ["UserDefaults", "@AppStorage"],
         ["CA92.1", "1C8F.1", "C56D.1", "AC6B.1"]),
        ("NSPrivacyAccessedAPICategoryFileTimestamp",
         ["contentModificationDate", "creationDate", "modificationDate", "attributesOfItem",
          "contentAccessDate", "attributeModificationDate", "addedToDirectoryDate",
          "getattrlist", "fstat(", "lstat(", " stat("],
         ["DDA9.1", "C617.1", "3B52.1", "0A2A.1"]),
        ("NSPrivacyAccessedAPICategorySystemBootTime",
         ["systemUptime", "mach_absolute_time", "mach_continuous_time"],
         ["35F9.1", "8FFB.1", "3D61.1"]),
        ("NSPrivacyAccessedAPICategoryDiskSpace",
         ["volumeAvailableCapacity", "volumeTotalCapacity", "systemFreeSize", "systemSize",
          "statfs(", "statvfs("],
         ["85F4.1", "E174.1", "7D9E.1", "B728.1"]),
        ("NSPrivacyAccessedAPICategoryActiveKeyboards",
         ["activeInputModes"],
         ["3EC4.1", "54BD.1"]),
    ]

    private func declaredReasons() throws -> [String: Set<String>] {
        let url = IOSSourceTree.root.appendingPathComponent("Sources/PrivacyInfo.xcprivacy")
        let plist = try PropertyListSerialization.propertyList(from: Data(contentsOf: url), format: nil)
        let root = try XCTUnwrap(plist as? [String: Any])
        let entries = try XCTUnwrap(root["NSPrivacyAccessedAPITypes"] as? [[String: Any]])
        var out: [String: Set<String>] = [:]
        for entry in entries {
            let category = try XCTUnwrap(entry["NSPrivacyAccessedAPIType"] as? String)
            out[category, default: []].formUnion(entry["NSPrivacyAccessedAPITypeReasons"] as? [String] ?? [])
        }
        return out
    }

    func testEveryRequiredReasonAPIInSourcesIsDeclared() throws {
        let declared = try declaredReasons()
        let sources = try IOSSourceTree.swiftSources()
        var missing: [String] = []
        for api in Self.requiredReasonAPIs {
            let user = sources.first { source in api.needles.contains { source.text.contains($0) } }
            guard let user else { continue }
            if (declared[api.category] ?? []).isEmpty {
                missing.append("\(api.category) (used in \(user.name))")
            }
        }
        XCTAssertEqual(missing, [], "PrivacyInfo.xcprivacy must declare a reason for each required-reason API in use")
    }

    func testDeclaredReasonsAreCodesAppleDefines() throws {
        let valid = Dictionary(uniqueKeysWithValues: Self.requiredReasonAPIs.map { ($0.category, $0.reasons) })
        for (category, reasons) in try declaredReasons() {
            let allowed = try XCTUnwrap(valid[category], "unknown category \(category)")
            XCTAssertFalse(reasons.isEmpty, "\(category) declares no reason")
            XCTAssertTrue(reasons.isSubset(of: allowed), "\(category) declares an unknown code: \(reasons)")
        }
    }
}

enum IOSSourceTree {
    static let root = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent().deletingLastPathComponent()

    /// Every Swift file in ios/Sources, by name.
    static func swiftSources() throws -> [(name: String, text: String)] {
        let dir = root.appendingPathComponent("Sources")
        let names = try FileManager.default.contentsOfDirectory(atPath: dir.path)
            .filter { $0.hasSuffix(".swift") }.sorted()
        guard names.count > 30 else {
            throw NSError(domain: "IOSSourceTree", code: 1, userInfo: [
                NSLocalizedDescriptionKey: "expected the real source tree, found \(names.count) files",
            ])
        }
        return try names.map { ($0, try String(contentsOf: dir.appendingPathComponent($0), encoding: .utf8)) }
    }
}
