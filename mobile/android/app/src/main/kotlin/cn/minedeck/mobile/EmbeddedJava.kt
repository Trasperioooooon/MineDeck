package cn.minedeck.mobile

import android.content.Context
import android.system.Os
import java.io.File
import java.util.concurrent.TimeUnit
import java.util.zip.ZipInputStream

/** 仅使用随 APK 签名安装的 Java 运行时。启动程序始终从原生库目录运行。 */
internal class EmbeddedJava(private val context: Context) {
    private val nativeDir = File(context.applicationInfo.nativeLibraryDir)
    private val base = File(context.noBackupFilesDir, "host")
    private val home = File(base,"jdk21-c08cfde1")
    private val temp = File(context.cacheDir,"jvm")
    val server = File(base,"world-1")
    private val launcher = File(nativeDir,"libmdjava.so")

    fun prepare() {
        check(launcher.canExecute()) { "Missing launcher or unsupported ABI" }
        for (dir in listOf(base, home, temp, server)) check(dir.isDirectory || dir.mkdirs())
        val complete = File(home,".complete")
        if (!complete.exists()) {
            check(base.usableSpace > 650L * 1024 * 1024) { "Storage is low" }
            ZipInputStream(context.assets.open("host/runtime.zip").buffered()).use { zip ->
                while (true) {
                    val entry=zip.nextEntry ?: break
                    val path = File(home,entry.name)
                    check(!entry.isDirectory && path.canonicalPath.startsWith(home.canonicalPath + "/"))
                    path.parentFile!!.mkdirs()
                    path.outputStream().buffered().use { zip.copyTo(it, 128*1024) }
                    zip.closeEntry()
                }
            }
            check(File(home,"lib/modules").length() > 0)
            check(complete.createNewFile())
        }
        // 覆盖安装会改变 nativeLibraryDir，旧链接不能复用。
        context.assets.open("host/links.txt").bufferedReader().useLines { links ->
            links.forEach { row ->
                val (relative, name) = row.split(' ')
                check(relative.split('/').none { it == ".." || it.isBlank() } && !name.contains('/'))
                val target = File(nativeDir,name)
                check(target.isFile) { "Missing $name" }
                val link = File(home,relative)
                link.parentFile!!.mkdirs()
                if (relative == "lib/server/libjvm.so") {
                    // HotSpot 根据已加载的 libjvm 的实际位置向上三级定位 lib/modules。
                    // Android 解析软链接后会返回扁平的安装目录，需保留这一层的真实布局。
                    val staging = File.createTempFile("vm-", ".tmp", link.parentFile)
                    try {
                        staging.outputStream().use { out ->
                            check(staging.setReadOnly())
                            target.inputStream().use { it.copyTo(out,128*1024) }
                        }
                        check(staging.length()==target.length())
                        Os.rename(staging.path,link.path)
                    } finally {
                        staging.delete()
                    }
                } else if (runCatching { Os.readlink(link.path) }.getOrNull() != target.path) {
                    val pending = File(link.parentFile, ".$name.pending")
                    if (runCatching { Os.readlink(pending.path) }.isSuccess) check(pending.delete())
                    Os.symlink(target.path,pending.path)
                    Os.rename(pending.path,link.path)
                }
            }
        }
        val probe = File(base,"probe.jar")
        context.assets.open("host/probe.jar").use { input ->
            probe.outputStream().use { input.copyTo(it) }
        }
    }

    private fun start(heap:Int, args:List<String>): Process {
        check(heap in 128..8192)
        // 堆较大时串行回收的停顿明显，改用 G1。小堆沿用占用更低的串行回收。
        val collector=if (heap>=4096) "-XX:+UseG1GC" else "-XX:+UseSerialGC"
        val cmd=listOf(
            launcher.path, "-Xms64M", "-Xmx${heap}M", "-XX:ActiveProcessorCount=4",
            collector, "-XX:-UsePerfData", "-XX:ErrorFile=${temp.path}/hs_err_pid%p.log",
            "-Djava.home=${home.path}", "-Djava.io.tmpdir=${temp.path}",
            "-Duser.home=${base.path}", "-Djava.awt.headless=true",
            "-Dfile.encoding=UTF-8", "-Djava.net.preferIPv4Stack=true",
            "-Djava.library.path=${home.path}/lib:${nativeDir.path}"
        ) + args
        val launch=ProcessBuilder(cmd).directory(server).redirectErrorStream(true)
        launch.environment().apply {
            put("JAVA_HOME",home.path)
            put("_ALT_JAVA_HOME_DIR",home.path)
            put("HOME",base.path)
            put("TMPDIR",temp.path)
            put("LANG","en_US.UTF-8")
            put("LD_LIBRARY_PATH","${home.path}/lib/server:${home.path}/lib:${nativeDir.path}")
        }
        return launch.start()
    }

    fun probe(write:(String)->Unit):String {
        val process=start(128,listOf("-cp",File(base,"probe.jar").path,"HostProbe"))
        val ok=java.util.concurrent.atomic.AtomicReference<String>()
        val drain=kotlin.concurrent.thread(name="jre-probe-log"){
            process.inputStream.bufferedReader().useLines { lines ->
                lines.forEach {
                    write(it)
                    if (it.startsWith("MD_JRE_OK ")) ok.set(it.substringAfter("MD_JRE_OK ").substringBefore(' '))
                }
            }
        }
        if (!process.waitFor(30,TimeUnit.SECONDS)) {
            process.destroy()
            throw IllegalStateException("Java self-test timed out")
        }
        drain.join(1500)
        check(process.exitValue()==0 && ok.get()!=null) { "Java exit ${process.exitValue()}" }
        return ok.get()
    }

    fun launch(gb:Int) = start(gb*1024,listOf("-jar","server.jar","nogui"))
}
