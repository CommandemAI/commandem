// Root build script: plugin version declarations only (every plugin is
// applied per-module, `apply false` here). Mirrors the project's Go-side
// "stdlib first, add a dep only when it earns its place" discipline -- the
// three plugins below are the minimum to build a Kotlin + Jetpack Compose
// Android app; no extra tooling plugins until a real need shows up.
plugins {
    alias(libs.plugins.android.application) apply false
    alias(libs.plugins.kotlin.android) apply false
    alias(libs.plugins.kotlin.compose) apply false
    alias(libs.plugins.kotlin.serialization) apply false
}
