// SPDX-License-Identifier: AGPL-3.0-only
plugins {
    alias(libs.plugins.android.application)
}

android {
    namespace = "com.bompotis.cloudcompanion"
    compileSdk {
        version = release(37)
    }

    defaultConfig {
        applicationId = "com.bompotis.cloudcompanion"
        minSdk = 31
        targetSdk = 37
        // Releases pass the version (-PappVersion=1.2.3): versionCode 10203, so every release upgrades.
        val v = (project.findProperty("appVersion") as String?) ?: "0.1.0"
        versionName = v
        versionCode = v.split(".").map { it.toInt() }.let { (a, b, c) -> a * 10000 + b * 100 + c }
    }

    buildTypes {
        release {
            optimization {
                enable = false
            }
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_11
        targetCompatibility = JavaVersion.VERSION_11
    }
    testOptions {
        unitTests.isReturnDefaultValues = true
    }
}

dependencies {
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.recyclerview)
    implementation(libs.kotlinx.coroutines.android)
    implementation(libs.okhttp)
    implementation(libs.etesian.ui.toolbar)
    implementation(libs.etesian.ui.controls)
    implementation(libs.etesian.ui.fastscroll)
    testImplementation(libs.junit)
    testImplementation(libs.okhttp.mockwebserver)
    testImplementation(libs.okhttp.tls)
    // The real org.json for unit tests: android.jar's is only stubs there.
    testImplementation(libs.json)
}
