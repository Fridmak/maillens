plugins {
    id("com.android.application")
}

// The release workflow passes -PversionName=v1.2.3 and -PversionCode=<run>.
// Local builds keep 1.0/1.
val versionNameOverride = providers.gradleProperty("versionName").orNull
val versionCodeOverride = providers.gradleProperty("versionCode").orNull?.toIntOrNull()

// Tag builds decode the permanent release keystore from GitHub Secrets and
// pass its path and credentials through the environment. Branch builds stay
// debug-signed and do not need these values.
val releaseKeystorePath = System.getenv("ANDROID_KEYSTORE_PATH")
val releaseKeystorePassword = System.getenv("ANDROID_KEYSTORE_PASSWORD")
val releaseKeyAlias = System.getenv("ANDROID_KEY_ALIAS")
val releaseKeyPassword = System.getenv("ANDROID_KEY_PASSWORD")
val hasReleaseSigning = listOf(
    releaseKeystorePath,
    releaseKeystorePassword,
    releaseKeyAlias,
    releaseKeyPassword,
).all { !it.isNullOrBlank() }

if (System.getenv("MAILLENS_REQUIRE_RELEASE_SIGNING") == "true" && !hasReleaseSigning) {
    throw IllegalStateException(
        "Release signing is required: set ANDROID_KEYSTORE_PATH, " +
            "ANDROID_KEYSTORE_PASSWORD, ANDROID_KEY_ALIAS and ANDROID_KEY_PASSWORD",
    )
}

android {
    namespace = "com.fridmak.maillens"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.fridmak.maillens"
        minSdk = 26
        targetSdk = 34
        versionCode = versionCodeOverride ?: 1
        versionName = (versionNameOverride ?: "1.0").removePrefix("v")

        ndk {
            abiFilters += "arm64-v8a"
        }
    }

    signingConfigs {
        if (hasReleaseSigning) {
            create("release") {
                storeFile = file(releaseKeystorePath!!)
                storePassword = releaseKeystorePassword!!
                this.keyAlias = releaseKeyAlias!!
                this.keyPassword = releaseKeyPassword!!
            }
        }
    }

    buildFeatures {
        buildConfig = true
    }

    buildTypes {
        getByName("release") {
            isMinifyEnabled = false
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            if (hasReleaseSigning) {
                signingConfig = signingConfigs.getByName("release")
            }
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    packaging {
        jniLibs {
            // Compress the Go runtime so the APK fits the 25 MB mail limit.
            // Android extracts the library into the app directory at install.
            useLegacyPackaging = true
        }
    }
}

dependencies {
    implementation(files("libs/maillens.aar"))
}
