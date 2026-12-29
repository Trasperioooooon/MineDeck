package cn.minedeck.mobile

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Intent
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import kotlin.concurrent.thread

/** 游戏运行期间持有前台服务。通知上的停止操作也通过服务端的正常保存流程。 */
class HostService : Service() {
    private val channel = "minecraft-host"
    private val runtime by lazy { HostRuntime.get(this) }
    private val notifications by lazy { getSystemService(NotificationManager::class.java) }
    private val main = Handler(Looper.getMainLooper())
    private var generation = 0
    private var active = false
    private val cpu by lazy {
        getSystemService(PowerManager::class.java)
            .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "MineDeck:LocalServer")
            .apply { setReferenceCounted(false) }
    }

    // 唤醒锁带时限，应用异常退出后不会一直占用。运行期间定时续期，
    // 否则开服超过时限后一熄屏，处理器休眠，服务器就停住了。
    private val renew = object : Runnable {
        override fun run() {
            cpu.acquire(LOCK_MS)
            main.postDelayed(this, LOCK_MS / 2)
        }
    }

    private fun sleep() {
        main.removeCallbacks(renew)
        if (cpu.isHeld) cpu.release()
    }

    override fun onBind(intent: Intent?) = null

    private fun notification(running: Boolean): Notification {
        val flags = PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java)
            .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP), flags)
        val stop = PendingIntent.getService(this, 1, Intent(this, HostService::class.java)
            .setAction("stop"), flags)
        val title = runtime.prefs.getString("name", "Minecraft")
        val builder = Notification.Builder(this, channel)
            .setContentTitle("MineDeck · $title")
            .setContentText(getString(if (running) R.string.host_running else R.string.host_preparing))
            .setSmallIcon(R.drawable.ic_stat_host)
            .setContentIntent(open).setOngoing(true).setOnlyAlertOnce(true)
        if (running) builder.addAction(Notification.Action.Builder(null, getString(R.string.host_stop), stop).build())
        return builder.build()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (!HostRuntime.supported(this)) {
            stopSelf()
            return START_NOT_STICKY
        }
        if (intent?.action == "stop") {
            runtime.cancelService()
            if (!active) stopSelf()
            return START_NOT_STICKY
        }
        val turn = ++generation
        active = true
        notifications.createNotificationChannel(
            NotificationChannel(channel, getString(R.string.host_channel), NotificationManager.IMPORTANCE_LOW))
        startForeground(41, notification(false))
        main.removeCallbacks(renew)
        renew.run()
        thread(name = "minedeck-host") {
            try {
                runtime.serve { running -> notifications.notify(41, notification(running)) }
            } finally {
                main.post {
                    // 先前的退出回调不能结束刚启动的新服务。
                    if (turn == generation) {
                        active = false
                        sleep()
                        stopForeground(STOP_FOREGROUND_REMOVE)
                        stopSelf()
                    }
                }
            }
        }
        return START_NOT_STICKY
    }

    // 从最近任务中划掉应用不等于停服，玩家还在线。由通知里的「保存并停止」结束。
    override fun onTaskRemoved(rootIntent: Intent?) {
        if (active) thread(name = "md-flush") { runtime.flush() }
        super.onTaskRemoved(rootIntent)
    }

    override fun onDestroy() {
        if (active) runtime.cancelService()
        sleep()
        super.onDestroy()
    }

    private companion object {
        const val LOCK_MS = 60 * 60 * 1000L
    }
}
