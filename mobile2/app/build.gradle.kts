import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
    id("org.jetbrains.kotlin.plugin.serialization")
}

val keystoreProperties = Properties()
val keystoreFile = file(System.getenv("JEEX_KEY_PROPERTIES") ?: "/root/velin-release/key.properties")
if (keystoreFile.exists()) {
    keystoreFile.inputStream().use { keystoreProperties.load(it) }
}

// Android ships on its own `android-v*` release line, independent of server
// releases. CI passes the tag version through JEEX_VERSION_NAME; local builds
// fall back to the value below, so bump it before tagging.
val appVersionName = System.getenv("JEEX_VERSION_NAME")?.trim()?.takeIf { it.isNotEmpty() } ?: "0.4.21"
val appVersionCode = appVersionName.split(".").let { parts ->
    parts[0].toInt() * 10_000 + parts[1].toInt() * 100 + parts[2].toInt()
}
val tailscaleBridgeAar = layout.buildDirectory.file("generated/tsnetbridge/tsnetbridge.aar")
val buildTailscaleBridge by tasks.registering(Exec::class) {
    group = "build"
    description = "Build the embedded userspace Tailscale gomobile AAR"
    val bridgeDir = rootProject.projectDir.resolve("tailscalebridge")
    workingDir(bridgeDir)
    commandLine(
        "bash",
        bridgeDir.resolve("build-aar.sh").absolutePath,
        tailscaleBridgeAar.get().asFile.absolutePath,
    )
    inputs.files(fileTree(bridgeDir) {
        include("*.go", "go.mod", "go.sum", "build-aar.sh")
    })
    inputs.property(
        "gomobileTarget",
        "android/arm64",
    )
    inputs.property(
        "tailnetBuildTags",
        System.getenv("TSNET_BUILD_TAGS")?.takeIf { it.isNotBlank() } ?: "default",
    )
    outputs.file(tailscaleBridgeAar)
}

android {
    namespace = "app.jeex.terminal"
    compileSdk = 35
    ndkVersion = "27.0.12077973"

    defaultConfig {
        applicationId = "app.jeex.terminal"
        minSdk = 26
        targetSdk = 35
        versionCode = appVersionCode
        versionName = appVersionName
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        vectorDrawables { useSupportLibrary = true }
        ndk {
            // The embedded Tailscale runtime is large. Keep release builds to
            // the native ABI used by current ARM64 Android devices.
            abiFilters += listOf("arm64-v8a")
        }
    }

    signingConfigs {
        if (keystoreProperties.getProperty("storeFile") != null) {
            create("release") {
                storeFile = file(keystoreProperties.getProperty("storeFile"))
                storePassword = keystoreProperties.getProperty("storePassword")
                keyAlias = keystoreProperties.getProperty("keyAlias")
                keyPassword = keystoreProperties.getProperty("keyPassword")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            signingConfig = if (keystoreProperties.getProperty("storeFile") != null) {
                signingConfigs.getByName("release")
            } else {
                signingConfigs.getByName("debug")
            }
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    kotlinOptions {
        jvmTarget = "17"
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    packaging {
        resources.excludes += setOf("/META-INF/{AL2.0,LGPL2.1}")
        jniLibs {
            // Compress native libraries in the downloadable APK. Android will
            // extract them on install, trading installed storage for a smaller
            // GitHub download while retaining the ARM64-only runtime.
            useLegacyPackaging = true
        }
    }
}

tasks.named("preBuild").configure { dependsOn(buildTailscaleBridge) }

dependencies {
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.fragment:fragment-ktx:1.8.5")
    implementation("androidx.biometric:biometric:1.1.0")
    implementation("androidx.activity:activity-compose:1.9.3")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.8.7")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.8.7")
    implementation(platform("androidx.compose:compose-bom:2025.05.00"))
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.ui:ui-tooling-preview")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.material:material-icons-extended")
    implementation("androidx.navigation:navigation-compose:2.8.4")
    implementation("androidx.security:security-crypto:1.1.0-alpha06")
    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    implementation("com.journeyapps:zxing-android-embedded:4.3.0")
    implementation("org.jetbrains.kotlinx:kotlinx-serialization-json:1.7.3")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")
    implementation(files(tailscaleBridgeAar))
    implementation("io.github.Rosemoe.sora-editor:editor:0.23.6")
    implementation("io.github.Rosemoe.sora-editor:language-textmate:0.23.6")
    implementation("com.mikepenz:multiplatform-markdown-renderer:0.35.0")
    implementation("com.mikepenz:multiplatform-markdown-renderer-m3:0.35.0")
    implementation(project(":terminal-emulator"))
    implementation(project(":terminal-view"))
    debugImplementation("androidx.compose.ui:ui-tooling")
    debugImplementation("androidx.compose.ui:ui-test-manifest")
    androidTestImplementation(platform("androidx.compose:compose-bom:2025.05.00"))
    androidTestImplementation("androidx.compose.ui:ui-test-junit4")
    androidTestImplementation("androidx.test:runner:1.6.2")
    androidTestImplementation("androidx.test.ext:junit:1.2.1")
    androidTestImplementation("com.squareup.okhttp3:mockwebserver:4.12.0")
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.mockito:mockito-core:5.14.2")
}

