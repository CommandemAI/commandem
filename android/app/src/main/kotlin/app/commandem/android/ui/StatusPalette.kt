package app.commandem.android.ui

import androidx.compose.ui.graphics.Color

/**
 * The semantic status-color set for a project row: good/bad/warn/info,
 * mirroring the Mac menubar's `StatusPalette` (menubar AppTheme.swift) and
 * the iOS app's `StatusPalette` (ios/Sources/StatusPalette.swift). Both of
 * those document the SAME Okabe-Ito colour-blind-safe hues this file
 * copies (good #0072B2, bad #D55E00, warn #E69F00, info #56B4E9) so a
 * color-blind-safe user sees the same palette regardless of which client
 * they're on.
 *
 * Mission 817 ("one design-token source generated for Swift, CSS, Kotlin
 * and C#") will replace these hand-copied literals with generated tokens --
 * this file is deliberately the Kotlin twin of the iOS file's own "hand-
 * copied from the Mac app, Mission 817 will fix that" comment.
 *
 * The "standard" (non-CVD) hues below are Apple's documented iOS system
 * colors (systemGreen/systemRed/systemOrange/systemBlue), not a generic
 * Material swatch -- SwiftUI's `.green`/`.red`/`.orange`/`.blue` resolve to
 * exactly these on iOS, so picking the same hex keeps the two apps' default
 * (non-CVD) look consistent too, not just the CVD-safe fallback.
 */
object StatusPalette {
    val goodStandard = Color(0xFF34C759)
    val badStandard = Color(0xFFFF3B30)
    val warnStandard = Color(0xFFFF9500)
    val infoStandard = Color(0xFF007AFF)

    val goodCvd = Color(0xFF0072B2)
    val badCvd = Color(0xFFD55E00)
    val warnCvd = Color(0xFFE69F00)
    val infoCvd = Color(0xFF56B4E9)
}

/** The five status tones a project row (or any status-bearing UI) can take. */
enum class StatusTone { GOOD, BAD, WARN, INFO, NEUTRAL }

/**
 * Resolves a [StatusTone] to a concrete color. `neutral` is passed in
 * (rather than hardcoded) so NEUTRAL always matches the current theme's
 * secondary-text color instead of a fixed gray that could clash in dark
 * mode -- the same reasoning the iOS palette's `.neutral -> .secondary`
 * case documents.
 */
fun statusColor(tone: StatusTone, colorBlindSafe: Boolean, neutral: Color): Color = when (tone) {
    StatusTone.GOOD -> if (colorBlindSafe) StatusPalette.goodCvd else StatusPalette.goodStandard
    StatusTone.BAD -> if (colorBlindSafe) StatusPalette.badCvd else StatusPalette.badStandard
    StatusTone.WARN -> if (colorBlindSafe) StatusPalette.warnCvd else StatusPalette.warnStandard
    StatusTone.INFO -> if (colorBlindSafe) StatusPalette.infoCvd else StatusPalette.infoStandard
    StatusTone.NEUTRAL -> neutral
}
