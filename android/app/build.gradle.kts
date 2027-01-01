import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
    id("org.jetbrains.kotlin.plugin.serialization")
}

android {
    namespace = "com.anyremote.app"
    compileSdk = 36

    defaultConfig {
        applicationId = "com.snowremote.app"
        minSdk = 26
        targetSdk = 36
        // scripts/build-android.sh release sets these from the version in mygo.json.
        versionCode = providers.gradleProperty("anyremote.versionCode").orNull?.toInt() ?: 1000001
        versionName = providers.gradleProperty("anyremote.versionName").orNull ?: "1.0.1"
    }

    // The release key lives outside the repo, either via CI env vars (ANDROID_KEYSTORE_PATH,
    // ANDROID_KEY_ALIAS, ANDROID_KEYSTORE_PASSWORD) or locally in ~/Library/Application Support/AnyRemote-signing
    // (signing.properties names the keystore; its password is in the login keychain under
    // passwordKeychain). Without either, release builds fall back to the debug key; the releases that
    // scripts/build-android.sh release makes refuse that (it checks the APK's signer).
    val envKeystore = System.getenv("ANDROID_KEYSTORE_PATH")
    val envAlias = System.getenv("ANDROID_KEY_ALIAS")
    val envStorePass = System.getenv("ANDROID_KEYSTORE_PASSWORD")
    val envKeyPass = System.getenv("ANDROID_KEY_PASSWORD")?.takeIf { it.isNotEmpty() } ?: envStorePass
    val primarySigningDir = File(System.getProperty("user.home"), "Library/Application Support/SnowRemote-signing")
    val signingDir = if (File(primarySigningDir, "signing.properties").isFile) {
        primarySigningDir
    } else {
        File(System.getProperty("user.home"), "Library/Application Support/AnyRemote-signing")
    }
    val signingProps = File(signingDir, "signing.properties")
    if (!envKeystore.isNullOrBlank() && !envAlias.isNullOrBlank() && !envStorePass.isNullOrBlank()) {
        signingConfigs.create("release") {
            storeFile = File(envKeystore)
            storePassword = envStorePass
            keyAlias = envAlias
            keyPassword = envKeyPass
        }
    } else if (signingProps.isFile) {
        val p = Properties().apply { signingProps.inputStream().use { load(it) } }
        val pass = ProcessBuilder("security", "find-generic-password", "-s", p.getProperty("passwordKeychain"), "-w")
            .start().inputStream.bufferedReader().readText().trim()
        signingConfigs.create("release") {
            storeFile = File(p.getProperty("storeFile"))
            storePassword = pass
            keyAlias = p.getProperty("keyAlias")
            keyPassword = pass
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro",
            )
            // Real Android phones/tablets run arm64-v8a; x86_64 stays in debug builds for PC emulators.
            ndk {
                abiFilters += "arm64-v8a"
            }
            signingConfig = signingConfigs.findByName("release") ?: signingConfigs.getByName("debug")
        }
    }
    packaging {
        jniLibs {
            // Compress libgojni.so inside the APK (~28.5 MB -> ~10.5 MB) and extract at install time.
            useLegacyPackaging = true
        }
        resources {
            excludes += "/META-INF/{AL2.0,LGPL2.1}"
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    buildFeatures { compose = true }
}

kotlin { jvmToolchain(17) }

dependencies {
    // The Go core (mobilecore), built with gomobile by scripts/build-android.sh.
    implementation(files("libs/mobilecore.aar"))

    val bom = platform("androidx.compose:compose-bom:2025.06.00")
    implementation(bom)
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.material:material-icons-extended")
    implementation("androidx.activity:activity-compose:1.10.1")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.9.1")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.9.1")
    implementation("org.jetbrains.kotlinx:kotlinx-serialization-json:1.9.0")
    // Sign in with GitHub (its page in a Custom Tab) and with Google (Credential Manager).
    implementation("androidx.browser:browser:1.8.0")
    implementation("androidx.credentials:credentials:1.5.0")
    implementation("androidx.credentials:credentials-play-services-auth:1.5.0")
    implementation("com.google.android.libraries.identity.googleid:googleid:1.1.1")
    debugImplementation("androidx.compose.ui:ui-tooling")
    testImplementation("junit:junit:4.13.2")
}
