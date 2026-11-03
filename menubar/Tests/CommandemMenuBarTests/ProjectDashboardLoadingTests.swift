// Synthetic receiving Result flags prove policy only, never physical closure.
import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProjectDashboardLoadingTests: XCTestCase {
    private typealias Controller = ProjectDashboardLoading.Controller
    // Exact synthetic fixture file bytes; not output from an actual Go process.
    private static let synthetic = Data((#"""
{
  "schema_version": 1,
  "project": {
    "name": "Fixture",
    "working_dir": "/fixture/project"
  },
  "observed_at": "2026-11-03T00:00:00Z",
  "tracker": {
    "status": "available",
    "as_of": null,
    "reason": "Stored lane/run observations; liveness and delivery are not verified.",
    "rows": [
      {
        "kind": "lane",
        "id": "codex@fixture",
        "agent": "codex",
        "model": null,
        "account": null,
        "state": "busy",
        "live_verified": false,
        "current_task": null,
        "run_id": null,
        "session_id": "fixture-session",
        "last_completed": null,
        "actions": {
          "open": {
            "available": false,
            "reason": "Exact native route must be resolved by the client."
          },
          "steer": {
            "available": false,
            "reason": "Delivery authority not established."
          },
          "stop": {
            "available": false,
            "reason": "Exact live target not verified."
          }
        }
      }
    ],
    "has_more": false
  },
  "account_slots": {
    "status": "unavailable",
    "reason": "Account-bound lane capacity is not delivered.",
    "used": null,
    "limit": null
  },
  "missions": {
    "status": "available",
    "as_of": null,
    "reason": "Saved project manifest, not executing task evidence.",
    "rows": [
      {
        "id": "m-fixture",
        "title": "Example work",
        "status": "now",
        "done": 1,
        "total": 3
      }
    ],
    "has_more": false
  },
  "news": {
    "status": "unavailable",
    "as_of": null,
    "reason": "No saved exact-project activity observation available.",
    "rows": [],
    "has_more": false
  },
  "needs_you": {
    "status": "unavailable",
    "as_of": null,
    "reason": "No safely bounded canonical project Inbox reader; open Inbox for authoritative review.",
    "rows": [],
    "has_more": false
  },
  "health": {
    "status": "unavailable",
    "as_of": null,
    "reason": "No saved project snapshot available.",
    "project": null
  },
  "usage": {
    "status": "unavailable",
    "as_of": null,
    "reason": "No account-bound saved usage evidence; no provider probe was made.",
    "rows": [],
    "has_more": false
  },
  "limits": [
    "Saved observations do not verify process liveness, delivery, or account capacity."
  ],
  "sources": {
    "lanes": {
      "status": "available",
      "as_of": null,
      "reason": "Synthetic saved source observation"
    },
    "runs": {
      "status": "available",
      "as_of": null,
      "reason": "Synthetic saved source observation"
    },
    "receipts": {
      "status": "missing",
      "as_of": null,
      "reason": "Synthetic saved source observation"
    },
    "snapshot": {
      "status": "unavailable",
      "as_of": null,
      "reason": "Synthetic saved source observation"
    }
  }
}
"""# + "\n").utf8)

    private actor Probe {
        struct Call: Sendable {
            let executable: String
            let project: String
            let stdoutCap: Int
            let admission: ProjectNewsTransport.Admission
        }
        let result: ProjectNewsTransport.Result
        private var calls: [Call] = []
        init(_ result: ProjectNewsTransport.Result) { self.result = result }
        func receive(_ executable: String, _ project: String,
                     _ configuration: ProjectNewsTransport.Configuration) -> ProjectNewsTransport.Result {
            calls.append(.init(executable: executable, project: project,
                               stdoutCap: configuration.stdoutCap, admission: configuration.admission))
            return result
        }
        func recorded() -> [Call] { calls }
    }
    private actor InvocationGate {
        private var released = false
        private var waiter: CheckedContinuation<Void, Never>?
        func wait() async {
            if released { return }
            await withCheckedContinuation { waiter = $0 }
        }
        func release() { released = true; let next = waiter; waiter = nil; next?.resume() }
    }
    private func request(_ project: String = "Fixture") -> Controller.Request {
        .init(id: UUID(), context: .init(project: project, executable: "/synthetic/bin/commandem", mountID: UUID()), generation: UUID())
    }
    private func result(_ output: Data? = nil, exit: Int32? = 0,
                        failure: ProjectNewsTransport.Failure? = nil,
                        launched: Bool = true, terminated: Bool = true,
                        descriptors: Bool = true) -> ProjectNewsTransport.Result {
        .init(output: output ?? Self.synthetic, exitCode: exit, failure: failure, launched: launched,
              childTerminated: terminated, descriptorsClosed: descriptors)
    }
    private func loader(_ probe: Probe, configuration: ProjectNewsTransport.Configuration = .init()) -> Controller.Loader {
        ProjectDashboardLoading.loader(configuration: configuration) { executable, project, configuration in
            await probe.receive(executable, project, configuration)
        }
    }
    private func payload(project: String) throws -> Data {
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: Self.synthetic) as? [String: Any])
        object["project"] = ["name": project, "working_dir": "/fixture/project"]
        return try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
    }
    private func assertFailure(_ completion: Controller.Completion, _ expected: Controller.Failure,
                               file: StaticString = #filePath, line: UInt = #line) {
        guard case .closed(.failure(let actual)) = completion else {
            return XCTFail("Expected fixed closed failure", file: file, line: line)
        }
        XCTAssertEqual(actual, expected, file: file, line: line)
    }

    func testClosedOKDecodesExactScopeAndForwardsExactInputsAndConfiguration() async throws {
        let project = "literal cafe\u{0301}; '$() 🧪"
        let probe = Probe(result(try payload(project: project)))
        let req = request(project)
        var c = ProjectNewsTransport.Configuration()
        c.stdoutCap = 1024; c.admission = .init()
        let completion = await loader(probe, configuration: c)(req)
        guard case .closed(.value(let value)) = completion else { return XCTFail("Expected decoded value") }
        XCTAssertTrue(value.project.name.utf8.elementsEqual(project.utf8))
        XCTAssertEqual(value.project.workingDirectory, "/fixture/project", "Metadata retained, not verified current directory")
        XCTAssertNil(value.accountSlots.used); XCTAssertNil(value.accountSlots.limit)
        let calls = await probe.recorded()
        XCTAssertEqual(calls.count, 1)
        let call = try XCTUnwrap(calls.first)
        XCTAssertTrue(call.executable.utf8.elementsEqual(req.context.executable.utf8))
        XCTAssertTrue(call.project.utf8.elementsEqual(project.utf8))
        XCTAssertEqual(call.stdoutCap, 1024)
        XCTAssertTrue(call.admission === c.admission)
    }

    func testNonclosedFlagsRemainUnresolvedEvenWithUsableBodyOrCancellation() async {
        let flags: [(Bool, Bool, Bool)] = [(false, false, false), (true, false, false), (true, false, true), (true, true, false)]
        for (launched, terminated, descriptors) in flags {
            let probe = Probe(result(failure: .cancelled, launched: launched, terminated: terminated, descriptors: descriptors))
            let completion = await loader(probe)(request())
            guard case .unresolved = completion else { XCTFail("Unknown closure must retain logical slot"); continue }
            let calls = await probe.recorded()
            XCTAssertEqual(calls.count, 1)
        }
    }

    func testClosedNonzeroOrReceivingFailureCannotPublishEvenValidBody() async {
        let cases = [result(exit: 7), result(exit: nil), result(failure: .stdoutLimit),
                     result(failure: .deadline), ProjectNewsTransport.Result.refused(.busy)]
        for r in cases {
            let probe = Probe(r)
            assertFailure(await loader(probe)(request()), .loadFailed)
            let calls = await probe.recorded()
            XCTAssertEqual(calls.count, 1, "No retry or fallback receiving route")
        }
    }

    func testClosedOKMalformedAndWrongExactProjectRefuseThroughScopedDecoder() async throws {
        let composed = "caf\u{00e9}", decomposed = "cafe\u{0301}"
        XCTAssertEqual(composed, decomposed, "Opposed canonical equality calibration")
        let cases: [(Data, String)] = [(Data("{private-malformed-marker".utf8), "Fixture"),
                                     (Self.synthetic, "Other"), (try payload(project: composed), decomposed)]
        for (body, expected) in cases {
            let probe = Probe(result(body))
            assertFailure(await loader(probe)(request(expected)), .loadFailed)
        }
        let healthy = Probe(result(try payload(project: composed)))
        guard case .closed(.value(let value)) = await loader(healthy)(request(composed)) else { return XCTFail("Exact opposite must decode") }
        XCTAssertTrue(value.project.name.utf8.elementsEqual(composed.utf8))
    }

    func testClosedCancellationMapsFixedCodeAndTaskCancellationDoesNotOverrideUnknownClosure() async {
        assertFailure(await loader(Probe(result(failure: .cancelled)))(request()), .cancelled)
        for unresolved in [false, true] {
            let probe = Probe(result(terminated: !unresolved))
            let gate = InvocationGate(), req = request(), load = loader(probe)
            let task = Task {
                await gate.wait()
                return await load(req)
            }
            task.cancel()
            await gate.release()
            let completion = await task.value
            if unresolved {
                guard case .unresolved = completion else { XCTFail("Task cancellation is not closure proof"); continue }
            } else { assertFailure(completion, .cancelled) }
            let calls = await probe.recorded()
            XCTAssertEqual(calls.count, 1)
        }
    }

    func testActualGenericOwnerHoldsUnresolvedAdapterResultWithoutReplacement() async throws {
        let probe = Probe(result(terminated: false))
        let subject = Controller(loader: loader(probe))
        let req = request()
        subject.configure(req.context); subject.setVisible(true)
        let task = try XCTUnwrap(subject.currentTask)
        await task.value
        XCTAssertEqual(subject.phase, .waitingCleanup)
        XCTAssertNotNil(subject.inFlightRequest)
        XCTAssertNotNil(subject.currentTask)
        subject.refresh(); subject.configure(request("Other").context)
        subject.setVisible(false); subject.setVisible(true)
        let calls = await probe.recorded()
        XCTAssertEqual(calls.count, 1)
        XCTAssertEqual(subject.counts.loaderCalls, 1)
        XCTAssertEqual(subject.counts.valuePublications, 0)
        XCTAssertNil(subject.value)
        subject.deactivate()
        await task.value
        // This is the real generic owner's logical slot, not a real child.
    }
}
