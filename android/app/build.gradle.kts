import com.android.build.api.variant.FilterConfiguration
import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
}

val isBundleTask = gradle.startParameter.taskNames.any {
    it.contains("bundle", ignoreCase = true)
}

val resolvedVersionName = (project.findProperty("ftoVersionName") as String?)
    ?.trim()
    ?.removePrefix("v")
    ?.takeIf { it.isNotEmpty() }
    ?: rootProject.file("../VERSION").takeIf { it.exists() }?.readText()?.trim()?.removePrefix("v")
    ?: "2.2.0"

val resolvedVersionCode = (project.findProperty("ftoVersionCode") as String?)
    ?.toIntOrNull()
    ?: run {
        val parts = resolvedVersionName.substringBefore("-").split(".").mapNotNull { it.toIntOrNull() }
        when {
            parts.size >= 3 -> parts[0] * 10000 + parts[1] * 100 + parts[2]
            parts.size == 2 -> parts[0] * 10000 + parts[1] * 100
            else -> 1
        }
    }

val abiVersionOffsets = mapOf(
    "armeabi-v7a" to 1,
    "arm64-v8a" to 2,
    "x86_64" to 3,
)

val localKeystoreProps = Properties().apply {
    val f = rootProject.file("keystore.properties")
    if (f.exists()) f.inputStream().use { load(it) }
}
fun signingValue(key: String): String? =
    System.getenv(key)
        ?: (project.findProperty(key) as String?)
        ?: localKeystoreProps.getProperty(key)

val releaseKeystorePath = signingValue("ANDROID_KEYSTORE_PATH")
val releaseKeystorePassword = signingValue("ANDROID_KEYSTORE_PASSWORD")
val releaseKeyAlias = signingValue("ANDROID_KEY_ALIAS")
val releaseKeyPassword = signingValue("ANDROID_KEY_PASSWORD")
val hasReleaseKeystore = !releaseKeystorePath.isNullOrBlank() &&
    !releaseKeystorePassword.isNullOrBlank() &&
    !releaseKeyAlias.isNullOrBlank() &&
    !releaseKeyPassword.isNullOrBlank() &&
    file(releaseKeystorePath).exists()

android {
    namespace = "dev.pxr0.fto"
    compileSdk = 36

    val configuredNdkVersion = System.getenv("ANDROID_NDK_HOME")
        ?.trim()
        ?.takeIf { it.isNotEmpty() }
        ?.let { file(it).name }
        ?.takeIf { Regex("""^\d+\.\d+\.\d+.*""").matches(it) }
    if (configuredNdkVersion != null) {
        ndkVersion = configuredNdkVersion
    }

    defaultConfig {
        applicationId = "dev.pxr0.fto"
        minSdk = 26
        targetSdk = 36
        versionCode = resolvedVersionCode * 10 + (if (isBundleTask) 4 else 0)
        versionName = resolvedVersionName
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        if (isBundleTask) {
            ndk {
                abiFilters += listOf("arm64-v8a", "armeabi-v7a", "x86_64")
            }
        }
    }

    flavorDimensions += "distribution"
    productFlavors {
        create("foss") {
            dimension = "distribution"
            buildConfigField("boolean", "ENABLE_FCM", "false")
            buildConfigField("boolean", "ENABLE_SELF_UPDATE", "true")
        }
        create("gms") {
            dimension = "distribution"
            buildConfigField("boolean", "ENABLE_FCM", "true")
            buildConfigField("boolean", "ENABLE_SELF_UPDATE", "false")
        }
    }

    splits {
        abi {
            isEnable = !isBundleTask
            if (!isBundleTask) {
                reset()
                include("arm64-v8a", "armeabi-v7a", "x86_64")
                isUniversalApk = true
            }
        }
    }

    signingConfigs {
        if (hasReleaseKeystore) {
            create("release") {
                storeFile = file(releaseKeystorePath!!)
                storePassword = releaseKeystorePassword
                keyAlias = releaseKeyAlias
                keyPassword = releaseKeyPassword
            }
        }
    }

    buildTypes {
        debug {
            applicationIdSuffix = ".debug"
            versionNameSuffix = "-dev"
        }
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            ndk {
                debugSymbolLevel = "FULL"
            }
            signingConfig = if (hasReleaseKeystore) {
                signingConfigs.getByName("release")
            } else {
                signingConfigs.getByName("debug")
            }
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro"
            )
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
        isCoreLibraryDesugaringEnabled = true
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    packaging {
        jniLibs {
            useLegacyPackaging = !isBundleTask
        }
        resources {
            excludes += "/META-INF/{AL2.0,LGPL2.1}"
            excludes += "/META-INF/*.kotlin_module"
            excludes += "/META-INF/androidx/**"
            excludes += "/kotlin/**"
        }
    }
}

androidComponents {
    onVariants { variant ->
        if (!isBundleTask) {
            variant.outputs.forEach { output ->
                val abiName = output.filters.find { it.filterType == FilterConfiguration.FilterType.ABI }?.identifier
                val abiOffset = abiVersionOffsets[abiName] ?: 0
                output.versionCode.set(resolvedVersionCode * 10 + abiOffset)
            }
        }
    }
}

tasks.configureEach {
    if (name.startsWith("bundle") && name.endsWith("Release")) {
        doFirst {
            require(hasReleaseKeystore) {
                "Release keystore is required for $name. Configure ANDROID_KEYSTORE_PATH, ANDROID_KEYSTORE_PASSWORD, ANDROID_KEY_ALIAS, and ANDROID_KEY_PASSWORD (or android/keystore.properties)."
            }
        }
    }
}

dependencies {
    implementation(files("libs/ftocore.aar"))
    implementation(platform("androidx.compose:compose-bom:2025.05.00"))
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.ui:ui-graphics")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.core:core-ktx:1.16.0")
    implementation("androidx.activity:activity-compose:1.10.1")
    implementation("androidx.lifecycle:lifecycle-runtime-ktx:2.9.0")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.9.0")
    implementation("androidx.documentfile:documentfile:1.0.1")
    implementation("androidx.work:work-runtime-ktx:2.10.1")
    implementation("org.unifiedpush.android:connector:3.3.6")
    "gmsImplementation"(platform("com.google.firebase:firebase-bom:33.13.0"))
    "gmsImplementation"("com.google.firebase:firebase-messaging")
    "gmsImplementation"("com.google.android.gms:play-services-base:18.7.0")
    coreLibraryDesugaring("com.android.tools:desugar_jdk_libs:2.1.5")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.10.2")
    implementation("androidx.camera:camera-core:1.4.2")
    implementation("androidx.camera:camera-camera2:1.4.2")
    implementation("androidx.camera:camera-lifecycle:1.4.2")
    implementation("androidx.camera:camera-view:1.4.2")
    implementation("com.google.zxing:core:3.5.3")

    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20250517")
    testImplementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.10.2")
}

val gmsDebugGoogleServicesCandidates = listOf(
    "src/gms/debug/google-services.json",
    "src/debug/gms/google-services.json",
    "src/gms/google-services.json",
    "src/debug/google-services.json",
    "src/gmsDebug/google-services.json",
    "google-services.json",
)
val gmsReleaseGoogleServicesCandidates = listOf(
    "src/gms/release/google-services.json",
    "src/release/gms/google-services.json",
    "src/gms/google-services.json",
    "src/release/google-services.json",
    "src/gmsRelease/google-services.json",
    "google-services.json",
)
val hasGmsDebugGoogleServices = gmsDebugGoogleServicesCandidates.any { file(it).exists() }
val hasGmsReleaseGoogleServices = gmsReleaseGoogleServicesCandidates.any { file(it).exists() }

if (hasGmsDebugGoogleServices || hasGmsReleaseGoogleServices) {
    apply(plugin = "com.google.gms.google-services")
    tasks.configureEach {
        if (name.startsWith("process") && name.endsWith("GoogleServices")) {
            enabled = when (name) {
                "processGmsDebugGoogleServices" -> hasGmsDebugGoogleServices
                "processGmsReleaseGoogleServices" -> hasGmsReleaseGoogleServices
                else -> false
            }
        }
    }
}
