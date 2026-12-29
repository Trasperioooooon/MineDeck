import java.net.InetAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.zip.Deflater;
import javax.net.ssl.SSLContext;

/** 只检查本包的 JRE、文件、线程和回环网络。不会下载或启动 Minecraft。 */
public final class HostProbe {
    public static void main(String[] args) throws Exception {
        if (Runtime.version().feature() != 21) throw new IllegalStateException("Java 21 required");
        Path own = Files.createTempFile("md-probe", ".tmp");
        Files.writeString(own, "MineDeck");
        if (!"MineDeck".equals(Files.readString(own))) throw new IllegalStateException("storage");
        Files.delete(own);
        var compressor = new Deflater();
        compressor.end();
        var tls = SSLContext.getDefault().getProtocol();
        var loopback = InetAddress.getByName("127.0.0.1");
        try (var listener = new ServerSocket(0, 1, loopback);
             var client = new Socket(loopback, listener.getLocalPort());
             var peer = listener.accept()) {
            Thread echo = new Thread(() -> {
                try { peer.getOutputStream().write(71); }
                catch (Exception e) { throw new RuntimeException(e); }
            });
            echo.start();
            client.setSoTimeout(3000);
            if (client.getInputStream().read() != 71) throw new IllegalStateException("loopback");
            echo.join();
        }
        System.out.println("MD_JRE_OK " + Runtime.version() + " " + System.getProperty("os.arch")
                + " " + tls + " storage threads loopback");
    }
}
