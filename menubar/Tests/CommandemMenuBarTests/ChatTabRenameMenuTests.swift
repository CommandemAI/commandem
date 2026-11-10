import XCTest
@testable import CommandemMenuBar
final class ChatTabRenameMenuTests: XCTestCase {
 func testRenameIsExplicitAndCaptured() {
  var called=0
  let actions=ChatTabContextMenu.actions(moveLeft:nil,moveRight:nil,moveToOtherPane:nil,renameName:{called += 1})
  XCTAssertEqual(actions.count,1)
  XCTAssertEqual(actions.first?.title,"Rename @name…")
  XCTAssertEqual(called,0)
  actions.first?.perform();XCTAssertEqual(called,1)
  XCTAssertTrue(ChatTabContextMenu.actions(moveLeft:nil,moveRight:nil,moveToOtherPane:nil).isEmpty)
 }
}
