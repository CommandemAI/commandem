import XCTest
@testable import CommandemMenuBar

/// The app and the Go binary must agree on the one default registry, and the
/// Discover decoder must understand the additive featured/official fields.
final class MarketplaceDefaultsTests: XCTestCase {
    func testDefaultRegistryMatchesContract() throws {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        let obj = try JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any]
        XCTAssertEqual(obj?["default_registry_url"] as? String, MarketplaceDefaults.registryURL,
                       "default registry drifted from contract/vocab.json")
    }

    func testEffectiveRegistryFallsBackToDefault() {
        XCTAssertEqual(MarketplaceDefaults.effectiveRegistry(""), MarketplaceDefaults.registryURL)
        XCTAssertEqual(MarketplaceDefaults.effectiveRegistry("  \n"), MarketplaceDefaults.registryURL)
        XCTAssertEqual(MarketplaceDefaults.effectiveRegistry(" https://mine.test "), "https://mine.test")
    }

    func testDiscoverPluginDecodesFeaturedAndOfficial() throws {
        let json = """
        {"slug":"watermark-remover","version":"0.7.0","downloads":0,"featured":true,"official":true,"installed":false,
         "manifest":{"description":"d","capabilities":{"network":false}}}
        """
        let p = try JSONDecoder().decode(DiscoverView.DiscoverPlugin.self, from: Data(json.utf8))
        XCTAssertEqual(p.featured, true)
        XCTAssertEqual(p.official, true)
        // An older registry row without the new fields still decodes.
        let old = #"{"slug":"x","version":"1","downloads":2,"manifest":{}}"#
        XCTAssertNil(try JSONDecoder().decode(DiscoverView.DiscoverPlugin.self, from: Data(old.utf8)).featured)
    }
}
