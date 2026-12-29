package cn.minedeck.mobile;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.OutputStream;
import java.nio.channels.FileChannel;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardOpenOption;
import java.util.Arrays;
import java.util.HashSet;
import java.util.Set;
import java.util.zip.ZipEntry;
import java.util.zip.ZipInputStream;

/** 只生成临时测试世界，可直接使用 JDK 17 运行，无需 Android 或游戏文件。 */
public final class WorldArchiveTest {
    interface Action { void run() throws Exception; }

    private static void rejected(String name, Action action) throws Exception {
        try { action.run(); }
        catch (IOException expected) { return; }
        throw new AssertionError(name + " was accepted");
    }

    private static void check(boolean ok, String message) {
        if (!ok) throw new AssertionError(message);
    }

    private static Path writeText(Path file, String value) throws IOException {
        return Files.write(file, value.getBytes(java.nio.charset.StandardCharsets.UTF_8));
    }

    private static String readText(Path file) throws IOException {
        return new String(Files.readAllBytes(file), java.nio.charset.StandardCharsets.UTF_8);
    }

    public static void main(String[] args) throws Exception {
        Path temp = Files.createTempDirectory("md-archive-test-");
        try { test(temp); }
        catch (Throwable e) { e.printStackTrace(); throw e; }
        finally {
            try (var files = Files.walk(temp)) {
                for (Path file : files.sorted(java.util.Comparator.reverseOrder()).collect(java.util.stream.Collectors.toList())) {
                    Files.deleteIfExists(file);
                }
            }
        }
    }

    private static void test(Path temp) throws Exception {
        var cache = Files.createDirectory(temp.resolve("cache")).toFile();
        Path server = Files.createDirectory(temp.resolve("server"));
        Path world = Files.createDirectory(server.resolve("world"));
        Path session = Files.createFile(world.resolve("session.lock"));
        Path outside = writeText(server.resolve("server.properties"), "separate");
        writeText(server.resolve("eula.txt"), "unavailable");
        rejected("missing save", () -> WorldArchive.pack(server.toFile(), cache, () -> {}));
        byte[] large = new byte[500000];
        new java.util.Random(74).nextBytes(large);
        Path level = Files.write(world.resolve("level.dat"), large);
        Path user = writeText(Files.createDirectory(world.resolve("playerdata")).resolve("test.dat"), "demo");
        writeText(Files.createDirectories(world.resolve("DIM-1/region")).resolve("r.0.1.mca"), "nether");
        writeText(Files.createDirectories(world.resolve("DIM1/region")).resolve("r.0.0.mca"), "end");
        writeText(world.resolve("测试.txt"), "example");
        for (String excluded : Set.of("eula.txt", "test.tmp", "server.properties", "server.jar", "game.log")) {
            writeText(world.resolve(excluded), "never export");
        }
        try (var channel = FileChannel.open(session, StandardOpenOption.WRITE);
             var lock = channel.lock()) {
            check(lock.isValid(), "test lock");
            rejected("active world", () -> WorldArchive.pack(server.toFile(), cache, () -> {}));
        }
        Path link = world.resolve("other.dat");
        boolean symlink = false;
        try { Files.createSymbolicLink(link, outside); symlink = true; }
        catch (UnsupportedOperationException | IOException e) { System.out.println("SKIP symlink: " + e.getMessage()); }
        if (symlink) {
            rejected("link out of world", () -> WorldArchive.pack(server.toFile(), cache, () -> {}));
            Files.delete(link);
            System.out.println("PASS link rejection");
        }
        try {
            WorldArchive.pack(server.toFile(), cache, () -> { throw new IllegalStateException("cancel"); });
            throw new AssertionError("interrupted pack");
        } catch (IllegalStateException expected) { check(cache.list().length == 0, "partial cache remains"); }
        var item = WorldArchive.pack(server.toFile(), cache, () -> {});
        check(item.available(), "archive missing");
        rejected("write fail", () -> item.writeTo(new OutputStream() {
            public void write(int b) throws IOException { throw new IOException("full"); }
        }));
        rejected("flush fail", () -> item.writeTo(new ByteArrayOutputStream() {
            public void flush() throws IOException { throw new IOException("offline"); }
        }));
        check(item.available(), "retry copy unavailable");
        ByteArrayOutputStream output = new ByteArrayOutputStream();
        item.writeTo(output);
        check(output.size() == item.size, "size");
        byte[] copy = output.toByteArray();
        item.verifyCopy(new ByteArrayInputStream(copy));
        rejected("short destination", () -> item.verifyCopy(new ByteArrayInputStream(copy, 0, copy.length - 1)));
        rejected("long destination", () -> item.verifyCopy(new ByteArrayInputStream(Arrays.copyOf(copy, copy.length + 1))));
        copy[copy.length / 2] ^= 1;
        rejected("corrupted destination", () -> item.verifyCopy(new ByteArrayInputStream(copy)));
        Set<String> entries = new HashSet<>();
        try (var zip = new ZipInputStream(new ByteArrayInputStream(output.toByteArray()))) {
            for (ZipEntry e; (e = zip.getNextEntry()) != null;) {
                check(entries.add(e.getName()), "duplicate entry");
                Path source = server.resolve(e.getName()).normalize();
                check(source.startsWith(world), "outside world");
                check(Arrays.equals(Files.readAllBytes(source), zip.readAllBytes()), "data changed");
            }
        }
        check(entries.equals(Set.of("world/level.dat", "world/测试.txt", "world/playerdata/test.dat",
            "world/DIM-1/region/r.0.1.mca", "world/DIM1/region/r.0.0.mca")), "unexpected entry " + entries);
        item.discard();
        check(!item.available() && cache.list().length == 0, "cached ZIP was not removed");
        check(Arrays.equals(Files.readAllBytes(level), large) && readText(user).equals("demo"), "original changed");
        check(readText(outside).equals("separate"), "sibling changed");
        System.out.println("PASS missing world, lock, interruption, I/O failure, retry, ZIP, dimensions, player data, exclusions, cleanup");
    }
}
