package dev.mobium;

import com.sun.net.httpserver.HttpServer;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.security.MessageDigest;
import java.util.HashMap;
import java.util.HexFormat;
import java.util.Map;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.zip.GZIPOutputStream;
import java.util.zip.ZipEntry;
import java.util.zip.ZipOutputStream;

/** Release.binary against a local server laid out as GitHub lays out a release. */
final class ReleaseTests {

    interface Eq { void eq(String what, Object want, Object got); }
    interface Yes { void yes(String what, boolean condition); }

    private static Eq eqTo;
    private static Yes yesTo;

    private static void eq(String what, Object want, Object got) {
        eqTo.eq(what, want, got);
    }

    private static void yes(String what, boolean condition) {
        yesTo.yes(what, condition);
    }

    static void run(Eq e, Yes y) {
        eqTo = e;
        yesTo = y;
        try {
            downloadsChecksAndCaches("darwin", "arm64");
            downloadsChecksAndCaches("windows", "amd64");
            refusesAnArchiveThatDoesNotMatchItsChecksum();
            refusesAnArchiveWithNoChecksum();
            needsAReleaseVersion();
            followsTheRedirectGitHubAnswersWith();
            fromGitHub();
        } catch (Exception ex) {
            throw new AssertionError(ex);
        }
    }

    private static final class Server implements AutoCloseable {
        final HttpServer http;
        final Map<String, byte[]> files = new HashMap<>();
        final AtomicInteger requests = new AtomicInteger();

        Server() throws IOException {
            http = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
            http.createContext("/", ex -> {
                requests.incrementAndGet();
                String path = ex.getRequestURI().getPath();
                if (path.startsWith("/moved/")) {
                    ex.getResponseHeaders().add("Location", path.substring("/moved".length()));
                    ex.sendResponseHeaders(302, -1);
                    ex.close();
                    return;
                }
                byte[] body = files.get(path);
                if (body == null) {
                    ex.sendResponseHeaders(404, -1);
                } else {
                    ex.sendResponseHeaders(200, body.length);
                    try (OutputStream out = ex.getResponseBody()) {
                        out.write(body);
                    }
                }
                ex.close();
            });
            http.start();
        }

        String url() {
            return "http://127.0.0.1:" + http.getAddress().getPort();
        }

        @Override
        public void close() {
            http.stop(0);
        }
    }

    /** Serves release v0.9.0 for os/arch whose binary is body; sums maps (asset, sha) to SHA256SUMS. */
    private static Server serve(String os, String arch, byte[] body, java.util.function.BiFunction<String, String, String> sums)
            throws Exception {
        Server s = new Server();
        String ext = Release.archiveExt(os);
        String name = "mobium_0.9.0_" + os + "_" + arch;
        byte[] archive = ext.equals(".zip") ? zip(name + "/mobium.exe", body) : tarGz(name + "/mobium", body);
        String line = sums == null ? sha(archive) + "  " + name + ext + "\n" : sums.apply(name + ext, sha(archive));
        s.files.put("/v0.9.0/" + name + ext, archive);
        s.files.put("/v0.9.0/SHA256SUMS",
                ("0000000000000000000000000000000000000000000000000000000000000000  other.tar.gz\n" + line)
                        .getBytes(StandardCharsets.UTF_8));
        Release.base = s.url();
        return s;
    }

    static void downloadsChecksAndCaches(String os, String arch) throws Exception {
        byte[] body = ("binary for " + os).getBytes(StandardCharsets.UTF_8);
        Path cache = Files.createTempDirectory("mobium-cache");
        try (Server s = serve(os, arch, body, null)) {
            Path bin = Release.binary("0.9.0", os, arch, cache);
            eq("release " + os + ": the binary unpacked", new String(body, StandardCharsets.UTF_8),
                    new String(Files.readAllBytes(bin), StandardCharsets.UTF_8));
            eq("release " + os + ": named for the platform", os.equals("windows") ? "mobium.exe" : "mobium",
                    bin.getFileName().toString());
            yes("release " + os + ": kept per version and platform",
                    bin.toString().contains(Path.of("v0.9.0", os + "_" + arch).toString()));
            yes("release " + os + ": executable", Files.isExecutable(bin) || os.equals("windows"));
            eq("release " + os + ": first use asks for SHA256SUMS and the archive", 2, s.requests.get());
            Path again = Release.binary("0.9.0", os, arch, cache);
            eq("release " + os + ": second use is the cache", bin, again);
            eq("release " + os + ": second use downloads nothing", 2, s.requests.get());
        }
    }

    static void refusesAnArchiveThatDoesNotMatchItsChecksum() throws Exception {
        Path cache = Files.createTempDirectory("mobium-cache");
        try (Server s = serve("linux", "arm64", "planted".getBytes(StandardCharsets.UTF_8),
                (asset, sum) -> sha("something else".getBytes(StandardCharsets.UTF_8)) + "  " + asset + "\n")) {
            String msg = refusal(() -> Release.binary("0.9.0", "linux", "arm64", cache));
            yes("release: a mismatched archive is refused (" + msg + ")", msg.contains("does not match its checksum"));
            eq("release: the mismatch was found after downloading both", 2, s.requests.get());
            Path dir = cache.resolve(Path.of("mobium", "release", "v0.9.0", "linux_arm64"));
            try (var left = Files.list(dir)) {
                eq("release: a refused archive leaves nothing", 0L, left.count());
            }
        }
    }

    static void refusesAnArchiveWithNoChecksum() throws Exception {
        Path cache = Files.createTempDirectory("mobium-cache");
        try (Server s = serve("darwin", "amd64", new byte[] { 1 }, (asset, sum) -> "")) {
            String msg = refusal(() -> Release.binary("0.9.0", "darwin", "amd64", cache));
            yes("release: an archive with no checksum is refused (" + msg + ")",
                    msg.contains("no checksum for mobium_0.9.0_darwin_amd64.tar.gz"));
            eq("release: with no checksum the archive is never downloaded", 1, s.requests.get());
        }
    }

    static void needsAReleaseVersion() throws Exception {
        Path cache = Files.createTempDirectory("mobium-cache");
        try (Server s = serve("darwin", "arm64", new byte[] { 1 }, null)) {
            for (String v : new String[] { null, "unpackaged", "0.1.0-SNAPSHOT", "0.0.0.dev3" }) {
                String msg = refusal(() -> Release.binary(v, "darwin", "arm64", cache));
                yes("release: version " + v + " is refused naming MOBIUM_BIN_PATH", msg.contains("MOBIUM_BIN_PATH"));
            }
            eq("release: no version looked for", 0, s.requests.get());
        }
    }

    static void followsTheRedirectGitHubAnswersWith() throws Exception {
        Path cache = Files.createTempDirectory("mobium-cache");
        try (Server s = serve("linux", "amd64", "moved".getBytes(StandardCharsets.UTF_8), null)) {
            Release.base = s.url() + "/moved";
            Path bin = Release.binary("0.9.0", "linux", "amd64", cache);
            eq("release: fetched through a redirect", "moved", Files.readString(bin));
        }
    }

    /** A published release, downloaded and run: MOBIUM_NETWORK_TESTS=1, MOBIUM_RELEASE (default 0.2.0-rc1). */
    static void fromGitHub() throws Exception {
        if (!"1".equals(System.getenv("MOBIUM_NETWORK_TESTS"))) return;
        String version = System.getenv().getOrDefault("MOBIUM_RELEASE", "0.2.0-rc1");
        Release.base = "https://github.com/mobiumdev/mobium/releases/download";
        Path bin = Release.binary(version, Release.os(), Release.arch(), Files.createTempDirectory("mobium-cache"));
        Process p = new ProcessBuilder(bin.toString(), "--version").redirectErrorStream(true).start();
        String out = new String(p.getInputStream().readAllBytes(), StandardCharsets.UTF_8);
        p.waitFor(30, TimeUnit.SECONDS);
        yes("release from GitHub runs and says " + version + ": " + out.trim(), out.contains(version));
    }

    private static String refusal(Runnable r) {
        try {
            r.run();
        } catch (MobiumException e) {
            return e.getMessage();
        }
        return "(no refusal)";
    }

    private static String sha(byte[] b) {
        try {
            return HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(b));
        } catch (Exception e) {
            throw new AssertionError(e);
        }
    }

    private static byte[] zip(String name, byte[] body) throws IOException {
        ByteArrayOutputStream buf = new ByteArrayOutputStream();
        try (ZipOutputStream z = new ZipOutputStream(buf)) {
            z.putNextEntry(new ZipEntry(name));
            z.write(body);
            z.closeEntry();
        }
        return buf.toByteArray();
    }

    /** A gzipped ustar archive: the folder, then the file, as the release's are. */
    private static byte[] tarGz(String name, byte[] body) throws IOException {
        ByteArrayOutputStream buf = new ByteArrayOutputStream();
        try (GZIPOutputStream gz = new GZIPOutputStream(buf)) {
            gz.write(header(name.substring(0, name.indexOf('/') + 1), 0, '5'));
            gz.write(header(name, body.length, '0'));
            gz.write(body);
            gz.write(new byte[(512 - body.length % 512) % 512]);
            gz.write(new byte[1024]);
        }
        return buf.toByteArray();
    }

    private static byte[] header(String name, int size, char type) {
        byte[] h = new byte[512];
        put(h, 0, name);
        put(h, 100, "0000755");
        put(h, 124, String.format("%011o", size));
        put(h, 136, "00000000000");
        h[156] = (byte) type;
        put(h, 257, "ustar");
        put(h, 263, "00");
        for (int i = 148; i < 156; i++) h[i] = ' ';
        int sum = 0;
        for (byte b : h) sum += b & 0xff;
        put(h, 148, String.format("%06o", sum));
        h[154] = 0;
        return h;
    }

    private static void put(byte[] h, int off, String s) {
        byte[] b = s.getBytes(StandardCharsets.US_ASCII);
        System.arraycopy(b, 0, h, off, b.length);
    }
}
