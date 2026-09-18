import Foundation
import SwiftUI

/// Local document actions carry a row index, never an executable shell string.
enum HomeWidgetLink {
    static func url(_ widget: String, _ index: Int, _ action: String) -> URL {
        URL(string: "commandem-home://\(widget)/\(index)/\(action)")!
    }
    static func index(_ url: URL, widget: String, action: String, count: Int) -> Int? {
        let parts = url.pathComponents.filter { $0 != "/" }
        guard url.scheme == "commandem-home", url.host == widget, parts.count == 2,
              parts[1] == action, let index = Int(parts[0]), (0..<count).contains(index) else { return nil }
        return index
    }
    static func append(_ label: String, url: URL, to document: inout AttributedString) {
        var link = AttributedString(label)
        link.link = url
        document.append(link)
    }
}
