// GENERATED FILE -- DO NOT EDIT.
// Source: contract/tokens.json
// Regenerate: go generate ./internal/designtokens/... (from the repo root)
// Drift gate: internal/designtokens's TestGeneratedArtifactsInSync

package ai.commandem.designtokens

import androidx.compose.ui.graphics.Color

object DesignTokens {
    object Status {
        object Standard {
            val goodLight = Color(0xFF34C759)
            val goodDark = Color(0xFF30D158)
            val badLight = Color(0xFFFF3B30)
            val badDark = Color(0xFFFF453A)
            val warnLight = Color(0xFFFF9500)
            val warnDark = Color(0xFFFF9F0A)
            val infoLight = Color(0xFF007AFF)
            val infoDark = Color(0xFF0A84FF)
        }
        object Stoplight {
            val good = Color(0xFF21BA45)
            val bad = Color(0xFFDB2828)
            val warn = Color(0xFFFBBD08)
            val info = Color(0xFF2185D0)
        }
        object ColorBlind {
            val good = Color(0xFF0072B2)
            val bad = Color(0xFFD55E00)
            val warn = Color(0xFFE69F00)
            val info = Color(0xFF56B4E9)
        }
    }

    object Bucket {
        const val attention = "warn"
        const val active = "info"
        const val idle = "neutral"
    }

    object Provider {
        val claudeLight = Color(0xFF9F5034)
        val claudeDark = Color(0xFFD89573)
        val codexLight = Color(0xFF10A37F)
        val codexDark = Color(0xFF10A37F)
        val geminiLight = Color(0xFF1BAF7A)
        val geminiDark = Color(0xFF199E70)
        val antigravityLight = Color(0xFF537FC4)
        val antigravityDark = Color(0xFF537FC4)
        val copilotLight = Color(0xFF8534F3)
        val copilotDark = Color(0xFF8534F3)
        val otherLight = Color(0xFFA6A49E)
        val otherDark = Color(0xFF6B6963)
    }

    object ProviderGradient {
        object Gemini {
            val stopHexes = listOf("4285F4", "EA4335", "FBBC04", "34A853")
        }
    }

    object Neutral {
        val light = Color(0xFF8E8E93)
        val dark = Color(0xFF8E8E93)
    }

    object Accent {
        val blue = Color(0xFF0A84FF)
        val indigo = Color(0xFF5E5CE6)
        val purple = Color(0xFFBF5AF2)
        val pink = Color(0xFFFF375F)
        val red = Color(0xFFFF453A)
        val orange = Color(0xFFFF9F0A)
        val yellow = Color(0xFFFFD60A)
        val green = Color(0xFF30D158)
        val teal = Color(0xFF40C8E0)
        val graphite = Color(0xFF98989D)
        val cbBlue = Color(0xFF0072B2)
        val cbSky = Color(0xFF56B4E9)
        val cbGreen = Color(0xFF009E73)
        val cbVermilion = Color(0xFFD55E00)
        val cbPurple = Color(0xFFCC79A7)
    }

    object Text {
        val primaryLight = Color(0xFF000000)
        val primaryDark = Color(0xFFFFFFFF)
        val secondaryLight = Color(0x99000000)
        val secondaryDark = Color(0x99FFFFFF)
        val tertiaryLight = Color(0x4D000000)
        val tertiaryDark = Color(0x4DFFFFFF)
        val disabledLight = Color(0x2E000000)
        val disabledDark = Color(0x2EFFFFFF)
    }
}
