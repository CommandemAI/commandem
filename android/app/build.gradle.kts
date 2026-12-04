import java.util.Properties

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
}

// Release signing. The upload key is held by the owner and is never in this
// repository. Its location and passwords come from the environment or from
// the gitignored android/keystore.properties (storeFile, storePassword,
// keyAlias, keyPassword). With neither present the release build stays
// unsigned, and `make android-release` refuses to run (scripts/
// android-release.sh), so an unsigned or debug-signed bundle never ships.
val keystoreProperties = Properties().apply {
    val file = rootProject.file("keystore.properties")
    if (file.isFile) file.inputStream().use { load(it) }
}

fun signingValue(environmentName: String, propertyName: String): String? =
    System.getenv(environmentName)?.takeIf { it.isNotBlank() }
        ?: keystoreProperties.getProperty(propertyName)?.trim()?.takeIf { it.isNotBlank() }

val uploadStoreFile = signingValue("COMMANDEM_ANDROID_KEYSTORE", "storeFile")
val uploadStorePassword = signingValue("COMMANDEM_ANDROID_KEYSTORE_PASSWORD", "storePassword")
val uploadKeyAlias = signingValue("COMMANDEM_ANDROID_KEY_ALIAS", "keyAlias")
val uploadKeyPassword = signingValue("COMMANDEM_ANDROID_KEY_PASSWORD", "keyPassword")
val hasUploadKey = listOf(uploadStoreFile, uploadStorePassword, uploadKeyAlias, uploadKeyPassword).all { it != null }

android {
    namespace = "app.commandem.android"
    compileSdk = 36

    // Phase 2 (Mission m-de50a0d6): compile the generated API-contract
    // Kotlin types (`make generate-contract-kotlin`, docs/design-api-
    // contract.md section 5) straight out of the repo-root contract/gen/
    // kotlin/ tree instead of copying files into this module. One source
    // of truth, regenerate-in-place: `go generate ./internal/contract/...`
    // then `make generate-contract-kotlin` after any wire-shape change,
    // same as `android-test`'s own generate-contract-kotlin prerequisite.
    // The directory is gitignored (contract/gen/) and ABSENT on a fresh
    // checkout until generated once -- this fails the Kotlin compile with
    // "unresolved reference" under app.commandem.android.contract.*
    // rather than silently building against stale or missing types.
    sourceSets {
        getByName("main") {
            kotlin.directories += "../../contract/gen/kotlin"
        }
        // FakeHttpServer is shared by the JVM unit tests and the on-device
        // transport test, so both exercise the real HTTP client against the
        // same loopback server.
        getByName("test") {
            kotlin.directories += "src/sharedTest/kotlin"
        }
        getByName("androidTest") {
            kotlin.directories += "src/sharedTest/kotlin"
        }
    }

    defaultConfig {
        // The package registered in Play Console (owner, 2026-11-24). The
        // Kotlin namespace above is separate and stays as it is.
        applicationId = "ai.commandem"
        // minSdk 26: the same floor the Go core's Kotlin-adjacent contract
        // relies on elsewhere in this project -- java.time is available
        // natively from API 26, so the client needs no core-library
        // desugaring to parse the Go core's RFC3339 timestamps.
        minSdk = 26
        targetSdk = 36
        versionCode = 5
        versionName = "1.0.0-beta.1"

        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
    }

    signingConfigs {
        if (hasUploadKey) {
            create("upload") {
                storeFile = rootProject.file(uploadStoreFile!!)
                storePassword = uploadStorePassword
                keyAlias = uploadKeyAlias
                keyPassword = uploadKeyPassword
            }
        }
    }

    buildTypes {
        release {
            signingConfig = if (hasUploadKey) signingConfigs.getByName("upload") else null
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro",
            )
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    buildFeatures {
        compose = true
    }

    packaging {
        resources {
            excludes += "/META-INF/{AL2.0,LGPL2.1}"
        }
    }

    testOptions {
        unitTests {
            isIncludeAndroidResources = true
        }
    }
}

dependencies {
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.lifecycle.runtime.ktx)
    implementation(libs.androidx.activity.compose)
    implementation(platform(libs.androidx.compose.bom))
    implementation(libs.androidx.ui)
    implementation(libs.androidx.ui.graphics)
    implementation(libs.androidx.ui.tooling.preview)
    implementation(libs.androidx.material3)
    implementation(libs.androidx.material.icons.core)
    // JSON decoding for the /api/status contract (StatusDecoder). Not
    // stdlib, but the closest Kotlin equivalent to Go's encoding/json: a
    // pure-JVM decoder (no Android-stub issues in local unit tests, unlike
    // org.json), officially maintained by JetBrains, and the one that
    // naturally expresses "tolerate unknown fields / missing optionals"
    // (ignoreUnknownKeys, default field values) without hand-rolling a
    // parser. Deliberate choice, recorded like a Go dependency addition.
    implementation(libs.kotlinx.serialization.json)
    // Dispatchers.IO for CommandemApi's suspend HTTP calls (data/
    // CommandemApi.kt) -- explicit per the version-catalog note, not an
    // implicit transitive borrow.
    implementation(libs.kotlinx.coroutines.core)
    // Multi-screen back stack (Setup/Status/Inbox/Queue/ProjectDetail).
    implementation(libs.androidx.navigation.compose)
    // Foldable/adaptive layout (owner, 2026-10-21). See the version-
    // catalog comment for why each of these five was chosen.
    implementation(libs.androidx.window)
    implementation(libs.androidx.material3.windowsizeclass)
    implementation(libs.androidx.material3.adaptive)
    implementation(libs.androidx.material3.adaptive.layout)
    implementation(libs.androidx.material3.adaptive.navigation)
    implementation(libs.androidx.material3.adaptive.navigation.suite)

    // BiometricPrompt + screen-lock fallback for the optional owner check
    // (data/AndroidOwnerCheck.kt). See the version-catalog note.
    implementation(libs.androidx.biometric)

    // Scan QR on the setup screen (data/PairingScanner.kt). Google's code
    // scanner module has no CAMERA permission and no camera code of our own.
    implementation(libs.play.services.code.scanner)

    testImplementation(libs.junit)
    testImplementation(libs.kotlinx.coroutines.core)
    // JVM Compose render tests (BridgeRenderTest): no emulator, no window.
    testImplementation(libs.robolectric)
    testImplementation(platform(libs.androidx.compose.bom))
    testImplementation(libs.androidx.ui.test.junit4)

    androidTestImplementation(libs.androidx.junit)
    androidTestImplementation(libs.androidx.espresso.core)
    androidTestImplementation(platform(libs.androidx.compose.bom))
    androidTestImplementation(libs.androidx.ui.test.junit4)
    androidTestImplementation(libs.androidx.window)

    debugImplementation(libs.androidx.ui.tooling)
    debugImplementation(libs.androidx.ui.test.manifest)
}

// The unit tests read these shared contract fixtures from disk. Declare them as
// task inputs so a changed contract re-runs the tests instead of Gradle reusing
// a cached pass (found when a mutated agent_display.json label did not fail the
// Android drift test: BUILD SUCCESSFUL in 932ms, test up to date).
tasks.withType<Test>().configureEach {
    inputs.files(file("../../contract/agent_display.json"), file("../../contract/vocab.json"))
        .withPropertyName("contractFixtures")
}
