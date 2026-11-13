import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Existing native API only. This convicts inline saved expansion, independently
/// of the future details model. It never presents a real modal or touches a provider.
@MainActor
final class SavedHistoryNativeRunRouteRedTests: XCTestCase {
    private final class Driver: ObservableObject {
        @Published var expanded = Set<UUID>()
        var calls: [UUID] = []
        var installs = 0
    }
    private struct Root: View {
        let messages: [CommandemChat.ChatMessage]
        @ObservedObject var driver: Driver
        var body: some View {
            ScrollView {
                TranscriptDocView(messages: messages, fontSizeName: "100", fontDesignName: "System", newMarker: nil,
                    expandedRuns: driver.expanded, onToggleRun: { id in
                        driver.calls.append(id)
                        driver.expanded = TranscriptDoc.togglingRunExpansion(id, messages: messages, newMarker: nil, expandedRuns: driver.expanded)
                    }, onInstalledHistoryDocument: { _, _, _ in driver.installs += 1 }, historyUnfoldToolRuns: false)
                    .frame(maxWidth: .infinity)
            }
        }
    }
    private func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
    private func until(_ condition: () -> Bool) -> Bool {
        let end=Date().addingTimeInterval(3)
        while !condition(),Date()<end { RunLoop.main.run(until:min(end,Date().addingTimeInterval(0.01))) }
        return condition()
    }
    private func source(_ saved: Bool) -> [CommandemChat.ChatMessage] {
        let marker="OWNED_NATIVE_ROUTE_INPUT " + String(repeating:"x",count:160)
        return (0..<(saved ? 400:2)).map { index in
            var message=CommandemChat.ChatMessage(role:saved ? "history_activity":"tool",text:"",historical:saved)
            message.toolName="exec_command";message.toolID="owned-call-\(index)"
            if saved {
                message.sourceID="owned-source-\(index)";message.recordRevision="revision-\(index)"
                message.historyPartial=true;message.historyActivityKind=index.isMultiple(of:2) ? "tool_call":"tool_output"
                message.toolInput=index.isMultiple(of:2) ? marker:""
                message.text=index.isMultiple(of:2) ? "":"Owned output"
            } else { message.toolInput=marker }
            return message
        }
    }
    private func deliver(saved: Bool) throws {
        guard TestPrefsOverride.active==nil,!AutoScrollLiveProbe.enabled else { return XCTFail("INSTRUMENT_INVALID: private defaults required") }
        _=NSApplication.shared;let originalKey=NSApp.keyWindow
        let suite="commandem.saved-route.red."+UUID().uuidString
        let defaults=try XCTUnwrap(ScratchDefaults(suiteName:suite)),prior=TestPrefsOverride.active
        TestPrefsOverride.active=defaults
        defer { TestPrefsOverride.active=prior;defaults.removePersistentDomain(forName:suite) }
        defaults.set("block",forKey:ChatAppearancePrefs.longUserStyleKey)
        let messages=source(saved),driver=Driver(),host=NSHostingView(rootView:AnyView(EmptyView()))
        host.frame=NSRect(x:0,y:0,width:640,height:300)
        let window=NSWindow(contentRect:host.frame,styleMask:[.borderless],backing:.buffered,defer:false)
        window.isReleasedWhenClosed=false;window.setFrameOrigin(NSPoint(x:-10000,y:-10000))
        defer {
            host.rootView=AnyView(EmptyView());window.contentView=nil;window.orderOut(nil);window.close()
            XCTAssertTrue(NSApp.keyWindow === originalKey,"Owned fixture must not take owner focus")
        }
        host.rootView=AnyView(Root(messages:messages,driver:driver).defaultAppStorage(defaults))
        window.contentView=host;window.setIsVisible(true);host.layoutSubtreeIfNeeded()
        XCTAssertTrue(until { driver.installs>0 },"INSTRUMENT_INVALID: native document never installed")
        let candidates=descendants(host).compactMap { $0 as? NSTextView }.filter { $0.delegate is TranscriptDocView.Coordinator }
        XCTAssertEqual(candidates.count,1)
        let text=try XCTUnwrap(candidates.first),owner=try XCTUnwrap(text.delegate as? TranscriptDocView.Coordinator)
        let storage=try XCTUnwrap(text.textStorage)
        XCTAssertFalse(storage.string.contains("OWNED_NATIVE_ROUTE_INPUT"),"Healthy collapsed admission must precede delivery")
        var actual:(URL,Int)?
        storage.enumerateAttribute(.link,in:NSRange(location:0,length:storage.length)) { value,range,stop in
            guard let url=value as? URL,let hit=TranscriptDoc.parseLink(url),hit.action=="toolrun",hit.id==messages[0].id else{return}
            actual=(url,range.location);stop.pointee=true
        }
        let click=try XCTUnwrap(actual,"INSTRUMENT_INVALID: actual run URL missing")
        let installed=driver.installs
        XCTAssertTrue(owner.textView(text,clickedOnLink:click.0,at:click.1))
        XCTAssertEqual(driver.calls,[messages[0].id],"Treatment delivered through actual native run delegate")
        XCTAssertTrue(until { driver.installs>installed },"INSTRUMENT_INVALID: click did not reach a subsequent native rebuild")
        let painted=try XCTUnwrap(text.textStorage).string
        XCTAssertEqual(owner.historyMessageIDs,messages.map(\.id))
        XCTAssertEqual(Set(owner.ranges.keys),Set(messages.map(\.id)))
        if saved {
            // Owner decision 2026-11-13: saved steps expand IN the chat. What this test protects is unchanged:
            // a click must never paint four hundred source bodies. It now paints a bounded preview (inside
            // the folded run's reading allowance) and a link to the bounded reader for the rest.
            let bodies=painted.components(separatedBy:"OWNED_NATIVE_ROUTE_INPUT").count-1
            XCTAssertGreaterThan(bodies,0,"SAVED_NATIVE_ROUTE_DID_NOT_EXPAND_IN_PLACE")
            XCTAssertLessThanOrEqual(bodies,NoteLookCaps.savedInlineRecords,"SAVED_NATIVE_ROUTE_EXPANDED_SOURCE_BODIES_INLINE")
            XCTAssertTrue(painted.contains("in a window"),"SAVED_NATIVE_ROUTE_LOST_THE_READER")
            XCTAssertLessThanOrEqual(painted.utf8.count,12_000,"SAVED_NATIVE_ROUTE_EXCEEDED_MAIN_DOCUMENT_BUDGET")
            XCTAssertNotNil(ChatHistoryViewport.sealNativeBody(try XCTUnwrap(text.textStorage)),"SAVED_NATIVE_ROUTE_EXPANSION_BROKE_THE_SEAL")
        } else {
            XCTAssertTrue(painted.contains("OWNED_NATIVE_ROUTE_INPUT"),"LIVE_INLINE_EXPANSION_WAS_DISABLED")
        }
    }
    func testActualSavedGroupClickExpandsABoundedPreviewNeverFourHundredSourceBodies() throws { try deliver(saved:true) }
    func testActualLiveGroupClickRetainsOrdinaryInlineExpansion() throws { try deliver(saved:false) }
}
