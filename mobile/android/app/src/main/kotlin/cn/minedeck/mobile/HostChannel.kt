package cn.minedeck.mobile

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.provider.Settings
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import kotlin.concurrent.thread

/** 手机端只传操作和小型状态。存档和文档 URI 始终留在原生侧。 */
internal class HostChannel(private val activity: Activity) : MethodChannel.MethodCallHandler {
    private val available = HostRuntime.supported(activity)
    private val runtime by lazy { HostRuntime.get(activity) }
    private var picking: MethodChannel.Result? = null

    companion object {
        const val CHOOSE_DOCUMENT = 4573
        const val ASK_NOTIFICATIONS = 4574
    }

    private fun respond(result: MethodChannel.Result, action: () -> Any?) {
        try {
            result.success(action())
        } catch (e: Exception) {
            val code = e.message?.takeIf { it in setOf(
                "wifi", "terms", "service", "save", "pack", "destination", "storage", "invalid", "busy",
                "missingWorld", "missingArchive", "unsupported", "settings", "operation", "openTerms"
            ) } ?: "operation"
            result.error(code, null, null)
        }
    }

    override fun onMethodCall(call: MethodCall, result: MethodChannel.Result) {
        if (!available) {
            if (call.method == "status") result.success(mapOf("available" to false))
            else result.error("unsupported", null, null)
            return
        }
        if (call.method == "save") return choose(result)
        if (call.method in setOf("pack", "players", "whitelist")) {
            thread(name = "md-host-io") {
                respond(result) {
                    when (call.method) {
                        "players" -> runtime.players()
                        "whitelist" -> {
                            val user = call.argument<String>("value").orEmpty()
                            require(Regex("^[A-Za-z0-9_]{1,16}$").matches(user)) { "invalid" }
                            check(runtime.send("whitelist add $user")) { "operation" }
                            null
                        }
                        else -> {
                            runtime.export.pack(call.argument<Boolean>("stop") == true,
                                call.argument<Number>("run")?.toLong() ?: -1)
                            null
                        }
                    }
                }
            }
            return
        }
        respond(result) {
            when (call.method) {
                "status" -> runtime.snapshot(call.argument<Number>("since")?.toLong() ?: -1L)
                "terms" -> {
                    open(Intent(Intent.ACTION_VIEW, Uri.parse("https://www.minecraft.net/eula")), "openTerms")
                    null
                }
                "settings" -> {
                    open(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                        Uri.fromParts("package", activity.packageName, null)), "settings")
                    null
                }
                "confirmed" -> {
                    runtime.prefs.edit().putBoolean("powerConfirmed", call.argument<Boolean>("value") == true).apply()
                    null
                }
                "memory" -> {
                    runtime.setMemory(call.argument<Int>("heap") ?: 2)
                    null
                }
                "probe" -> { runtime.prepare(); null }
                "start" -> {
                    runtime.begin(call.argument<Boolean>("agreed") == true, call.argument<Int>("heap") ?: 2,
                        call.argument<String>("name").orEmpty())
                    askNotifications()
                    null
                }
                "stop", "restart" -> {
                    check(runtime.stop(again = call.method == "restart")) { "busy" }
                    null
                }
                "command" -> runtime.send(call.argument<String>("command").orEmpty())
                else -> throw IllegalArgumentException("invalid")
            }
        }
    }

    // Android 13 起，没有授权时前台服务照常运行，但通知栏不显示通知，用户也就看不到停止入口。
    private fun askNotifications() {
        if (Build.VERSION.SDK_INT >= 33 && activity.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS)
            != PackageManager.PERMISSION_GRANTED) {
            activity.requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), ASK_NOTIFICATIONS)
        }
    }

    private fun open(intent: Intent, code: String) {
        try {
            activity.startActivity(intent)
        } catch (e: Exception) {
            throw IllegalStateException(code, e)
        }
    }

    private fun choose(result: MethodChannel.Result) {
        if (picking != null) return result.error("busy", null, null)
        val name = try {
            runtime.export.choose()
        } catch (e: Exception) {
            return result.error(if (e.message == "busy") "busy" else "missingArchive", null, null)
        }
        picking = result
        try {
            val intent = Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                .setType("application/zip").putExtra(Intent.EXTRA_TITLE, name)
            activity.startActivityForResult(intent, CHOOSE_DOCUMENT)
        } catch (_: Exception) {
            picking = null
            runtime.export.cancelled("destination")
            result.error("destination", null, null)
        }
    }

    fun documentResult(code: Int, data: Intent?) {
        val reply = picking ?: return
        picking = null
        val uri = data?.data
        if (code != Activity.RESULT_OK || uri == null) {
            runtime.export.cancelled()
            reply.success(false)
            return
        }
        thread(name = "md-save-zip") {
            respond(reply) { runtime.export.save(uri); true }
        }
    }

    fun detach() {
        if (picking == null) return
        runtime.export.cancelled()
        picking?.success(false)
        picking = null
    }
}
