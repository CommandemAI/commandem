import AppKit
import XCTest
import GestureContract
@testable import CommandemMenuBar

@MainActor
final class DesktopGestureNativeTests: XCTestCase {
    private func event(_ type: NSEvent.EventType, _ x: CGFloat, _ y: CGFloat, window: NSWindow) -> NSEvent {
        NSEvent.mouseEvent(with: type, location: NSPoint(x:x,y:y), modifierFlags: [],
            timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber,
            context: nil, eventNumber: 1, clickCount: 1, pressure: 1)!
    }
    func testHeldNativeDragPreviewsBeforeReleaseAndDispatchesOnce() {
        _ = NSApplication.shared
        let window = NSWindow(contentRect: NSRect(x:-10000,y:-10000,width:500,height:200),
            styleMask:[.titled],backing:.buffered,defer:false)
        window.isReleasedWhenClosed = false
        defer { window.orderOut(nil); window.contentView=nil; window.close() }
        let pad = DesktopGesturePadNSView(frame:NSRect(x:0,y:0,width:500,height:200))
        pad.profile = DesktopGestureProfile(); pad.profile.setEnabled(true)
        window.contentView=pad
        var calls:[DesktopGestureAction]=[]
        pad.perform = { calls.append($0) }
        pad.rightMouseDown(with:event(.rightMouseDown,100,100,window:window))
        pad.rightMouseDragged(with:event(.rightMouseDragged,150,100,window:window))
        XCTAssertTrue(pad.previewText.contains("Next tab"), "G1 native held-button feedback")
        XCTAssertEqual(calls, [], "tracking must never dispatch")
        if let directory=ProcessInfo.processInfo.environment["COMMANDEM_GESTURE_FIXTURE_DIR"],
           let bitmap=pad.bitmapImageRepForCachingDisplay(in:pad.bounds) {
            pad.cacheDisplay(in:pad.bounds,to:bitmap)
            try? bitmap.representation(using:.png,properties:[:])?.write(to:URL(fileURLWithPath:directory).appendingPathComponent("held-gesture-preview.png"))
        }
        pad.rightMouseUp(with:event(.rightMouseUp,150,100,window:window))
        pad.rightMouseUp(with:event(.rightMouseUp,150,100,window:window))
        XCTAssertEqual(calls, [.nextTab], "G2 release dispatches exactly once")
    }
    private func fixture() -> (NSWindow, DesktopGesturePadNSView) {
        _ = NSApplication.shared
        let window = NSWindow(contentRect:NSRect(x:-10000,y:-10000,width:600,height:300),styleMask:[.titled],backing:.buffered,defer:false)
        window.isReleasedWhenClosed = false
        let pad = DesktopGesturePadNSView(frame:NSRect(x:0,y:0,width:600,height:300))
        pad.profile = DesktopGestureProfile(); pad.profile.setEnabled(true); pad.identity = "original"; window.contentView = pad
        return (window,pad)
    }
    private func dispose(_ window:NSWindow) { window.orderOut(nil);window.contentView=nil;window.close() }
    private func draw(_ directions:[GestureDirection], pad:DesktopGesturePadNSView, window:NSWindow, release:Bool=true) {
        var point = NSPoint(x:200,y:150)
        pad.rightMouseDown(with:event(.rightMouseDown,point.x,point.y,window:window))
        for direction in directions {
            switch direction { case .left:point.x -= 40;case .right:point.x += 40;case .up:point.y += 40;case .down:point.y -= 40 }
            pad.rightMouseDragged(with:event(.rightMouseDragged,point.x,point.y,window:window))
        }
        if release { pad.rightMouseUp(with:event(.rightMouseUp,point.x,point.y,window:window)) }
    }
    func testMatchingPrefixThenUnmatchedSuffixClearsCandidate() {
        let (window,pad)=fixture();defer { dispose(window) }
        var calls=0, menus=0;pad.perform={ _ in calls += 1 };pad.nativeClick={ _ in menus += 1 }
        draw([.right,.up],pad:pad,window:window,release:false)
        XCTAssertTrue(pad.previewText.contains("No matching"))
        pad.rightMouseUp(with:event(.rightMouseUp,240,190,window:window))
        XCTAssertEqual(calls,0);XCTAssertEqual(menus,0)
    }
    func testEscapeKeyLatchesAndForeignEscapePassesThrough() {
        let (window,pad)=fixture();defer { dispose(window) }
        var calls=0,menus=0;pad.perform={ _ in calls += 1 };pad.nativeClick={ _ in menus += 1 }
        draw([.right],pad:pad,window:window,release:false)
        let escape=NSEvent.keyEvent(with:.keyDown,location:.zero,modifierFlags:[],timestamp:ProcessInfo.processInfo.systemUptime,
            windowNumber:window.windowNumber,context:nil,characters:"\u{1b}",charactersIgnoringModifiers:"\u{1b}",isARepeat:false,keyCode:53)!
        XCTAssertNil(pad.handleKey(escape));XCTAssertEqual(pad.previewText,"")
        pad.rightMouseDragged(with:event(.rightMouseDragged,280,150,window:window))
        pad.rightMouseUp(with:event(.rightMouseUp,280,150,window:window))
        XCTAssertEqual(calls,0);XCTAssertEqual(menus,0)
        let other=NSEvent.keyEvent(with:.keyDown,location:.zero,modifierFlags:[],timestamp:ProcessInfo.processInfo.systemUptime,
            windowNumber:window.windowNumber+1,context:nil,characters:"\u{1b}",charactersIgnoringModifiers:"\u{1b}",isARepeat:false,keyCode:53)!
        draw([.right],pad:pad,window:window,release:false)
        XCTAssertNotNil(pad.handleKey(other))
        pad.rightMouseUp(with:event(.rightMouseUp,240,150,window:window));XCTAssertEqual(calls,1)
    }
    func testDisabledUnavailableOverlongAndContextChangeNeverAct() {
        let (window,pad)=fixture();defer { dispose(window) }
        var calls=0;pad.perform={ _ in calls += 1 }
        pad.profile.setActionEnabled(.nextTab,false);draw([.right],pad:pad,window:window)
        pad.profile.setActionEnabled(.nextTab,true);pad.available={ _ in false };draw([.right],pad:pad,window:window)
        pad.available={ _ in true };draw([.right,.up,.left,.down,.right],pad:pad,window:window)
        draw([.right],pad:pad,window:window,release:false);pad.identity="changed";pad.validateOrigin()
        XCTAssertEqual(pad.previewText,"");pad.rightMouseUp(with:event(.rightMouseUp,240,150,window:window))
        XCTAssertEqual(calls,0)
    }
    func testRevisionChangeAndWindowDeactivationCancelImmediately() {
        let (window,pad)=fixture();defer { dispose(window) }
        var calls=0;pad.perform={ _ in calls += 1 }
        draw([.right],pad:pad,window:window,release:false);pad.profile.setEnabled(false)
        XCTAssertEqual(pad.previewText,"");pad.rightMouseUp(with:event(.rightMouseUp,240,150,window:window))
        pad.profile.setEnabled(true);draw([.right],pad:pad,window:window,release:false)
        NotificationCenter.default.post(name:NSWindow.didResignKeyNotification,object:window)
        XCTAssertEqual(pad.previewText,"");pad.rightMouseUp(with:event(.rightMouseUp,240,150,window:window));XCTAssertEqual(calls,0)
    }
    func testOrdinaryNativeClickForwardsOnceButDrawnMismatchNeverDoes() {
        let (window,pad)=fixture();defer { dispose(window) }
        var menus=0;pad.nativeClick={ _ in menus += 1 }
        pad.rightMouseDown(with:event(.rightMouseDown,100,100,window:window))
        pad.rightMouseUp(with:event(.rightMouseUp,100,100,window:window))
        pad.rightMouseUp(with:event(.rightMouseUp,100,100,window:window));XCTAssertEqual(menus,1)
        draw([.left,.down],pad:pad,window:window);XCTAssertEqual(menus,1)
    }
    func testReleaseCannotExecuteUnpreviewedFinalSegment() {
        let (window,pad)=fixture();defer { dispose(window) }
        var calls=0;pad.perform={ _ in calls += 1 }
        draw([.down],pad:pad,window:window,release:false)
        pad.rightMouseUp(with:event(.rightMouseUp,240,110,window:window)) // adds right only at up
        XCTAssertEqual(calls,0)
    }
    func testRecorderUsesNativeSequenceAndNeverDispatches() {
        let (window,pad)=fixture();defer { dispose(window) }
        pad.practice=true;var calls=0;var recorded:[GestureDirection]=[]
        pad.perform={ _ in calls += 1 };pad.recorded={ recorded=$0 }
        draw([.down,.right],pad:pad,window:window)
        XCTAssertEqual(recorded,[.down,.right]);XCTAssertEqual(calls,0)
        XCTAssertEqual(pad.profile.bindings.first(where:{ $0.action == .closeTab })?.stroke.directions,[.down,.right])
    }
    func testProjectEndpointUsesOnlyOriginWindowAndPane() {
        let (window,pad)=fixture();defer { dispose(window) }
        let (other,otherPad)=fixture();defer { dispose(other) }
        pad.project="fixture";pad.secondary=true
        let target=DesktopGestureProjectTargetNSView(frame:.zero), foreign=DesktopGestureProjectTargetNSView(frame:.zero)
        pad.addSubview(target);otherPad.addSubview(foreign)
        var requests:[Int]=[],foreignCalls=0
        target.available={ project,secondary,_ in project == "fixture" && secondary }
        target.step={ _,secondary,delta in XCTAssertTrue(secondary);requests.append(delta) }
        foreign.available={ _,_,_ in true };foreign.step={ _,_,_ in foreignCalls += 1 }
        draw([.up],pad:pad,window:window);draw([.down],pad:pad,window:window)
        XCTAssertEqual(requests,[-1,1]);XCTAssertEqual(foreignCalls,0)
    }
}
