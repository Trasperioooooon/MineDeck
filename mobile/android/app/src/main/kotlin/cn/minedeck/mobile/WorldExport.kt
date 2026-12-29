package cn.minedeck.mobile

import android.content.Context
import android.net.Uri
import android.provider.OpenableColumns
import android.system.ErrnoException
import android.system.OsConstants
import android.util.Log
import java.io.File
import java.io.IOException
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.concurrent.TimeUnit

/** 写入失败是不是因为空间不足，下载、解压和导出共用。 */
internal fun Throwable.isStorageFull() = generateSequence(this) { it.cause }.any {
    (it is ErrnoException && it.errno == OsConstants.ENOSPC) ||
        it.message?.contains("ENOSPC") == true || it.message?.contains("No space left") == true
}

/** 和启停共用 runtime 的锁。持锁只做状态切换，压缩、进程等待与文档写入均在后台。 */
internal class WorldExport(
    private val context: Context,
    private val runtime: HostRuntime,
    private val server: File,
) {
    private val cache = File(context.cacheDir, "world-exports")
    private var archive: WorldArchive? = null
    private var suggestion = ""
    private var stage = ""
    private var error = ""
    val busy get() = stage.isNotEmpty()

    init {
        // 应用进程重建时，旧任务已经无法再向系统选择器交付文件。
        cache.listFiles()?.filter { it.isFile && it.name.startsWith("md-world-") && it.extension == "zip" }
            ?.forEach { it.delete() }
    }

    fun snapshot(): Map<String, Any> = synchronized(runtime) {
        mapOf(
            "exportStep" to stage, "exportError" to error,
            "packed" to (archive?.available() == true),
            "lastExport" to runtime.prefs.getString("lastExport", "").orEmpty(),
            "lastSize" to runtime.prefs.getLong("lastSize", 0),
        )
    }

    fun invalidate() = synchronized(runtime) {
        check(!busy) { "busy" }
        archive?.discard()
        archive = null
        error = ""
    }

    fun pack(allowStop: Boolean, run: Long) {
        val (done, stopping) = synchronized(runtime) {
            val latch = runtime.stopForExport(allowStop, run)
            invalidate()
            val running = latch.count > 0L
            stage = if (running) "saving" else "packing"
            latch to running
        }
        try {
            // 由这次导出停服的，必须确认世界已经保存。原本就停着的，直接打包磁盘上现有的存档，
            // 这样服务器再也启动不了时，仍然取得出数据。
            if (stopping && (!done.await(120, TimeUnit.SECONDS) || !runtime.safelyStopped())) {
                throw IllegalStateException("save")
            }
            synchronized(runtime) { stage = "packing" }
            check(cache.isDirectory || cache.mkdirs()) { "storage" }
            val ready = WorldArchive.pack(server, cache) {
                synchronized(runtime) { stage = "verifying" }
            }
            synchronized(runtime) {
                archive = ready
                val stamp = SimpleDateFormat("yyyyMMdd-HHmmss", Locale.ROOT).format(Date())
                val name = runtime.prefs.getString("name", "MineDeck")
                suggestion = "$name-$stamp.zip"
                stage = ""
                Log.i("MineDeckHost", "world archive verified bytes=${ready.size}")
            }
        } catch (e: Exception) {
            throw fail(e, "pack")
        }
    }

    fun choose(): String = synchronized(runtime) {
        check(!busy) { "busy" }
        check(archive?.available() == true) { "missingArchive" }
        stage = "picking"
        error = ""
        suggestion
    }

    fun cancelled(reason: String = "cancelled") = synchronized(runtime) {
        if (stage == "picking") {
            stage = ""
            error = reason
        }
    }

    fun save(uri: Uri) {
        val source = synchronized(runtime) {
            check(stage == "picking") { "busy" }
            stage = "writing"
            archive
        }
        try {
            if (source == null || !source.available()) throw IllegalStateException("missingArchive")
            require(uri.scheme == "content" && !uri.authority.isNullOrBlank()) { "destination" }
            val resolver = context.contentResolver
            val out = resolver.openOutputStream(uri, "wt") ?: throw IOException("No writable document")
            source.writeTo(out)
            // 下载目录的媒体索引可能暂时仍报告刚创建空文件时的长度。
            val meta = runCatching {
                resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)
                    ?.use { rows ->
                        if (!rows.moveToFirst()) return@use null
                        val n = rows.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                        val s = rows.getColumnIndex(OpenableColumns.SIZE)
                        val label = if (n >= 0) rows.getString(n) else null
                        val bytes = if (s >= 0 && !rows.isNull(s)) rows.getLong(s) else null
                        label to bytes
                    }
            }.getOrNull()
            val bytes = meta?.second
            if (bytes != source.size) {
                synchronized(runtime) { stage = "verifying" }
                source.verifyCopy(resolver.openInputStream(uri) ?: throw IOException("Cannot verify copy"))
                Log.i("MineDeckHost", "document read back OK reportedBytes=$bytes")
            }
            val label = meta?.first?.substringAfterLast('/')?.filterNot { it.isISOControl() }
                ?.take(160)?.takeIf { it.isNotBlank() } ?: suggestion
            synchronized(runtime) {
                runtime.prefs.edit().putString("lastExport", label).putLong("lastSize", source.size).apply()
                source.discard()
                archive = null
                stage = ""
                error = ""
                Log.i("MineDeckHost", "document saved bytes=${source.size}")
            }
        } catch (e: Exception) {
            throw fail(e, "destination")
        }
    }

    private fun fail(e: Exception, fallback: String): Exception {
        val code = when {
            e.isStorageFull() -> "storage"
            e.message in setOf("save", "storage", "missingArchive", "missingWorld") -> e.message!!
            else -> fallback
        }
        synchronized(runtime) {
            stage = ""
            error = code
            Log.w("MineDeckHost", "export failed $code · ${e.javaClass.simpleName}")
        }
        return IllegalStateException(code, e)
    }
}
