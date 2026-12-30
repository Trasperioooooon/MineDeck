import java.util.Properties

plugins {
    id("com.android.application")
    // The Flutter Gradle Plugin must be applied after the Android and Kotlin Gradle plugins.
    id("dev.flutter.flutter-gradle-plugin")
}

val platforms = providers.gradleProperty("target-platform").orNull?.split(",")
val withHost = providers.environmentVariable("MINEDECK_MANAGER_ONLY").orNull != "true" &&
    (platforms == null || "android-arm64" in platforms)
val runtime = rootProject.file("../.dart_tool/host-runtime")

// 正式签名的密钥和口令不进仓库。环境变量 MINEDECK_ANDROID_KEY_PROPERTIES 指向一份 properties 文件，
// 没有设时读 android/key.properties（已被忽略）。文件里写 storeFile、storePassword、keyAlias、keyPassword，
// storeFile 可以写相对这份文件的路径。两处都没有时 release 包不带正式签名。
val keyEnv = providers.environmentVariable("MINEDECK_ANDROID_KEY_PROPERTIES").orNull
val keyFile = keyEnv?.let { File(it) } ?: rootProject.file("key.properties")
// 指了文件却不存在时停下，免得悄悄打出没有正式签名的包。
if (keyEnv != null && !keyFile.isFile) error("MINEDECK_ANDROID_KEY_PROPERTIES 指向的文件不存在：${keyFile.name}")
val keyProps = Properties().apply { if (keyFile.isFile) keyFile.inputStream().use { load(it) } }
fun keyProp(name: String): String = keyProps.getProperty(name) ?: error("${keyFile.name} 缺少 $name")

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
    if (!withHost) {
        for (variant in listOf("release", "debug", "profile")) {
            sourceSets.maybeCreate(variant).manifest.srcFile("src/manager/AndroidManifest.xml")
        }
    }
    if (keyFile.isFile) {
        signingConfigs.create("release") {
            storeFile = keyFile.absoluteFile.parentFile.resolve(keyProp("storeFile"))
            storePassword = keyProp("storePassword")
            keyAlias = keyProp("keyAlias")
            keyPassword = keyProp("keyPassword")
        }
        buildTypes.named("release") { signingConfig = signingConfigs.getByName("release") }
    }
    // 仅显式请求的本地预览包使用调试签名和独立应用标识。
    if (providers.environmentVariable("MINEDECK_PREVIEW").orNull == "true") {
        buildTypes.named("release") {
            applicationIdSuffix = ".preview"
            versionNameSuffix = "-preview"
            signingConfig = signingConfigs.getByName("debug")
        }
    }
}

if (withHost) {
    if (platforms == listOf("android-arm64")) {
        android.packaging.jniLibs.excludes.addAll(listOf("**/armeabi-v7a/*.so", "**/x86/*.so", "**/x86_64/*.so"))
    }
    val script = rootProject.file("../tool/prepare_runtime.py")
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
