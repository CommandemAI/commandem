import Foundation

/// The environment handed to a terminal shell. A launchd-started app has no
/// LANG/LC_*, so a shell inherits the C locale: zsh prints multibyte prompt
/// glyphs as raw bytes and miscounts prompt width. Terminal.app sets LANG;
/// this does the same.
enum TerminalEnvironment {
    static let fallbackLocale = "en_US.UTF-8"

    static func build(base: [String: String], locale: Locale = .current,
                      localeExists: (String) -> Bool = { FileManager.default.fileExists(atPath: "/usr/share/locale/" + $0) }) -> [String: String] {
        var env = base
        env["TERM"] = "xterm-256color"
        env["COLORTERM"] = "truecolor"
        env["TERM_PROGRAM"] = "Commandem"
        let hasLocale = ["LC_ALL", "LC_CTYPE", "LANG"].contains { !(base[$0] ?? "").isEmpty }
        if !hasLocale { env["LANG"] = utf8Locale(for: locale, exists: localeExists) }
        return env
    }

    /// `<language>_<REGION>.UTF-8` for the user's locale when the system has
    /// it, else en_US.UTF-8.
    static func utf8Locale(for locale: Locale, exists: (String) -> Bool) -> String {
        guard let lang = locale.language.languageCode?.identifier,
              let region = locale.region?.identifier else { return fallbackLocale }
        let id = lang + "_" + region + ".UTF-8"
        return exists(id) ? id : fallbackLocale
    }
}
