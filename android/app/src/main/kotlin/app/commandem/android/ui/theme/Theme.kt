package app.commandem.android.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

// TODO(Mission 817): checked for contract/gen/DesignTokens.kt at P1 time
// (2026-10-14) and it does not exist on main yet -- the multi-target design
// token lane hasn't landed. Once it does, replace this hand-picked palette
// with the generated Kotlin tokens (the same swap StatusPalette.kt below
// already documents) instead of hand-copying hex values a second time.
//
// A small, deliberately brand-stable palette (no dynamic/wallpaper-derived
// color) -- Mission 817's generated design tokens are the real source of
// truth later; this is a placeholder that still gives P0 a real dark AND
// light scheme rather than relying on Material defaults alone.
private val LightColors = lightColorScheme(
    primary = Color(0xFF00677C),
    onPrimary = Color(0xFFFFFFFF),
    secondary = Color(0xFF4A6267),
    background = Color(0xFFF7FAFB),
    surface = Color(0xFFFFFFFF),
    onBackground = Color(0xFF1A1C1D),
    onSurface = Color(0xFF1A1C1D),
)

private val DarkColors = darkColorScheme(
    primary = Color(0xFF5DD5EF),
    onPrimary = Color(0xFF00363F),
    secondary = Color(0xFFB1CBD0),
    background = Color(0xFF101415),
    surface = Color(0xFF181C1D),
    onBackground = Color(0xFFE1E3E3),
    onSurface = Color(0xFFE1E3E3),
)

/**
 * App-wide Material3 theme. Honors the system dark/light setting by
 * default ([isSystemInDarkTheme]) -- this is the "dark and light themes"
 * requirement for the P0 status screen; there is no in-app override yet
 * (the iOS/Mac apps' explicit appearance picker is a later Mission).
 */
@Composable
fun CommandemTheme(
    darkTheme: Boolean = isSystemInDarkTheme(),
    content: @Composable () -> Unit,
) {
    val colorScheme = if (darkTheme) DarkColors else LightColors
    MaterialTheme(colorScheme = colorScheme, content = content)
}
