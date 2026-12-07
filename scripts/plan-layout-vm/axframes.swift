// axframes <pid> dump | focus | click X Y
// dump: window frame plus every AX element: depth role id title/desc frame. focus: the app's focused element.
import ApplicationServices
import CoreGraphics
import Foundation
func attr(_ el: AXUIElement, _ n: String) -> CFTypeRef? { var v: CFTypeRef?; return AXUIElementCopyAttributeValue(el, n as CFString, &v) == .success ? v : nil }
func str(_ el: AXUIElement, _ n: String) -> String { (attr(el, n) as? String) ?? "" }
func frame(_ el: AXUIElement) -> String {
    guard let p = attr(el, kAXPositionAttribute), let s = attr(el, kAXSizeAttribute) else { return "-" }
    var pt = CGPoint.zero, sz = CGSize.zero
    AXValueGetValue(p as! AXValue, .cgPoint, &pt); AXValueGetValue(s as! AXValue, .cgSize, &sz)
    return "\(Int(pt.x)),\(Int(pt.y)),\(Int(sz.width)),\(Int(sz.height))"
}
func line(_ el: AXUIElement, _ d: Int) -> String {
    let t = str(el, kAXTitleAttribute), ds = str(el, kAXDescriptionAttribute), v = (attr(el, kAXValueAttribute) as? String) ?? ""
    let foc = (attr(el, kAXFocusedAttribute) as? Bool) == true ? " FOCUSED" : ""
    return "\(String(repeating: " ", count: d))[\(str(el, kAXRoleAttribute))] id=\(str(el, "AXIdentifier")) title=\(t.prefix(40)) desc=\(ds.prefix(40)) val=\(v.prefix(40)) frame=\(frame(el))\(foc)"
}
let args = CommandLine.arguments
let pid = Int32(args[1])!
let app = AXUIElementCreateApplication(pid)
switch args[2] {
case "dump":
    let deadline = Date().addingTimeInterval(20)
    func walk(_ el: AXUIElement, _ d: Int) {
        if Date() > deadline || d > 30 { return }
        print(line(el, d))
        for c in (attr(el, kAXChildrenAttribute) as? [AXUIElement]) ?? [] { walk(c, d + 1) }
    }
    for w in (attr(app, kAXWindowsAttribute) as? [AXUIElement]) ?? [] { print("WINDOW \(frame(w))"); walk(w, 0) }
case "focus":
    if let f = attr(app, kAXFocusedUIElementAttribute) { print("FOCUS " + line(f as! AXUIElement, 0)) } else { print("FOCUS none") }
    if let w = attr(app, kAXFocusedWindowAttribute) { print("FOCUSEDWINDOW \(frame(w as! AXUIElement))") }
case "click":
    let x = Double(args[3])!, y = Double(args[4])!
    for t in [CGEventType.mouseMoved, .leftMouseDown, .leftMouseUp] {
        let e = CGEvent(mouseEventSource: nil, mouseType: t, mouseCursorPosition: CGPoint(x: x, y: y), mouseButton: .left)
        e?.post(tap: .cghidEventTap); usleep(120_000)
    }
case "front":
    AXUIElementSetAttributeValue(app, kAXFrontmostAttribute as CFString, kCFBooleanTrue)
    usleep(500_000)
default: break
}
