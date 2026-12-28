package cn.minedeck.mobile

import android.app.ActivityManager
import android.content.Context
import android.content.Intent
import android.content.SharedPreferences
import android.os.Build
import android.os.SystemClock
import android.system.Os
import android.system.OsConstants
import android.util.Log
import org.json.JSONArray
import java.io.File
import java.text.SimpleDateFormat
import java.util.ArrayDeque
import java.util.Date
import java.util.Locale
import java.util.Properties
import java.util.concurrent.CountDownLatch
import kotlin.concurrent.thread

/** 只管理本应用私有的原版服务器。Activity 和 Flutter 导航重建不拥有 Java 进程。 */
internal class HostRuntime private constructor(private val context: Context) {
    companion object {
        private const val TAG = "MineDeckHost"
        private var instance: HostRuntime? = null
        @Synchronized fun get(context: Context) = instance ?: HostRuntime(context.applicationContext)
            .also { instance = it }

        fun supported(context: Context): Boolean {
            if (Build.VERSION.SDK_INT < 26 || "arm64-v8a" !in Build.SUPPORTED_ABIS) return false
            return runCatching {
                Os.sysconf(OsConstants._SC_PAGESIZE) == 4096L &&
                    File(context.applicationInfo.nativeLibraryDir, "libmdjava.so").canExecute()
            }.getOrDefault(false)
        }
    }

    val prefs: SharedPreferences = context.getSharedPreferences("local-server", Context.MODE_PRIVATE)
    private val java = EmbeddedJava(context)
    private val game = VanillaServer(context, java.server)
    private val lines = ArrayDeque<String>()
    private val users = ServerPlayers()
    private val isVivo = listOf(Build.BRAND, Build.MANUFACTURER)
        .any { it.equals("vivo", true) || it.equals("iqoo", true) }
    private val level = File(java.server, "world/level.dat")
    private var created = prefs.getBoolean("accepted", false)
    private var phase = if (created) "stopped" else "new"
    private var javaVersion = ""
    private var bound: VanillaServer.Lan? = null
    private var progress = 0
    private var elapsed = 0L
    private var started = 0L
    private var process: Process? = null
    // 给系统和其他应用留出内存。4 GB 的手机最多分配 1 GB，6 GB 的 2 GB，8 GB 及以上 3 GB。
    private val heapLimit = ActivityManager.MemoryInfo().let {
        context.getSystemService(ActivityManager::class.java).getMemoryInfo(it)
        (it.totalMem * 0.45 / (1 shl 30)).toInt().coerceIn(1, 3)
    }
    private var heap = prefs.getInt("heap", 2).coerceIn(1, heapLimit)
    private var error = if (prefs.getBoolean("unclean", false)) "interrupted" else ""
    private var revision = 0L
    private var runId = 0L
    private var finished = CountDownLatch(0)
    private var restart = false
    private var cancel = false
    private var saveRequested = false
    private var saveConfirmed = false
    private var saveError = false
    val export = WorldExport(context, this, java.server)

    @Synchronized private fun log(raw: String) {
        val line = raw.replace(context.applicationInfo.dataDir, "<app>")
            .replace(context.applicationInfo.nativeLibraryDir, "<native>").take(1024)
        if (lines.size >= 400) lines.removeFirst()
        lines.addLast(line)
        revision++
    }

    private fun state(next: String) {
        phase = next
        Log.i(TAG, "state=$next")
    }

    @Synchronized private fun fail(message: String, e: Exception) {
        error = message
        log("${e.javaClass.simpleName} · ${e.message.orEmpty()}")
        Log.e(TAG, "$message · ${e.javaClass.simpleName}")
        state("error")
    }

    @Synchronized fun snapshot(since: Long): Map<String, Any> {
        val current = game.lan()
        val connected = bound?.takeIf { it == current && phase == "running" }
        val result = mutableMapOf<String, Any>(
            "available" to true, "phase" to phase, "java" to javaVersion,
            "address" to (connected?.let { "${it.ip}:${VanillaServer.PORT}" } ?: ""),
            "wifi" to (current != null), "vivo" to isVivo,
            "confirmed" to prefs.getBoolean("powerConfirmed", false),
            "agreed" to created, "heap" to heap, "maxHeap" to heapLimit, "version" to VanillaServer.VERSION,
            "name" to prefs.getString("name", "口袋小镇").orEmpty(),
            "progress" to progress, "error" to error, "revision" to revision, "run" to runId,
            "world" to (level.length() > 0), "elapsed" to elapsed,
            "last" to prefs.getString("last", "").orEmpty(),
            "uptime" to if (started == 0L) 0L else (SystemClock.elapsedRealtime() - started) / 1000,
            "online" to users.online.size, "capacity" to VanillaServer.CAPACITY,
        )
        if (since != revision) result["lines"] = lines.toList()
        result.putAll(export.snapshot())
        return result
    }

    @Synchronized fun players(): Map<String, Any> {
        val allow = mutableListOf<Map<String, String>>()
        val file = File(java.server, "whitelist.json")
        if (file.isFile) {
            val entries = JSONArray(file.readText())
            for (i in 0 until entries.length()) {
                val name = entries.getJSONObject(i).optString("name")
                if (name.isNotBlank()) allow.add(mapOf("name" to name))
            }
        }
        val properties = Properties()
        val props = File(java.server, "server.properties")
        if (props.isFile) props.inputStream().use { properties.load(it) }
        return mapOf("online" to users.online.toList(), "whitelist" to allow,
            "whitelistOn" to properties.getProperty("white-list", "false").toBoolean())
    }

    @Synchronized fun setMemory(gb: Int) {
        checkIdle()
        require(gb in 1..heapLimit) { "invalid" }
        prefs.edit().putInt("heap", gb).apply()
        heap = gb
    }

    private fun checkIdle() {
        check(phase in setOf("new", "ready", "stopped", "error") && process == null && !export.busy) { "busy" }
    }

    private fun checkJava() {
        if (javaVersion.isNotEmpty()) return
        java.prepare()
        val version = java.probe { log(it) }
        synchronized(this) { javaVersion = version }
        Log.i(TAG, "Java self-test passed")
    }

    /** 实验包仍可在未开服时单独自检。普通管理端只在用户点开服后启动 JVM。 */
    @Synchronized fun prepare() {
        if (javaVersion.isNotEmpty() || phase == "preparing") return
        checkIdle()
        error = ""
        state("preparing")
        thread(name = "md-java-check") {
            try {
                checkJava()
                synchronized(this) { state("ready") }
            } catch (e: Exception) { fail("java", e) }
        }
    }

    @Synchronized fun begin(agreed: Boolean, gb: Int, name: String) {
        checkIdle()
        check(supported(context)) { "unsupported" }
        require(gb in 1..heapLimit) { "invalid" }
        check(agreed || created) { "terms" }
        check(game.lan() != null) { "wifi" }
        if (!created) {
            val label = name.trim().take(40).ifBlank { "口袋小镇" }
            require(label.none { it.isISOControl() || it in "/\\:*?\"<>|" }) { "invalid" }
            check(prefs.edit().putBoolean("accepted", true).putString("name", label).commit()) { "storage" }
            created = true
        }
        setMemory(gb)
        export.invalidate()
        restart = false
        cancel = false
        resetStart()
        try {
            val intent = Intent(context, HostService::class.java)
            context.startForegroundService(intent)
        } catch (e: Exception) {
            fail("service", e)
            finished.countDown()
            throw IllegalStateException("service", e)
        }
    }

    private fun resetStart() {
        runId++
        finished = CountDownLatch(1)
        saveRequested = false
        saveConfirmed = false
        saveError = false
        users.reset()
        progress = 0
        elapsed = 0
        error = ""
        state(if (javaVersion.isEmpty()) "preparing" else "checking")
    }

    @Synchronized private fun checkCancelled() {
        check(!cancel) { "cancelled" }
    }

    /** 重启复用同一个前台服务，旧进程完全退出后才可再次启动。 */
    fun serve(notify: (Boolean) -> Unit) {
        try {
            checkJava()
            do {
                checkCancelled()
                val lan = game.lan() ?: throw IllegalStateException("wifi")
                install(lan)
                checkCancelled()
                game.configure(lan, prefs.getBoolean("accepted", false))
                val start = SystemClock.elapsedRealtime()
                val proc = launch()
                proc.inputStream.bufferedReader().useLines { stream ->
                    for (line in stream) {
                        if (observe(line, lan, start)) notify(true)
                    }
                }
                if (!finish(proc.waitFor())) return
                notify(false)
            } while (true)
        } catch (e: Exception) {
            aborted(e)
        }
    }

    private fun install(lan: VanillaServer.Lan) {
        synchronized(this) { if (phase != "checking" && !cancel) state("checking") }
        val downloaded = game.install(lan.network) {
            synchronized(this) {
                checkCancelled()
                if (phase == "checking") state("downloading")
                progress = it
            }
        }
        Log.i(TAG, "server verified downloaded=$downloaded")
    }

    @Synchronized private fun launch(): Process {
        checkCancelled()
        state("starting")
        check(prefs.edit().putBoolean("unclean", true).commit()) { "storage" }
        return java.launch(heap).also { process = it }
    }

    @Synchronized private fun observe(line: String, lan: VanillaServer.Lan, start: Long): Boolean {
        log(line)
        users.read(line)
        val info = line.substringAfter("[Server thread/INFO]: ", "")
        if (saveRequested && info.startsWith("Saved the game")) saveConfirmed = true
        if (("/ERROR]" in line || "/WARN]" in line) &&
            (line.contains("Failed to save", ignoreCase = true) ||
                line.contains("Could not save", ignoreCase = true))) saveError = true
        if (started != 0L || !info.startsWith("Done (") || "For help" !in info) return false
        started = SystemClock.elapsedRealtime()
        elapsed = started - start
        bound = lan
        prefs.edit().putString("last", SimpleDateFormat("yyyy-MM-dd HH:mm", Locale.ROOT)
            .format(Date())).apply()
        if (phase == "starting") state("running")
        Log.i(TAG, "ready elapsedMs=$elapsed heapGiB=$heap")
        return phase == "running"
    }

    private fun clearProcess() {
        process = null
        bound = null
        started = 0
        users.reset()
    }

    @Synchronized private fun finish(code: Int): Boolean {
        Log.i(TAG, "exit=$code levelBytes=${level.length()}")
        check((started != 0L || cancel) && code == 0) { "Server exit $code" }
        clearProcess()
        check(!saveError && (!saveRequested || saveConfirmed)) { "save" }
        prefs.edit().putBoolean("unclean", false).commit()
        val again = restart && !cancel
        restart = false
        finished.countDown()
        if (again) resetStart() else state("stopped")
        return again
    }

    @Synchronized private fun aborted(e: Exception) {
        val key = when {
            e.message == "save" -> "save"
            e.message == "wifi" || e.message == "Wi-Fi changed" -> "wifi"
            e.message == "Storage is low" || e.message == "storage" -> "storage"
            javaVersion.isEmpty() -> "java"
            started != 0L -> "interrupted"
            phase == "checking" || phase == "downloading" -> "download"
            else -> "start"
        }
        process?.destroy()
        clearProcess()
        restart = false
        if (cancel && e.message == "cancelled") {
            state("stopped")
            prefs.edit().putBoolean("unclean", false).apply()
        } else {
            fail(key, e)
        }
        finished.countDown()
    }

    @Synchronized fun stop(again: Boolean = false, flush: Boolean = false): Boolean {
        if (!again && !flush && phase in setOf("preparing", "checking", "downloading")) {
            // Java 进程还没有启动，取消准备或下载即可。
            cancel = true
            state("stopping")
            return true
        }
        if (phase != "running" && (again || flush || phase != "starting")) return false
        if (again && game.lan() == null) throw IllegalStateException("wifi")
        val proc = process ?: return false
        if (!write(proc, if (flush) "save-all flush\nstop" else "stop")) return false
        saveRequested = flush
        restart = again
        cancel = !again && !flush
        state("stopping")
        return true
    }

    @Synchronized fun cancelService() {
        restart = false
        stop()
    }

    @Synchronized fun stopForExport(allowStop: Boolean, expected: Long): CountDownLatch {
        check(created && expected == runId && !export.busy) { "busy" }
        if (phase == "running") {
            check(allowStop) { "busy" }
            check(stop(flush = true)) { "save" }
        } else {
            checkIdle()
            check(level.length() > 0) { "missingWorld" }
        }
        return finished
    }

    @Synchronized fun safelyStopped() = phase in setOf("stopped", "error", "ready") &&
        process == null && !saveError && (!saveRequested || saveConfirmed)

    @Synchronized fun send(raw: String): Boolean {
        if (phase != "running" && !(raw == "stop" && phase == "starting")) return false
        val command = raw.trim().removePrefix("/").trim()
        if (command.isBlank() || command.length > 1024 ||
            command.any { it == '\r' || it == '\n' || it == '\u0000' }) return false
        if (command == "stop") return stop()
        return write(process ?: return false, command)
    }

    private fun write(proc: Process, command: String): Boolean {
        return try {
            proc.outputStream.write("$command\n".toByteArray())
            proc.outputStream.flush()
            true
        } catch (e: Exception) {
            log(e.javaClass.simpleName)
            false
        }
    }
}
