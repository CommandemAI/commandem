import AppKit
import SwiftUI
import XCTest
import GestureContract
import GestureRecording
@testable import CommandemMenuBar

@MainActor
final class DesktopGestureHostedTests:XCTestCase {
    private func descendants(_ root:NSView) -> [NSView] {
        var stack=[root],result:[NSView]=[]
        while let view=stack.popLast() { result.append(view);stack.append(contentsOf:view.subviews) }
        return result
    }
    private func control(_ identifier:String, in root:NSView) -> NSObject? {
        var queue:[Any]=[root],seen=Set<ObjectIdentifier>()
        while !queue.isEmpty {
            guard let object=queue.removeFirst() as? NSObject,seen.insert(ObjectIdentifier(object)).inserted else { continue }
            if let accessible=object as? any NSAccessibilityProtocol {
                if accessible.accessibilityIdentifier() == identifier { return object }
                queue += accessible.accessibilityChildren() ?? []
            } else if (object as AnyObject).accessibilityRole != nil {
                let dynamic:AnyObject=object
                if dynamic.accessibilityIdentifier?() == identifier { return object }
                queue += dynamic.accessibilityChildren?() ?? []
            } else {
                if object.accessibilityAttributeValue(.identifier) as? String == identifier { return object }
                queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            }
            if let view=object as? NSView { queue += view.subviews }
        }
        return nil
    }
    private func press(_ object:NSObject) {
        if let accessible=object as? any NSAccessibilityProtocol { _=accessible.accessibilityPerformPress() }
        else if (object as AnyObject).accessibilityPerformPress != nil {
            let dynamic:AnyObject=object;_=dynamic.accessibilityPerformPress?()
        } else { object.accessibilityPerformAction(.press) }
    }
    func testMountedSettingsToggleResetRecorderAndVisualEvidence() throws {
        _=NSApplication.shared
        let profile=DesktopGestureProfile()
        let window=NSWindow(contentRect:NSRect(x:-10000,y:-10000,width:640,height:760),styleMask:[.titled],backing:.buffered,defer:false)
        window.isReleasedWhenClosed=false;window.appearance=NSAppearance(named:.aqua)
        defer { window.orderOut(nil);window.contentView=nil;window.close() }
        let host=NSHostingView(rootView:DesktopGestureSettings(profile:profile).padding().background(Color(nsColor:.windowBackgroundColor)).environment(\.accessibilityEnabled,true).environment(\.colorScheme,.light))
        host.frame=NSRect(x:0,y:0,width:640,height:760);window.contentView=host;window.setIsVisible(true);window.makeFirstResponder(nil)
        host.layoutSubtreeIfNeeded();RunLoop.main.run(until:Date().addingTimeInterval(0.05))
        let toggle=try XCTUnwrap(control("desktop-gesture-enable",in:host))
        press(toggle)
        RunLoop.main.run(until:Date().addingTimeInterval(0.02))
        XCTAssertTrue(profile.enabled,"actual Settings toggle must opt in to live activation")
        _=profile.assign([.right,.down],to:.closeTab)
        let reset=try XCTUnwrap(control("desktop-gesture-reset",in:host))
        press(reset);RunLoop.main.run(until:Date().addingTimeInterval(0.02))
        XCTAssertEqual(profile.bindings.first { $0.action == .closeTab }?.stroke.directions,[.down,.right])
        let pad=try XCTUnwrap(descendants(host).compactMap { $0 as? StrokeRecordingView }.first)
        XCTAssertEqual(pad.allowedButtons, [1], "Commandem keeps right-button-only recording")
        XCTAssertEqual(pad.frame.height, 80, accuracy: 1, "Shared canvas honors the existing SwiftUI surface height")
        pad.layoutSubtreeIfNeeded()
        XCTAssertEqual(pad.frame.height, 80, accuracy: 1, "Native layout cannot change the SwiftUI surface height")
        XCTAssertGreaterThan(pad.hintBounds.height, 0, "Practice hint must have visible bounds")
        XCTAssertLessThanOrEqual(pad.hintBounds.maxY, pad.bounds.maxY, "Practice hint must fit the mounted canvas")
        let frame=pad.convert(pad.bounds,to:nil)
        var point=NSPoint(x:frame.midX,y:frame.midY)
        func event(_ type:NSEvent.EventType) -> NSEvent {
            NSEvent.mouseEvent(with:type,location:point,modifierFlags:[],timestamp:ProcessInfo.processInfo.systemUptime,
                windowNumber:window.windowNumber,context:nil,eventNumber:1,clickCount:1,pressure:1)!
        }
        let downEvent = event(.rightMouseDown)
        pad.rightMouseDown(with:downEvent)
        XCTAssertTrue(pad.isRecording, "mounted down: button=\(downEvent.buttonNumber) type=\(downEvent.type.rawValue) sameWindow=\(pad.window === window) sheet=\(window.attachedSheet != nil)")
        point.x += 40;pad.rightMouseDragged(with:event(.rightMouseDragged))
        XCTAssertTrue(pad.isRecording, "mounted move: hint=\(pad.hint)")
        XCTAssertTrue(pad.hint.contains("Next tab"), "Mounted shared canvas previews the host action before release")
        XCTAssertTrue(pad.hint.contains("practice only"))
        point.y += 40;pad.rightMouseDragged(with:event(.rightMouseDragged));pad.rightMouseUp(with:event(.rightMouseUp))
        RunLoop.main.run(until:Date().addingTimeInterval(0.02))
        XCTAssertEqual(profile.bindings.first { $0.action == .nextTab }?.stroke.directions,[.right],"recording stays inert")
        press(try XCTUnwrap(control("desktop-gesture-apply",in:host)))
        RunLoop.main.run(until:Date().addingTimeInterval(0.02))
        XCTAssertEqual(profile.bindings.first { $0.action == .nextTab }?.stroke.directions,[.right,.up],"real Apply must activate recorded stroke")
        // Cancellation must not overwrite the recorded field or install a binding.
        pad.rightMouseDown(with:event(.rightMouseDown));point.x -= 40;pad.rightMouseDragged(with:event(.rightMouseDragged))
        let escape = try XCTUnwrap(NSEvent.keyEvent(with:.keyDown,location:.zero,modifierFlags:[],timestamp:ProcessInfo.processInfo.systemUptime,
            windowNumber:window.windowNumber,context:nil,characters:"\u{1b}",charactersIgnoringModifiers:"\u{1b}",isARepeat:false,keyCode:53))
        XCTAssertTrue(pad.handleCancellationKey(escape))
        pad.rightMouseUp(with:event(.rightMouseUp))
        XCTAssertEqual(profile.bindings.first { $0.action == .nextTab }?.stroke.directions,[.right,.up])
        if let directory=ProcessInfo.processInfo.environment["COMMANDEM_GESTURE_FIXTURE_DIR"] {
            host.layoutSubtreeIfNeeded()
            let bitmap=try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in:host.bounds))
            host.cacheDisplay(in:host.bounds,to:bitmap)
            try XCTUnwrap(bitmap.representation(using:.png,properties:[:])).write(to:URL(fileURLWithPath:directory).appendingPathComponent("mouse-gesture-settings.png"))
        }
    }
}
