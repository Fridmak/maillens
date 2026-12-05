plugins {
    id("com.android.application")
}

// The release workflow passes -PversionName=v1.2.3 and -PversionCode=<run>.
// Local builds keep 1.0/1.
val versionNameOverride = providers.gradleProperty("versionName").orNull
val versionCodeOverride = providers.gradleProperty("versionCode").orNull?.toIntOrNull()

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

    buildTypes {
        release {
            isMinifyEnabled = false
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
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
