package cn.minedeck.mobile

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.util.AtomicFile
import java.io.File
import java.net.Inet4Address
import java.net.URL
import java.security.MessageDigest
import java.util.Properties
import javax.net.ssl.HttpsURLConnection
import kotlin.concurrent.thread

/** 下载地址、长度和摘要均来自同一份 Mojang 版本清单。 */
internal class VanillaServer(private val context: Context,private val dir:File) {
    private val jar=File(dir,"server.jar")
    @Volatile private var active: HttpsURLConnection? = null

    /**
     * 取消下载。读取可能正停在网络上，断开连接才能返回。连接建立之前断开不起作用，
     * 所以重复到这次下载退出为止。连接在调用时取定，不会影响下一次下载。
     */
    fun abort() {
        val conn=active ?: return
        thread(name="md-cancel") {
            while (active===conn) {
                conn.disconnect()
                Thread.sleep(250)
            }
        }
    }

    companion object {
        const val VERSION = "1.21.11"
        const val CAPACITY = 4
        const val PORT = 25565
        const val SIZE = 56327581L
        const val SHA1 = "64bb6d763bed0a9f1d632ec347938594144943ed"
        const val URL_STRING = "https://piston-data.mojang.com/v1/objects/$SHA1/server.jar"
    }

    data class Lan(val network:Network,val ip:String)

    fun lan(): Lan? {
        val cm=context.getSystemService(ConnectivityManager::class.java)
        val network=cm.activeNetwork ?: return null
        val caps=cm.getNetworkCapabilities(network) ?: return null
        if (!caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) ||
            caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) return null
        val ip=cm.getLinkProperties(network)?.linkAddresses?.map { it.address }
            ?.firstOrNull { it is Inet4Address && it.isSiteLocalAddress } ?: return null
        return Lan(network,ip.hostAddress ?: return null)
    }

    private fun verified(file:File):Boolean {
        if (!file.isFile || file.length()!=SIZE) return false
        val digest=MessageDigest.getInstance("SHA-1")
        file.inputStream().buffered().use { input ->
            val block=ByteArray(131072)
            while (true) {
                val n=input.read(block)
                if(n<0) break
                digest.update(block,0,n)
            }
        }
        return digest.digest().joinToString("") { "%02x".format(it) }==SHA1
    }

    fun install(network:Network,progress:(Int)->Unit):Boolean {
        if(verified(jar))return false
        val pending=File(dir,"server.jar.part")
        val conn=network.openConnection(URL(URL_STRING)) as HttpsURLConnection
        conn.instanceFollowRedirects=false
        conn.connectTimeout=20000
        conn.readTimeout=45000
        conn.setRequestProperty("Accept-Encoding","identity")
        active=conn
        try {
            // 登记之后再检查一次取消。取消方先设标记再断开，两边总有一方能看到。
            progress(0)
            check(conn.responseCode==200) { "HTTP ${conn.responseCode}" }
            check(conn.contentLengthLong in listOf(-1L,SIZE)) {"Unexpected server length"}
            conn.inputStream.buffered().use { input ->
                pending.outputStream().buffered().use { out ->
                    val buf=ByteArray(131072)
                    var total=0L
                    while(true){
                        val n=input.read(buf)
                        if(n<0) break
                        total+=n
                        check(total<=SIZE) {"Server too large"}
                        out.write(buf,0,n)
                        progress((total*100/SIZE).toInt())
                    }
                }
            }
            check(verified(pending)) {"Server integrity check failed"}
            check(pending.setReadOnly() && pending.renameTo(jar)) {"Server install failed"}
        } finally {
            active=null
            conn.disconnect()
            pending.delete()
        }
        return true
    }

    fun configure(lan:Lan,consent:Boolean) {
        check(consent) { "EULA required" }
        check(lan()==lan) { "Wi-Fi changed" }
        val out = File(dir,"server.properties")
        val p=Properties()
        if(out.isFile) out.inputStream().use { p.load(it) }
        p.setProperty("server-ip",lan.ip)
        p.setProperty("server-port",PORT.toString())
        p.setProperty("online-mode","true")
        p.setProperty("enable-rcon","false")
        p.setProperty("enable-query","false")
        p.setProperty("enable-status","true")
        p.setProperty("management-server-enabled","false")
        p.setProperty("level-name","world")
        p.setProperty("motd","MineDeck Android")
        p.setProperty("max-players",CAPACITY.toString())
        p.setProperty("view-distance","4")
        p.setProperty("simulation-distance","3")
        p.setProperty("sync-chunk-writes","true")
        p.setProperty("spawn-protection","16")
        atomic(out) { p.store(it,null) }
        atomic(File(dir,"eula.txt")) { it.write("eula=true\n".toByteArray()) }
    }

    private fun atomic(path:File, write:(java.io.OutputStream)->Unit){
        val file=AtomicFile(path)
        val stream=file.startWrite()
        try {write(stream);file.finishWrite(stream)}
        catch (e:Exception){file.failWrite(stream);throw e}
    }
}
