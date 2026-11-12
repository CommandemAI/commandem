import XCTest
import AppKit
@testable import CommandemMenuBar

final class MascotPersonaTests: XCTestCase {
    private func pixels(_ img: NSImage, px: Int) -> Data {
        let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: px, pixelsHigh: px,
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
            colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
        img.draw(in: NSRect(x: 0, y: 0, width: px, height: px))
        NSGraphicsContext.restoreGraphicsState()
        return Data(bytes: rep.bitmapData!, count: rep.bytesPerRow * px)
    }

    func testEveryRoleIsDistinct() {
        var seen: [Data: String] = [:]
        for r in MascotPersona.roleIDs + ["unknown"] {
            let d = pixels(MascotFace.personaImage(roleID: r, px: 32, dark: false), px: 64)
            XCTAssertNil(seen[d], "\(r) renders identically to \(seen[d] ?? "")")
            seen[d] = r
        }
        XCTAssertEqual(seen.count, 8)
    }

    func testUnknownFallsBackToPlainResting() {
        let a = pixels(MascotFace.personaImage(roleID: "nope", px: 32, dark: true), px: 64)
        let b = pixels(MascotFace.image(.resting, form: .icon, px: 32), px: 64)
        XCTAssertEqual(a, b)
    }

    func testCachingPerRolePxAndScheme() {
        let a = MascotFace.personaImage(roleID: "tester", px: 24, dark: false)
        XCTAssertTrue(a === MascotFace.personaImage(roleID: "tester", px: 24, dark: false))
        XCTAssertFalse(a === MascotFace.personaImage(roleID: "tester", px: 24, dark: true))
        XCTAssertFalse(a === MascotFace.personaImage(roleID: "tester", px: 32, dark: false))
    }

    func testExistingFacesUnchangedByPersonas() {
        let exprs: [MascotExpr] = [.resting, .commanding, .alert, .curious, .worried, .sleepy, .proud]
        let forms: [MascotForm] = [.icon, .tray, .trayBulb]
        func snap() -> [Data] {
            exprs.flatMap { e in forms.map { f in
                pixels(MascotFace.image(e, form: f, px: 48), px: 96) } }
        }
        let before = snap()
        for r in MascotPersona.roleIDs { _ = MascotFace.personaImage(roleID: r, px: 48, dark: true) }
        XCTAssertEqual(before, snap())
    }
}
