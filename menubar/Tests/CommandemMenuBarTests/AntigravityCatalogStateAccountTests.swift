import XCTest
@testable import CommandemMenuBar

@MainActor
final class AntigravityCatalogStateAccountTests: XCTestCase {
    private func wire(_ models: [String]) -> Data {
        let object: [String: Any] = [
            "agent": "antigravity", "catalog_status": "available", "models": models,
            "model_labels": Dictionary(uniqueKeysWithValues: models.map { ($0, $0 + " label") }),
            "catalog_text": models.joined(separator: "\n")]
        return try! JSONSerialization.data(withJSONObject: object)
    }

    func testBothDirectionsStayApart() {
        let state = AntigravityCatalogState()
        XCTAssertTrue(state.accept(wire(["a", "b"])))
        XCTAssertTrue(state.accept(wire(["a", "b", "c"]), account: "paid"))
        XCTAssertEqual(state.models, ["a", "b"])
        XCTAssertEqual(state.models(for: "paid"), ["a", "b", "c"])
        XCTAssertTrue(state.accept(wire(["z"])))
        XCTAssertEqual(state.models(for: "paid"), ["a", "b", "c"], "a default response never reaches a named profile")
        XCTAssertEqual(state.labels(for: "paid")["c"], "c label")
    }

    func testLateResponseForOneAccountIsNeverAcceptedIntoAnother() {
        let state = AntigravityCatalogState()
        let paid = state.beginObservation(account: "paid")
        let other = state.beginObservation(account: "other")
        XCTAssertNotEqual(paid, other, "tickets are unique across accounts")
        XCTAssertFalse(state.accept(wire(["c"]), ticket: paid, account: "other"), "paid's ticket cannot publish for other")
        XCTAssertFalse(state.accept(wire(["c"]), ticket: other, account: "paid"))
        XCTAssertTrue(state.accept(wire(["c"]), ticket: paid, account: "paid"))
        XCTAssertEqual(state.models(for: "other"), [])
        // Out of order within one account: the older ticket is retired.
        let old = state.beginObservation(account: "paid")
        let new = state.beginObservation(account: "paid")
        XCTAssertTrue(state.accept(wire(["n"]), ticket: new, account: "paid"))
        XCTAssertFalse(state.accept(wire(["o"]), ticket: old, account: "paid"))
        XCTAssertEqual(state.models(for: "paid"), ["n"])
        XCTAssertEqual(state.models, [], "default untouched throughout")
    }

    func testForgetDropsOnlyThatProfilesCatalogue() {
        let state = AntigravityCatalogState()
        state.accept(wire(["d"]))
        state.accept(wire(["p"]), account: "paid")
        state.accept(wire(["q"]), account: "other")
        let inFlight = state.beginObservation(account: "paid")
        state.forget(account: "paid")
        XCTAssertEqual(state.models(for: "paid"), [])
        XCTAssertEqual(state.state(for: "paid"), .notChecked)
        XCTAssertFalse(state.accept(wire(["late"]), ticket: inFlight, account: "paid"), "removed profile accepts no late response")
        XCTAssertEqual(state.models(for: "other"), ["q"])
        XCTAssertEqual(state.models, ["d"])
        state.forget(account: "default")
        XCTAssertEqual(state.models, ["d"], "default cannot be forgotten")
    }

    func testDefaultOnlyBehaviourIsUnchanged() {
        let state = AntigravityCatalogState()
        let ticket = state.beginObservation()
        XCTAssertTrue(state.isCurrent(ticket))
        XCTAssertTrue(state.accept(wire(["a"]), ticket: ticket))
        XCTAssertEqual(state.models, ["a"])
        XCTAssertEqual(state.models(for: "default"), ["a"])
        XCTAssertEqual(state.statusText, "Antigravity returned 1 model choices.")
        XCTAssertEqual(state.statusText, state.statusText(for: "default"))
        XCTAssertFalse(state.accept(wire(["b"]), ticket: ticket &+ 99))
    }
}
