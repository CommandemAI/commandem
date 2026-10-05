import GestureContract
import XCTest

/// The mobile logic harness consumes the public shared package, not a copy of
/// desktop recognition. This does not certify touch/pointer capture or a view.
final class MobileGestureContractTests: XCTestCase {
    func testMobileUsesSharedCoordinatesAndBoundedRecognition() throws {
        let context = InvocationContext(viewID: "shortcut-pad", contextRevision: 1, bindingRevision: 0)
        for platform in [GesturePlatform.iOS, .iPadOS] {
            var capture = DirectionalGestureRecognizer(
                configuration: try GestureRecognitionConfiguration(segmentThreshold: 24, maximumDuration: 5),
                context: context, platform: platform, surface: .shortcutPad,
                origin: GestureSample(x: 0, y: 0, timestamp: 0, convention: .yDown)
            )
            let release = capture.release(
                GestureSample(x: 0, y: -24, timestamp: 1, convention: .yDown),
                currentContext: context
            )
            let input = GestureInput(platform: platform, surface: .shortcutPad,
                                     pattern: .stroke(try GestureStroke(directions: [.up])))
            XCTAssertEqual(release?.result, .recognized(input))
            XCTAssertEqual(release?.context, context)
            XCTAssertNil(capture.release(GestureSample(x: 0, y: -24, timestamp: 2, convention: .yDown),
                                         currentContext: context))
        }
    }

    func testMobileCannotUseAChangedPadContext() throws {
        let origin = InvocationContext(viewID: "shortcut-pad", contextRevision: 1, bindingRevision: 0)
        let changed = InvocationContext(viewID: "shortcut-pad", contextRevision: 2, bindingRevision: 0)
        var capture = DirectionalGestureRecognizer(
            configuration: try GestureRecognitionConfiguration(segmentThreshold: 24, maximumDuration: 5),
            context: origin, platform: .iPadOS, surface: .shortcutPad,
            origin: GestureSample(x: 0, y: 0, timestamp: 0)
        )
        let release = capture.release(GestureSample(x: 24, y: 0, timestamp: 1), currentContext: changed)
        XCTAssertEqual(release?.result, .cancelled(.contextChanged))
        XCTAssertEqual(release?.context, origin)
    }
}
