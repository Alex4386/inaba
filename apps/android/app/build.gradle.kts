plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.protobuf)
}

android {
    namespace = "me.alex4386.inaba.yoke"
    compileSdk {
        version = release(37) { minorApiLevel = 2 }
    }

    defaultConfig {
        applicationId = "me.alex4386.inaba.yoke"
        // 31 for X25519 in the Android Keystore, which keeps the notification key (play's relay mode).
        minSdk = 31
        targetSdk = 37
        versionCode = 1
        versionName = "0.0.1-alpha.1"
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
    }

    flavorDimensions += "push"
    productFlavors {
        // F-Droid: free dependencies only, so notifications come over the app's own connection to the server.
        create("fdroid") { dimension = "push" }
        // Also through FCM and the push relay, when the build is given its Firebase project.
        create("play") {
            dimension = "push"
            buildConfigField("String", "PUSH_RELAY", "\"${providers.gradleProperty("yoke.pushRelay").getOrElse("https://inaba-relay.alex4386.me")}\"")
            buildConfigField("String", "FIREBASE_PROJECT", "\"${providers.gradleProperty("yoke.firebase.project").getOrElse("")}\"")
            buildConfigField("String", "FIREBASE_APP", "\"${providers.gradleProperty("yoke.firebase.app").getOrElse("")}\"")
            buildConfigField("String", "FIREBASE_API_KEY", "\"${providers.gradleProperty("yoke.firebase.apiKey").getOrElse("")}\"")
            buildConfigField("String", "FIREBASE_SENDER", "\"${providers.gradleProperty("yoke.firebase.sender").getOrElse("")}\"")
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
        }
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    // F-Droid's builds are reproduced from source: no blob of Google's signing the dependencies.
    dependenciesInfo {
        includeInApk = false
        includeInBundle = false
    }
}

val connectGenerator: Configuration by configurations.creating { isTransitive = false }
dependencies { connectGenerator(libs.connect.generator) }

// The API from the repository's own protos (src/main/proto/inaba links to ../../proto), at build time, as F-Droid builds from source.
protobuf {
    protoc { artifact = libs.protobuf.compiler.get().toString() }
    plugins {
        // Published as one jar, no executable per platform: a path ending in .jar is run with java -jar.
        create("connect-kotlin") { path = connectGenerator.singleFile.path }
    }
    generateProtoTasks {
        all().forEach { task ->
            task.builtins { create("java") { option("lite") } }
            task.plugins {
                create("connect-kotlin") {
                    option("generateCallbackMethods=false")
                    option("generateCoroutineMethods=true")
                }
            }
        }
    }
}


dependencies {
    implementation(platform(libs.compose.bom))
    implementation(libs.compose.material3)
    implementation(libs.compose.material.icons)
    implementation(libs.compose.ui.tooling.preview)
    debugImplementation(libs.compose.ui.tooling)
    implementation(libs.activity.compose)
    implementation(libs.lifecycle.viewmodel.compose)
    implementation(libs.lifecycle.runtime.compose)
    implementation(libs.lifecycle.service)
    implementation(libs.navigation.compose)
    implementation(libs.core.ktx)
    implementation(libs.browser)
    implementation(libs.coroutines.android)
    implementation(libs.okhttp)
    implementation(libs.connect.okhttp)
    implementation(libs.connect.javalite)
    implementation(libs.protobuf.javalite)
    "playImplementation"(libs.firebase.messaging)
    testImplementation(libs.junit)
    androidTestImplementation(libs.test.runner)
    androidTestImplementation(libs.test.junit)
}
