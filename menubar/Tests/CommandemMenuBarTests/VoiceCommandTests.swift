import XCTest
@testable import CommandemMenuBar

final class VoiceCommandTests: XCTestCase {
    func testReadCommands() {
        XCTAssertEqual(VoiceCommand.parse("What needs my attention?")?.kind, .attention)
        XCTAssertEqual(VoiceCommand.parse("show the queue")?.arguments, ["queue"])
        XCTAssertEqual(VoiceCommand.parse("status for Commandem")?.arguments, ["status", "Commandem"])
    }

    func testProjectDispatchCommandsPreserveSpokenName() {
        XCTAssertEqual(VoiceCommand.parse("Open project Demo Bot")?.arguments, ["open", "Demo Bot"])
        XCTAssertEqual(VoiceCommand.parse("snooze Pathem")?.arguments,
                       ["snooze", "Pathem", "--for", "24h"])
    }

    func testDestructiveCommandIsMarkedForConfirmation() {
        let command = VoiceCommand.parse("Stop everything")
        XCTAssertEqual(command?.arguments, ["kill", "--all"])
        XCTAssertEqual(command?.destructive, true)
    }

    func testUnsafeAndConversationalSpeechFallsBackToChat() {
        XCTAssertNil(VoiceCommand.parse("approve the pending tool"))
        XCTAssertNil(VoiceCommand.parse("run rm dash rf"))
        XCTAssertNil(VoiceCommand.parse("can you explain the queue"))
        XCTAssertNil(VoiceCommand.parse("status PROJECT"))
        XCTAssertNil(VoiceCommand.parse(""))
    }

    func testCommandInterpretationRequiresExplicitWakePhrase() {
        XCTAssertNil(VoiceCommand.explicitRequest(
            in: "let's see if this is working", agentName: "Commander"))
        XCTAssertEqual(VoiceCommand.explicitRequest(
            in: "Commander, show the queue", agentName: "Commander"),
                       "show the queue")
        XCTAssertEqual(VoiceCommand.explicitRequest(
            in: "Computer status Pathem", agentName: "Computer"),
                       "status Pathem")
        // Commander is the old name of the Admiral and stays a hidden spoken alias.
        XCTAssertEqual(VoiceCommand.explicitRequest(
            in: "Commander status Pathem", agentName: "Computer"), "status Pathem")
        XCTAssertNil(VoiceCommand.explicitRequest(
            in: "Pathem status Pathem", agentName: "Computer"))
    }

    func testVoiceWakeWordAcceptsBoundedRecognitionVariants() {
        XCTAssertEqual(VoiceCommand.explicitRequest(
            in: "Commanders, show the queue", agentName: "Commander"),
                       "show the queue")
        XCTAssertEqual(VoiceCommand.explicitRequest(
            in: "Commander's status Pathem", agentName: "Commander"),
                       "status Pathem")
        XCTAssertEqual(VoiceCommand.explicitRequest(
            in: "Comander open Commandem", agentName: "Commander"),
                       "open Commandem")
        XCTAssertNil(VoiceCommand.explicitRequest(
            in: "Commando show the queue", agentName: "Commander"))
        XCTAssertNil(VoiceCommand.explicitRequest(
            in: "Rex show the queue", agentName: "Rey"),
                     "short configured names must remain exact")
    }

    func testWakeVariantStillNeedsAllowlistedCommandGrammar() {
        let request = VoiceCommand.explicitRequest(
            in: "Commanders are working", agentName: "Commander")
        XCTAssertEqual(request, "are working")
        XCTAssertNil(request.flatMap(VoiceCommand.parse))
    }

    func testSpokenConfirmationUsesAClosedVocabulary() {
        let queue = VoiceCommand(kind: .queue, project: nil)
        for phrase in ["run", "yes", "confirm", "execute it", "go ahead"] {
            XCTAssertEqual(VoiceCommand.confirmation(in: phrase, for: queue), .execute)
        }
        for phrase in ["cancel", "no", "never mind", "don't run"] {
            XCTAssertEqual(VoiceCommand.confirmation(in: phrase, for: queue), .cancel)
        }
        XCTAssertNil(VoiceCommand.confirmation(in: "I suppose that looks okay", for: queue))
        XCTAssertTrue(queue.spokenConfirmationPrompt.contains("Show the agent queue"))
    }

    func testDestructiveSpokenConfirmationRequiresTheFullPhrase() {
        let stop = VoiceCommand(kind: .stopEverything, project: nil)
        for insufficient in ["yes", "run", "confirm", "do it", "go ahead"] {
            XCTAssertNil(VoiceCommand.confirmation(in: insufficient, for: stop))
        }
        XCTAssertEqual(VoiceCommand.confirmation(
            in: "confirm stop everything", for: stop), .execute)
        XCTAssertEqual(VoiceCommand.confirmation(in: "cancel", for: stop), .cancel)
        XCTAssertTrue(stop.spokenConfirmationPrompt.contains("confirm stop everything"))
    }

    func testVoiceCommandExecutesThroughCommandemTransport() async throws {
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_TEST_VOICE_CLI"],
              !path.isEmpty else {
            throw XCTSkip("set COMMANDEM_TEST_VOICE_CLI to exercise the installed CLI")
        }
        guard let command = VoiceCommand.parse("status Commandem") else {
            XCTFail("status command did not parse")
            return
        }

        let response = await CommandemExec.capture(commandemPath: path, command.arguments)
        XCTAssertTrue(response.ok, response.combined)
        XCTAssertTrue(response.output.localizedCaseInsensitiveContains("Commandem"),
                      response.output)
    }

    func testAppleFallbackPromptHasAClosedCommandVocabulary() {
        let prompt = VoiceCommand.appleMappingPrompt("could you wake up Demo Bot")
        for command in ["what needs my attention", "queue", "status PROJECT", "open PROJECT",
                        "snooze PROJECT", "stop everything", "output NONE"] {
            XCTAssertTrue(prompt.contains(command), "missing \(command)")
        }
        XCTAssertFalse(prompt.contains("approve"))
        XCTAssertFalse(prompt.contains("exec"))
    }
}
