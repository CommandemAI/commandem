#if DEBUG
import Foundation

extension YourDayHook {
    /// One line per flow lane that registers its own hook actions, so merges
    /// stay trivial. Add the lane's registration call here, for example
    /// `YourDayMenus.register()` (F1).
    static func registerLanes() {
        YourDayMenus.register() // F1 menus
        YourDayChatHook.register()
    }
}
#endif
