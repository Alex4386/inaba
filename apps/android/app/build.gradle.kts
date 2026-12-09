plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.protobuf)
}

val yokeVersion = providers.gradleProperty("yoke.versionName").getOrElse("0.0.0-dev.1")

/**
 * A version's code, which must rise with every release, prereleases before their release:
 * ((major * 100 + minor) * 100 + patch) * 1000 + stage * 100 + n, the stage dev 0, alpha 1, beta 2, rc 3, the
 * release 9 (n 0). 0.0.1-alpha.37 is 1137, 0.0.1 1900, 0.0.2-alpha.1 2101. Minor, patch and n up to 99.
 */
fun versionCodeOf(version: String): Int {
    val m = Regex("""(\d+)\.(\d+)\.(\d+)(?:-(dev|alpha|beta|rc)\.(\d+))?""").matchEntire(version)
        ?: error("version $version is not major.minor.patch, with -alpha.N, -beta.N or -rc.N")
    val (major, minor, patch) = (1..3).map { m.groupValues[it].toInt() }
    val n = m.groupValues[5].toIntOrNull() ?: 0
    require(minor < 100 && patch < 100 && n < 100) { "version $version has a part past 99" }
    val stage = when (m.groupValues[4]) { "dev" -> 0; "alpha" -> 1; "beta" -> 2; "rc" -> 3; else -> 9 }
    return ((major * 100 + minor) * 100 + patch) * 1000 + stage * 100 + n
}
check(versionCodeOf("0.0.1-alpha.37") == 1137 && versionCodeOf("0.0.1") == 1900 && versionCodeOf("0.0.2-alpha.1") == 2101)

android {
    namespace = "me.alex4386.inaba.yoke"
    ndkVersion = "30.0.16248370"
    compileSdk {
        version = release(37) { minorApiLevel = 2 }
    }

    defaultConfig {
        applicationId = "me.alex4386.inaba.yoke"
        // 24, as far down as AndroidX goes.
        minSdk = 24
        targetSdk = 37
        // The release's tag, which the release workflow passes as yoke.versionName (0.0.1-alpha.37); 0.0.0-dev.1 here.
        versionName = yokeVersion
        versionCode = versionCodeOf(yokeVersion)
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

// libinaba's yoke subset (cmd/libinaba, its JNI in jni.go), built by Go for each ABI with the NDK's clang as libinaba.so:
// the business routines yoke shares with the host. Go comes from PATH, or the gradle property yoke.go.
val libinabaABIs = mapOf(
    // ABI to GOARCH and clang's target.
    "arm64-v8a" to ("arm64" to "aarch64-linux-android"),
    "armeabi-v7a" to ("arm" to "armv7a-linux-androideabi"),
    "x86_64" to ("amd64" to "x86_64-linux-android"),
    "x86" to ("386" to "i686-linux-android"),
)
val repository = rootDir.resolve("../..")
val libinabaDir = layout.buildDirectory.dir("libinaba")
val ndkHost = System.getProperty("os.name").lowercase().let {
    when {
        it.startsWith("mac") -> "darwin-x86_64"
        it.startsWith("windows") -> "windows-x86_64"
        else -> "linux-x86_64"
    }
}
val libinaba = libinabaABIs.map { (abi, target) ->
    tasks.register<Exec>("libinaba-$abi") {
        val (goarch, clang) = target
        val minSdk = android.defaultConfig.minSdk!!
        inputs.files(fileTree(repository) { include("cmd/**/*.go", "cmd/**/*.h", "internal/**/*.go", "gen/**/*.go", "pkg/**/*.go", "go.mod", "go.sum"); exclude("**/*_test.go") })
        inputs.property("minSdk", minSdk)
        val out = libinabaDir.map { it.file("$abi/libinaba.so") }
        outputs.file(out)
        workingDir = repository
        val cc = androidComponents.sdkComponents.ndkDirectory.map { it.file("toolchains/llvm/prebuilt/$ndkHost/bin/$clang$minSdk-clang").asFile.path }
        doFirst { environment("CC", cc.get()) }
        environment("CGO_ENABLED", "1")
        environment("GOOS", "android")
        environment("GOARCH", goarch)
        if (goarch == "arm") environment("GOARM", "7")
        // Reproducible, as F-Droid builds it again: no paths, no VCS stamp, no symbols; 16 KB pages, as Android 15 on asks.
        commandLine(
            providers.gradleProperty("yoke.go").getOrElse("go"), "build", "-tags", "yoke", "-trimpath", "-buildvcs=false",
            "-buildmode=c-shared", "-ldflags=-s -w -extldflags=-Wl,-z,max-page-size=16384",
            "-o", out.get().asFile.path, "./cmd/libinaba",
        )
    }
}
tasks.named("preBuild") { dependsOn(libinaba) }
android.sourceSets.getByName("main").jniLibs.directories.add(libinabaDir.get().asFile.path)

// The terminals' emulator, xterm.js (MIT), with the page that hosts it in a WebView (src/main/assets/terminal): the
// web UI's own copy (web/package.json), so both run one version, and nothing built by others is checked in.
val xtermDir = layout.buildDirectory.dir("xterm")
val xterm = tasks.register<Sync>("xterm") {
    val modules = repository.resolve("web/node_modules/@xterm")
    val files = listOf("xterm/lib/xterm.js", "xterm/css/xterm.css", "xterm/LICENSE", "addon-fit/lib/addon-fit.js", "addon-web-links/lib/addon-web-links.js").map(modules::resolve)
    doFirst { files.forEach { check(it.exists()) { "$it is missing: run pnpm install in web first" } } }
    from(files)
    into(xtermDir.map { it.dir("terminal/xterm") })
}
tasks.named("preBuild") { dependsOn(xterm) }
android.sourceSets.getByName("main").assets.directories.add(xtermDir.get().asFile.path)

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
    implementation(libs.webkit)
    implementation(libs.coroutines.android)
    implementation(libs.okhttp)
    implementation(libs.connect.okhttp)
    implementation(libs.connect.javalite)
    implementation(libs.protobuf.javalite)
    // Apache-2.0, drawn in Compose with no WebView: free, for F-Droid.
    implementation(libs.markdown.m3)
    // Apache-2.0. The ACP registry's agent icons are SVG, which Android decodes none of.
    implementation(libs.androidsvg)
    "playImplementation"(libs.firebase.messaging)
    testImplementation(libs.junit)
    androidTestImplementation(libs.test.runner)
    androidTestImplementation(libs.test.junit)
}
