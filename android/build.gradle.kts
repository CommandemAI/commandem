// Root build script: plugin version declarations only (every plugin is
// applied per-module, `apply false` here). Mirrors the project's Go-side
// "stdlib first, add a dep only when it earns its place" discipline -- the
// Android plugin provides Kotlin compilation. Compose and serialization add
// the two compiler plugins used by the app.
plugins {
    alias(libs.plugins.android.application) apply false
    alias(libs.plugins.kotlin.compose) apply false
    alias(libs.plugins.kotlin.serialization) apply false
}
