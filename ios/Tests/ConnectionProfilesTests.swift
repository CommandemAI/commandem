import XCTest
@testable import Commandem

final class ConnectionProfilesTests: XCTestCase {
    func testUpsertNormalizesAndKeepsOneProfilePerEndpoint() {
        let firstDate = Date(timeIntervalSince1970: 100)
        let secondDate = Date(timeIntervalSince1970: 200)
        var catalog = ConnectionProfileCatalog(profiles: [], activeID: nil)

        let first = catalog.upsert(url: " https://studio-mac.local:7375/// ", name: "",
                                   now: firstDate, id: "first")
        let refreshed = catalog.upsert(url: "https://studio-mac.local:7375/", name: "Studio",
                                       now: secondDate, id: "unused")

        XCTAssertEqual(first.name, "studio-mac.local")
        XCTAssertEqual(refreshed.id, "first")
        XCTAssertEqual(catalog.profiles, [
            MacConnectionProfile(id: "first", name: "Studio",
                                 baseURL: "https://studio-mac.local:7375", lastUsedAt: secondDate),
        ])
        XCTAssertEqual(catalog.activeID, "first")
    }

    func testRemovingActiveProfileSelectsMostRecentlyUsedRemainingMac() {
        var catalog = ConnectionProfileCatalog(profiles: [
            MacConnectionProfile(id: "older", name: "Older", baseURL: "https://older", lastUsedAt: .init(timeIntervalSince1970: 10)),
            MacConnectionProfile(id: "active", name: "Active", baseURL: "https://active", lastUsedAt: .init(timeIntervalSince1970: 30)),
            MacConnectionProfile(id: "newer", name: "Newer", baseURL: "https://newer", lastUsedAt: .init(timeIntervalSince1970: 20)),
        ], activeID: "active")

        XCTAssertEqual(catalog.remove("active")?.name, "Active")
        XCTAssertEqual(catalog.activeID, "newer")
    }

    func testMetadataRoundTripContainsNoCredential() throws {
        let suiteName = "ConnectionProfilesTests.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { defaults.removePersistentDomain(forName: suiteName) }
        let profile = MacConnectionProfile(id: "one", name: "Mac", baseURL: "https://mac:7375",
                                           lastUsedAt: Date(timeIntervalSince1970: 123))
        let catalog = ConnectionProfileCatalog(profiles: [profile], activeID: profile.id)

        ConnectionProfileStorage.save(catalog, defaults: defaults)
        let raw = try XCTUnwrap(defaults.data(forKey: ConnectionProfileStorage.profilesKey))

        XCTAssertFalse(String(decoding: raw, as: UTF8.self).contains("token"))
        XCTAssertEqual(ConnectionProfileStorage.load(defaults: defaults), catalog)
    }
}
