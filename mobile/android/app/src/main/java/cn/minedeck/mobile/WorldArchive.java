package cn.minedeck.mobile;

import java.io.BufferedOutputStream;
import java.io.BufferedInputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.channels.FileChannel;
import java.nio.channels.FileLock;
import java.nio.channels.OverlappingFileLockException;
import java.nio.file.FileVisitResult;
import java.nio.file.Files;
import java.nio.file.LinkOption;
import java.nio.file.Path;
import java.nio.file.SimpleFileVisitor;
import java.nio.file.StandardOpenOption;
import java.nio.file.attribute.BasicFileAttributes;
import java.util.Enumeration;
import java.util.Locale;
import java.util.zip.CRC32;
import java.util.zip.Deflater;
import java.util.zip.ZipEntry;
import java.util.zip.ZipFile;
import java.util.zip.ZipOutputStream;

/** 只复制固定的原版世界目录。写完并重新读取通过后，才可交给系统文件选择器。 */
final class WorldArchive {
    private static final int BLOCK = 128 * 1024;
    private static final LinkOption NO_LINKS = LinkOption.NOFOLLOW_LINKS;
    private final File file;
    final long size;

    private WorldArchive(File file) {
        this.file = file;
        size = file.length();
    }

    static WorldArchive pack(File server, File cache, Runnable verifying) throws IOException {
        Path base = server.toPath().toRealPath();
        Path world = base.resolve("world");
        Path level = world.resolve("level.dat");
        if (!Files.isDirectory(world, NO_LINKS) || !Files.isRegularFile(level, NO_LINKS)
                || Files.size(level) == 0) throw new IOException("No saved world");
        // 即使应用进程曾被系统终止，存活的 Java 进程仍可能持有原版的世界锁。
        Path session = world.resolve("session.lock");
        try (FileChannel channel = FileChannel.open(session, StandardOpenOption.WRITE, NO_LINKS);
             FileLock lock = channel.tryLock()) {
            if (lock == null) throw new IOException("World is open");
            File output = File.createTempFile("md-world-", ".zip", cache);
            boolean keep = false;
            try {
                int entries = write(world, output);
                verifying.run();
                verify(output, entries);
                keep = true;
                return new WorldArchive(output);
            } finally {
                if (!keep) output.delete();
            }
        } catch (OverlappingFileLockException e) {
            throw new IOException("World is open", e);
        }
    }

    private static int write(Path world, File output) throws IOException {
        byte[] block = new byte[BLOCK];
        int[] count = {0};
        try (FileOutputStream dst = new FileOutputStream(output);
             ZipOutputStream zip = new ZipOutputStream(new BufferedOutputStream(dst, BLOCK))) {
            zip.setLevel(Deflater.BEST_SPEED);
            Files.walkFileTree(world, new SimpleFileVisitor<Path>() {
                @Override public FileVisitResult visitFile(Path file, BasicFileAttributes attrs) throws IOException {
                    if (!attrs.isRegularFile() || attrs.isSymbolicLink()) {
                        throw new IOException("Unexpected world entry");
                    }
                    Path relative = world.relativize(file);
                    for (Path item : relative) {
                        String part = item.toString();
                        if (part.equals("..") || part.indexOf('\\') >= 0 || part.indexOf(':') >= 0) {
                            throw new IOException("Invalid world entry");
                        }
                    }
                    String name = file.getFileName().toString().toLowerCase(Locale.ROOT);
                    if (name.equals("session.lock") || name.equals("eula.txt") || name.equals("server.properties")
                            || name.endsWith(".tmp") || name.endsWith(".jar") || name.endsWith(".log")) {
                        return FileVisitResult.CONTINUE;
                    }
                    ZipEntry entry = new ZipEntry("world/" + relative.toString().replace(File.separatorChar, '/'));
                    entry.setTime(attrs.lastModifiedTime().toMillis());
                    zip.putNextEntry(entry);
                    try (InputStream src = Files.newInputStream(file, NO_LINKS)) {
                        if (copy(src, zip, block) != attrs.size()) throw new IOException("World changed");
                    }
                    zip.closeEntry();
                    count[0]++;
                    return FileVisitResult.CONTINUE;
                }
            });
            zip.finish();
            zip.flush();
            dst.getFD().sync();
        }
        return count[0];
    }

    private static void verify(File output, int count) throws IOException {
        byte[] block = new byte[BLOCK];
        try (ZipFile archive = new ZipFile(output)) {
            if (archive.size() != count || archive.getEntry("world/level.dat") == null) {
                throw new IOException("Incomplete archive");
            }
            CRC32 checksum = new CRC32();
            Enumeration<? extends ZipEntry> entries = archive.entries();
            while (entries.hasMoreElements()) {
                ZipEntry entry = entries.nextElement();
                long size = 0;
                checksum.reset();
                try (InputStream input = archive.getInputStream(entry)) {
                    int n;
                    while ((n = input.read(block)) != -1) {
                        checksum.update(block, 0, n);
                        size += n;
                    }
                }
                if (size != entry.getSize() || checksum.getValue() != entry.getCrc()) {
                    throw new IOException("Archive verification failed");
                }
            }
        }
    }

    private static long copy(InputStream src, OutputStream dst, byte[] block) throws IOException {
        int n;
        long total = 0;
        while ((n = src.read(block)) != -1) {
            dst.write(block, 0, n);
            total += n;
        }
        return total;
    }

    boolean available() {
        return file.isFile() && size > 0 && file.length() == size;
    }

    void writeTo(OutputStream target) throws IOException {
        try (OutputStream out = new BufferedOutputStream(target, BLOCK);
             InputStream source = Files.newInputStream(file.toPath(), NO_LINKS)) {
            if (!available() || copy(source, out, new byte[BLOCK]) != size) {
                throw new IOException("Incomplete copy");
            }
            out.flush();
        }
    }

    // 部分文档提供方的 SIZE 由索引异步更新。元数据不一致时，以写入后实际读到的字节为准。
    void verifyCopy(InputStream candidate) throws IOException {
        try (InputStream saved = new BufferedInputStream(candidate, BLOCK);
             InputStream source = Files.newInputStream(file.toPath(), NO_LINKS)) {
            byte[] expected = new byte[BLOCK];
            byte[] actual = new byte[BLOCK];
            long checked = 0;
            int n;
            while ((n = source.read(expected)) != -1) {
                int offset = 0;
                while (offset < n) {
                    int got = saved.read(actual, offset, n - offset);
                    if (got <= 0) throw new IOException("Short document");
                    offset += got;
                }
                for (int i = 0; i < n; i++) {
                    if (actual[i] != expected[i]) throw new IOException("Document differs");
                }
                checked += n;
            }
            if (checked != size || saved.read() != -1) throw new IOException("Unexpected document length");
        }
    }

    void discard() {
        file.delete();
    }
}
