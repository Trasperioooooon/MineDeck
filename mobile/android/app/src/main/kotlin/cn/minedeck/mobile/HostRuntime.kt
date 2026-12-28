package cn.minedeck.mobile

import android.app.ActivityManager
import android.app.NotificationManager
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
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread

/** 只管理本应用私有的原版服务器。Activity 和 Flutter 导航重建不拥有 Java 进程。 */
internal class HostRuntime private constructor(private val context: Context) {
    companion object {
        private const val TAG = "MineDeckHost"

        // 保存和停止通常只要几秒。留得比导出的等待时间短，超时后由导出一侧报告没有保存成功。
        private const val STOP_LIMIT_SECONDS = 100L
        private const val DEFAULT_NAME = "Minecraft"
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
    // 可选的内存上限（GB）。堆以外 JVM 自身还要占近 1 GB，再给系统和其他应用留出余地，
    // 按设备总内存的 45% 封顶，超出后系统容易直接结束进程。
    // 4 GB 的手机只有 1 GB 一档，8 GB 的到 3 GB，12 GB 的到 4 GB，16 GB 的到 6 GB，24 GB 的到 8 GB。
    private val heaps = ActivityManager.MemoryInfo().let { info ->
        context.getSystemService(ActivityManager::class.java).getMemoryInfo(info)
        val limit = info.totalMem * 0.45 / (1 shl 30)
        listOf(1, 2, 3, 4, 6, 8).filter { it == 1 || it <= limit }
    }
    private var heap = prefs.getInt("heap", 2).let { saved -> heaps.lastOrNull { it <= saved } ?: 1 }
    private var error = unresolved()
    private var revision = 0L
    private var runId = 0L
    private var finished = CountDownLatch(0)
    private var restart = false
    private var cancel = false
    private var launched = false
    private var ready = false
    private var saveRequested = false
    private var saveConfirmed = false
    private var saveError = false
    private var forced = false
    val export = WorldExport(context, this, java.server)

    /** 上次没有正常停止的原因，直到一次正常停止才消除。应用被系统结束的没有机会记，按异常中断报告。 */
    private fun unresolved() = if (prefs.getBoolean("unclean", false))
        prefs.getString("problem", null) ?: "interrupted" else ""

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
            "notify" to context.getSystemService(NotificationManager::class.java).areNotificationsEnabled(),
            "agreed" to created, "heap" to heap, "heaps" to heaps, "version" to VanillaServer.VERSION,
            "name" to prefs.getString("name", DEFAULT_NAME).orEmpty(),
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
        require(gb in heaps) { "invalid" }
        prefs.edit().putInt("heap", gb).apply()
        heap = gb
    }

    private fun checkIdle() {
        check(phase in setOf("new", "stopped", "error") && process == null && !export.busy) { "busy" }
    }

    private fun checkJava() {
        if (javaVersion.isNotEmpty()) return
        java.prepare()
        val version = java.probe { log(it) }
        synchronized(this) { javaVersion = version }
        Log.i(TAG, "Java self-test passed")
    }

    @Synchronized fun begin(agreed: Boolean, gb: Int, name: String) {
        checkIdle()
        check(supported(context)) { "unsupported" }
        require(gb in heaps) { "invalid" }
        check(agreed || created) { "terms" }
        check(game.lan() != null) { "wifi" }
        if (!created) {
            val label = name.trim().take(40).ifBlank { DEFAULT_NAME }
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
        launched = false
        ready = false
        saveRequested = false
        saveConfirmed = false
        saveError = false
        forced = false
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
            synchronized(this) { process }?.let(::settle)
            aborted(e)
        }
    }

    /** 出错时进程可能还在。等它退出再放出状态，否则马上重开会撞上端口和存档锁。 */
    private fun settle(proc: Process) {
        proc.destroy()
        if (!proc.waitFor(20, TimeUnit.SECONDS)) proc.destroyForcibly().waitFor()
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
        // 上次异常中断还没有被一次正常停止消除时先记下来，免得这次启动失败把它一起抹掉。
        val before = unresolved()
        val edit = prefs.edit().putBoolean("unclean", true)
        if (before.isNotEmpty()) edit.putString("problem", before)
        check(edit.commit()) { "storage" }
        launched = true // 标记已经写下，进程拉不起来也要走到 mark 里清理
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
        ready = true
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
        check((ready || cancel) && code == 0) { "Server exit $code" }
        check(!saveError && (!saveRequested || saveConfirmed)) { "save" }
        clearProcess()
        prefs.edit().putBoolean("unclean", false).remove("problem").commit()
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
            e.message == "Storage is low" || e.message == "storage" || e.isStorageFull() -> "storage"
            javaVersion.isEmpty() -> "java"
            ready || forced -> "interrupted"
            phase == "checking" || phase == "downloading" -> "download"
            else -> "start"
        }
        // 进程启动之前取消的，无论当时停在自检、下载还是等待网络，都按正常停止处理。
        // 启动过的一律走错误分支，正常停服时世界没有保存成功也要报告。
        val dropped = cancel && !launched
        clearProcess()
        restart = false
        if (launched) mark(key)
        if (dropped) {
            // 还没有启动进程，上次留下的问题仍然没有解决，接着提示。
            error = unresolved()
            state("stopped")
        } else {
            fail(key, e)
        }
        finished.countDown()
    }

    /** 进程启动过又没有正常停止，记下原因。没有运行起来、之前也没有遗留问题的，当场报告过就不再提示。 */
    private fun mark(key: String) {
        val harmed = ready || forced || key == "save"
        val edit = prefs.edit()
        if (harmed) edit.putString("problem", key)
        else if (!prefs.contains("problem")) edit.putBoolean("unclean", false)
        edit.apply()
    }

    @Synchronized fun stop(again: Boolean = false, flush: Boolean = false): Boolean {
        if (!again && !flush && phase in setOf("preparing", "checking", "downloading")) {
            // Java 进程还没有启动，取消准备或下载即可。
            cancel = true
            state("stopping")
            game.abort()
            return true
        }
        if (phase != "running" && (again || flush || phase != "starting")) return false
        if (again && game.lan() == null) throw IllegalStateException("wifi")
        val proc = process ?: return false
        if (!write(proc, if (flush) "save-all flush\nstop" else "stop")) {
            if (flush) return false
            // 命令送不进去时改发终止信号，服务端的关闭钩子仍会保存世界。
            proc.destroy()
        }
        guardStop(proc)
        saveRequested = flush
        restart = again
        cancel = !again && !flush
        state("stopping")
        return true
    }

    /**
     * 服务端在停止途中卡死时的兜底。不处理的话会一直停在「停止中」并占着唤醒锁，
     * 只能去系统设置里强行停止应用。强行结束后按异常中断报告，导出也不会当作保存成功。
     */
    private fun guardStop(proc: Process) {
        thread(name = "md-stop-guard", isDaemon = true) {
            if (proc.waitFor(STOP_LIMIT_SECONDS, TimeUnit.SECONDS)) return@thread
            Log.w(TAG, "stop timed out")
            synchronized(this) { if (process === proc) forced = true }
            proc.destroyForcibly()
        }
    }

    /** 应用从最近任务中划掉后服务器继续运行。系统随后仍可能结束进程，先把世界存好。 */
    @Synchronized fun flush() {
        if (phase == "running") process?.let { write(it, "save-all flush") }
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
            // 等用户确认停服期间，服务器自己异常停了。先报告原因，不当作正常保存过的存档导出。
            check(!allowStop || error.isEmpty()) { error }
            check(level.length() > 0) { "missingWorld" }
        }
        return finished
    }

    /** 进程以 0 退出并且确认保存过，才会进入 stopped。中途被系统结束的停在 error，不算。 */
    @Synchronized fun safelyStopped() = phase == "stopped" && process == null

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
