plugins {
    id("com.android.application")
}

android {
    namespace = "com.fridmak.maillens"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.fridmak.maillens"
        minSdk = 26
        targetSdk = 34
        versionCode = 1
        versionName = "1.0"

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
