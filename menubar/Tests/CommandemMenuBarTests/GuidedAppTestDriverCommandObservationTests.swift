#if DEBUG
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Specific command-local gate controls. No windows, app actions or provider.
@MainActor
final class GuidedAppTestDriverCommandObservationTests: XCTestCase {
    private typealias Gate = GuidedAppTestDriverSlice.CommandObservationGate
    private let generation = UUID()

    func testHealthyHomeObservationIsCapturedExactlyOnce() throws {
        var gate = Gate(nonce: UUID(), expected: .home)
        let token = try XCTUnwrap(gate.capture(command: "home", requestID: nil,
            readyRequestID: nil, generation: generation))
        XCTAssertTrue(gate.accepts(token))
        XCTAssertNil(gate.capture(command: "home", requestID: nil,
            readyRequestID: nil, generation: generation))
    }

    func testHealthyCreatedObservationRetainsIdentityAfterConsumption() throws {
        let request = UUID()
        var gate = Gate(nonce: UUID(), expected: .created(request))
        var current: UUID? = request
        let token = try XCTUnwrap(gate.capture(command: "projectCreatedOpen", requestID: current,
            readyRequestID: current, generation: generation))
        current = nil // the actual handler consumes the request before its defer
        XCTAssertNil(current)
        XCTAssertEqual(token.requestID, request)
        XCTAssertEqual(token.generation, generation)
        XCTAssertTrue(gate.accepts(token))
        XCTAssertNil(gate.capture(command: "projectCreatedOpen", requestID: request,
            readyRequestID: request, generation: generation))
    }

    func testWrongCommandAndWaitingCannotFulfillCreatedObservation() {
        let request = UUID()
        var gate = Gate(nonce: UUID(), expected: .created(request))
        for command in ["home", "palette", "projectCreatedOpenWaiting", "appTestDriver:guidedHandoff:record:unrelated"] {
            XCTAssertNil(gate.capture(command: command, requestID: request,
                readyRequestID: request, generation: generation), command)
        }
        XCTAssertNil(gate.captured)
        XCTAssertNotNil(gate.capture(command: "projectCreatedOpen", requestID: request,
            readyRequestID: request, generation: generation))
    }

    func testWrongRequestOrReadyIdentityCannotFulfillObservation() {
        let request = UUID()
        var gate = Gate(nonce: UUID(), expected: .created(request))
        let cases: [(UUID?, UUID?)] = [(nil, request), (UUID(), request),
                                       (request, nil), (request, UUID())]
        for pair in cases {
            XCTAssertNil(gate.capture(command: "projectCreatedOpen", requestID: pair.0,
                readyRequestID: pair.1, generation: generation))
        }
        XCTAssertNil(gate.captured)
        XCTAssertNotNil(gate.capture(command: "projectCreatedOpen", requestID: request,
            readyRequestID: request, generation: generation))
    }

    func testDifferentProbeNonceAndGenerationAreNotAccepted() throws {
        var original = Gate(nonce: UUID(), expected: .home)
        let token = try XCTUnwrap(original.capture(command: "home", requestID: nil,
            readyRequestID: nil, generation: generation))
        var other = Gate(nonce: UUID(), expected: .home)
        let otherToken = try XCTUnwrap(other.capture(command: "home", requestID: nil,
            readyRequestID: nil, generation: UUID()))
        XCTAssertFalse(other.accepts(token))
        XCTAssertFalse(original.accepts(otherToken))
        let changedGeneration = GuidedAppTestDriverSlice.CommandObservation(
            nonce: token.nonce, generation: UUID(), command: token.command,
            requestID: token.requestID)
        XCTAssertFalse(original.accepts(changedGeneration))
        XCTAssertNotEqual(token.nonce, otherToken.nonce)
        XCTAssertNotEqual(token.generation, otherToken.generation)
    }

    func testCreatedCommandCannotFulfillHomeObservation() {
        var gate = Gate(nonce: UUID(), expected: .home)
        let request = UUID()
        XCTAssertNil(gate.capture(command: "projectCreatedOpen", requestID: request,
            readyRequestID: request, generation: generation))
        XCTAssertNil(gate.captured)
        XCTAssertNotNil(gate.capture(command: "home", requestID: nil,
            readyRequestID: nil, generation: generation))
    }
}
#endif
