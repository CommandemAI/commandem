import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SidebarCountBadgeReceivingTests: XCTestCase {
    private func projection(projects: Int, items: Int) throws -> NeedsYouProjectProjection {
        let rows = (0..<projects).map { ["name": "Fixture\($0)", "working_dir": "/fixture/\($0)"] }
        let registered = try JSONDecoder().decode([CommandemProject].self,
            from: JSONSerialization.data(withJSONObject: rows))
        return NeedsYouProjectProjection(projects: registered, rawItemCount: items,
            rawItemCountIsKnown: true, inboxOnlyItems: [])
    }

    func testCaptionLeadsWithTheSameProjectCountAsTheSegment() throws {
        let fixture = try projection(projects: 8, items: 9)
        XCTAssertEqual(fixture.projectCount, 8)
        XCTAssertEqual(fixture.rawItemCount, 9)
        XCTAssertEqual(fixture.sidebarLine, "8 projects need you, 9 items")
        XCTAssertEqual(try projection(projects: 1, items: 1).sidebarLine, "1 project needs you, 1 item")
        XCTAssertNil(try projection(projects: 0, items: 0).sidebarLine)
    }

    func testActualCountCapsulesFitTheMinimumAndWiderHeader() throws {
        for width: CGFloat in [258, 320] {
            var frames: [String: CGRect] = [:]
            let previous = SidebarFilterProbe.sink
            SidebarFilterProbe.sink = { frames[$0] = $1 }
            defer { SidebarFilterProbe.sink = previous }
            let host = NSHostingView(rootView:
                SidebarFilterHeader(selection: Binding.constant(0), options: [
                    SidebarFilterOption(value: 0, label: "All", id: "counts.all"),
                    SidebarFilterOption(value: 1, label: "Needs you (8)", id: "counts.needs",
                                        shortLabel: "Needs", compactLabel: "Needs you", count: 8),
                    SidebarFilterOption(value: 2, label: "Active (128)", id: "counts.active",
                                        shortLabel: "Active", compactLabel: "Active", count: 128),
                ]) {
                    Button {} label: { Image(systemName: "rectangle.3.group") }.sidebarIconHit()
                    Button {} label: { Image(systemName: "slider.horizontal.3") }.sidebarIconHit()
                }.frame(width: width))
            let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 40),
                styleMask: .borderless, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host; host.frame = NSRect(x: 0, y: 0, width: width, height: 40)
            defer {
                host.rootView = SidebarFilterHeader(selection: Binding.constant(0), options: []) {
                    Button {} label: { Image(systemName: "rectangle.3.group") }.sidebarIconHit()
                    Button {} label: { Image(systemName: "slider.horizontal.3") }.sidebarIconHit()
                }.frame(width: width)
                window.orderOut(nil); window.contentView = nil; window.close()
                XCTAssertFalse(window.isVisible)
            }
            host.layoutSubtreeIfNeeded()
            for key in ["segment.0", "segment.1", "segment.2"] {
                XCTAssertGreaterThan((frames[key] ?? .zero).width, 0, "Actual three-way filter must remain mounted")
            }
            for key in ["count.1", "count.2"] {
                let rect = frames[key] ?? .zero
                XCTAssertGreaterThan(rect.width, 0, "Expected an actual shared capsule at \(key), width \(width)")
                if rect.width > 0 {
                    XCTAssertGreaterThanOrEqual(rect.minX, SidebarFilterMetrics.inset - 0.5)
                    XCTAssertLessThanOrEqual(rect.maxX, width - SidebarFilterMetrics.inset + 0.5)
                }
            }
        }
    }
    func testProductionUsesProjectionAndExactSharedCountCapsules() throws {
        var root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        while root.path != "/", !FileManager.default.fileExists(atPath: root.appendingPathComponent("Package.swift").path) { root.deleteLastPathComponent() }
        let sources = root.appendingPathComponent("Sources/CommandemMenuBar")
        let window = try String(contentsOf: sources.appendingPathComponent("CommandemWindow.swift"), encoding: .utf8)
        XCTAssertTrue(window.contains("count: needsProjection.projectCount"))
        XCTAssertTrue(window.contains("count: activeCount"))
        let header = try String(contentsOf: sources.appendingPathComponent("SidebarFilterHeader.swift"), encoding: .utf8)
        XCTAssertTrue(header.contains("ProjectUnreadBadge(count: count, density: .expanded, maximum: nil)"))
        XCTAssertTrue(header.contains("count > 0"), "Zero count is hidden, never bare zero")
    }

    func testCountHeaderRendersNarrowWideLightDarkAndOff() throws {
        let explicit = ProcessInfo.processInfo.environment["COMMANDEM_SIDEBAR_COUNT_RENDER_DIR"]
        let output = URL(fileURLWithPath: explicit ?? "/tmp/sidebar-count-fixture-\(UUID().uuidString)", isDirectory: true)
        let resolvedOutput = output.resolvingSymlinksInPath().path
        guard resolvedOutput.hasPrefix("/tmp/") || resolvedOutput.hasPrefix("/private/tmp/") else { return XCTFail("INSTRUMENT_INVALID: render output must be private temporary state") }
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let attributes = try FileManager.default.attributesOfItem(atPath: output.path)
        guard attributes[.type] as? FileAttributeType == .typeDirectory,
              (attributes[.ownerAccountID] as? NSNumber)?.uint32Value == getuid(),
              (attributes[.posixPermissions] as? NSNumber)?.intValue == 0o700,
              try FileManager.default.contentsOfDirectory(atPath: output.path).isEmpty else {
            return XCTFail("INSTRUMENT_INVALID: output must be private owned empty directory")
        }
        defer { if explicit == nil { try? FileManager.default.removeItem(at: output) } }
        var renderedCount = 0
        let suite = "sidebar-counts-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        for level in [ChatColourLevel.vivid, .off] {
            defaults.set(level.rawValue, forKey: TranscriptLookPrefs.colourKey)
            for dark in [false, true] {
                for width: CGFloat in [258, 320] {
                    for counts in [(8, 0), (128, 128)] {
                        let caseID = "\(Int(width))-\(counts.0)-\(counts.1)-\(level.rawValue)-\(dark ? "dark" : "light")"
                        if let only = ProcessInfo.processInfo.environment["COMMANDEM_SIDEBAR_COUNT_ONLY"], only != caseID { continue }
                        let model = try projection(projects: counts.0, items: counts.0 + 1)
                        let root = AnyView(VStack(alignment: .leading, spacing: 0) {
                            SidebarFilterHeader(selection: Binding.constant(0), options: [
                                SidebarFilterOption(value: 0, label: "All", id: "render.all"),
                                SidebarFilterOption(value: 1, label: model.filterLabel, id: "render.needs", shortLabel: "Needs", compactLabel: "Needs you", count: model.projectCount),
                                SidebarFilterOption(value: 2, label: "Active (\(counts.1))", id: "render.active", shortLabel: "Active", compactLabel: "Active", count: counts.1),
                            ]) {
                                Button {} label: { Image(systemName: "rectangle.3.group") }.sidebarIconHit()
                                Button {} label: { Image(systemName: "slider.horizontal.3") }.sidebarIconHit()
                            }
                            Text(model.sidebarLine ?? "").font(.caption).foregroundStyle(.secondary)
                                .padding(.horizontal, 10).padding(.bottom, 6)
                        }.buttonStyle(.borderless).font(.body)
                            .frame(width: width, height: 66, alignment: .topLeading)
                            .background(Color(nsColor: .windowBackgroundColor))
                            .defaultAppStorage(defaults).environment(\.colorScheme, dark ? .dark : .light))
                        let name = "counts-\(Int(width))-\(counts.0)-\(counts.1)-\(level.rawValue)-\(dark ? "dark" : "light").png"
                        try autoreleasepool {
                            let host = NSHostingView(rootView: root)
                            let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 66), styleMask: .borderless, backing: .buffered, defer: false)
                            window.isReleasedWhenClosed = false; window.animationBehavior = .none
                            window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua); host.appearance = window.appearance
                            window.contentView = host; host.frame = NSRect(x: 0, y: 0, width: width, height: 66)
                            defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close(); XCTAssertFalse(window.isVisible) }
                            var measured: [String: CGRect] = [:]
                            let priorProbe = SidebarFilterProbe.sink
                            SidebarFilterProbe.sink = { measured[$0] = $1 }
                            defer { SidebarFilterProbe.sink = priorProbe }
                            window.setIsVisible(true); window.makeFirstResponder(nil)
                            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
                            // Native ViewThatFits can publish geometry before its Text paints.
                            // Let this owned offscreen fixture commit its first display transaction.
                            RunLoop.current.run(until: Date().addingTimeInterval(0.1))
                            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
                            for key in ["segment.0", "segment.1", "segment.2", "count.1"] {
                                let frame = measured[key] ?? .zero
                                XCTAssertGreaterThan(frame.width, 0, "Missing actual control \(key) in \(name)")
                                XCTAssertGreaterThanOrEqual(frame.minX, 9.5, name)
                                XCTAssertLessThanOrEqual(frame.maxX, width - 9.5, name)
                            }
                            if counts.1 == 0 { XCTAssertEqual((measured["count.2"] ?? .zero).width, 0, "Zero badge hidden") }
                            else { XCTAssertGreaterThan((measured["count.2"] ?? .zero).width, 0, name) }
                            let rep = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(width) * 2, pixelsHigh: 132, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
                            rep.size = host.bounds.size; host.cacheDisplay(in: host.bounds, to: rep)
                            let png = try XCTUnwrap(rep.representation(using: .png, properties: [:]))
                            XCTAssertGreaterThan(png.count, 1500)
                            try png.write(to: output.appendingPathComponent(name))
                            renderedCount += 1
                            print("SIDEBAR_COUNT_RENDER \(name) bytes=\(png.count)")
                        }
                    }
                }
            }
        }
        XCTAssertEqual(renderedCount, ProcessInfo.processInfo.environment["COMMANDEM_SIDEBAR_COUNT_ONLY"] == nil ? 16 : 1,
                       "Unknown case or zero images must refuse capture qualification")
    }

}
