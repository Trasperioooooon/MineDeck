package cn.minedeck.mobile

import android.app.Activity
import android.content.Intent
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel

class MainActivity : FlutterActivity() {
    private var pending: MethodChannel.Result? = null
    private val hosting by lazy { HostChannel(this) }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "cn.minedeck.mobile/host")
            .setMethodCallHandler(hosting)
        if (packageName.endsWith(".hostlab")) {
            MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "cn.minedeck.mobile/host-lab")
                .setMethodCallHandler(hosting)
            if (HostRuntime.supported(this)) HostRuntime.get(this).prepare()
        }
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "cn.minedeck.mobile/key")
            .setMethodCallHandler { call, result ->
                if (call.method != "pick") {
                    result.notImplemented()
                } else if (pending != null) {
                    result.error("busy", null, null)
                } else {
                    // 只读用户选择的文件，不申请存储权限，不缓存私钥文件。
                    val intent = Intent(Intent.ACTION_OPEN_DOCUMENT)
                        .addCategory(Intent.CATEGORY_OPENABLE).setType("*/*")
                    pending = result
                    try {
                        startActivityForResult(intent, pickKey)
                    } catch (e: Exception) {
                        pending = null
                        result.error("open", null, null)
                    }
                }
            }
    }

    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode == HostChannel.CHOOSE_DOCUMENT) {
            hosting.documentResult(resultCode, data)
            return
        }
        if (requestCode != pickKey) {
            super.onActivityResult(requestCode, resultCode, data)
            return
        }
        val reply = pending ?: return
        pending = null
        val uri = data?.data
        if (resultCode != Activity.RESULT_OK || uri == null) {
            reply.success(null)
            return
        }
        if (uri.scheme != "content") {
            reply.error("open", null, null)
            return
        }
        Thread {
            val buffer = ByteArray(maxSize + 1)
            try {
                val count = contentResolver.openInputStream(uri)?.use { stream ->
                    var total = 0
                    while (total < buffer.size) {
                        val n = stream.read(buffer, total, buffer.size - total)
                        if (n <= 0) break
                        total += n
                    }
                    total
                } ?: 0
                if (count in 1..maxSize) reply.success(buffer.copyOf(count))
                else reply.error("size", null, null)
            } catch (e: Exception) {
                reply.error("read", null, null)
            } finally {
                buffer.fill(0)
            }
        }.start()
    }

    override fun cleanUpFlutterEngine(flutterEngine: FlutterEngine) {
        hosting.detach()
        super.cleanUpFlutterEngine(flutterEngine)
    }

    private companion object {
        const val pickKey = 4572
        const val maxSize = 64 * 1024
    }
}
