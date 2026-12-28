plugins {
    id("com.android.application")
    id("kotlin-android")
    // The Flutter Gradle Plugin must be applied after the Android and Kotlin Gradle plugins.
    id("dev.flutter.flutter-gradle-plugin")
}

val hostLab = providers.environmentVariable("MINEDECK_HOST_LAB").orNull == "true"
val platforms = providers.gradleProperty("target-platform").orNull?.split(",")
val withHost = hostLab || (providers.environmentVariable("MINEDECK_MANAGER_ONLY").orNull != "true" &&
    (platforms == null || "android-arm64" in platforms))
val runtime = rootProject.file("../.dart_tool/host-lab")

android {
    namespace = "cn.minedeck.mobile"
    compileSdk = flutter.compileSdkVersion
    ndkVersion = flutter.ndkVersion

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    defaultConfig {
        applicationId = "cn.minedeck.mobile"
        manifestPlaceholders["mineDeckLabel"] = if (hostLab) "MineDeck 开服实验" else "MineDeck"
        minSdk = flutter.minSdkVersion
        targetSdk = flutter.targetSdkVersion
        versionCode = flutter.versionCode
        versionName = flutter.versionName
    }

    if (withHost) {
        sourceSets.getByName("main") {
            jniLibs.srcDir(runtime.resolve("jni"))
            assets.srcDir(runtime.resolve("assets"))
        }
        // Android 包管理器负责安装可执行的启动程序。
        packaging.jniLibs.useLegacyPackaging = true
        packaging.jniLibs.keepDebugSymbols.add("**/libmdjava.so")
    }
    if (!withHost || hostLab) {
        val overlay = if (hostLab) "hostLab" else "manager"
        for (variant in listOf("release", "debug", "profile")) {
            sourceSets.maybeCreate(variant).manifest.srcFile("src/${overlay}/AndroidManifest.xml")
        }
    }
    // 仅显式请求的本地预览包使用调试签名和独立应用标识。
    if (hostLab) {
        defaultConfig.ndk.abiFilters.clear()
        defaultConfig.ndk.abiFilters.add("arm64-v8a")
        for (variant in listOf("release", "debug")) {
            buildTypes.named(variant) {
                applicationIdSuffix = ".hostlab"
                versionNameSuffix = "-hostlab"
                signingConfig = signingConfigs.getByName("debug")
            }
        }
    } else if (providers.environmentVariable("MINEDECK_PREVIEW").orNull == "true") {
        buildTypes.named("release") {
            applicationIdSuffix = ".preview"
            versionNameSuffix = "-preview"
            signingConfig = signingConfigs.getByName("debug")
        }
    }
}

if (withHost) {
    if (platforms == listOf("android-arm64") || hostLab) {
        android.packaging.jniLibs.excludes.addAll(listOf("**/armeabi-v7a/*.so", "**/x86/*.so", "**/x86_64/*.so"))
    }
    val script = rootProject.file("../tool/prepare_host_lab.py")
    val prepareHost by tasks.registering(Exec::class) {
        inputs.files(script, script.resolveSibling("HostProbe.java"))
        inputs.dir(script.resolveSibling("openjdk"))
        inputs.property("ndkVersion", android.ndkVersion)
        outputs.dirs(runtime.resolve("jni"), runtime.resolve("assets"))
        val python = providers.environmentVariable("PYTHON").getOrElse(
            if (System.getProperty("os.name").startsWith("Windows")) "python" else "python3")
        commandLine(python, script, "--ndk", android.sdkDirectory.resolve("ndk/${android.ndkVersion}"))
    }
    tasks.named("preBuild").configure { dependsOn(prepareHost) }
}

kotlin {
    compilerOptions {
        jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17)
    }
}

flutter {
    source = "../.."
}
