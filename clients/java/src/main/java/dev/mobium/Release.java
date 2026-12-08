package dev.mobium;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.nio.file.StandardCopyOption;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.time.Duration;
import java.util.HexFormat;
import java.util.Locale;
import java.util.regex.Pattern;
import java.util.zip.GZIPInputStream;
import java.util.zip.ZipEntry;
import java.util.zip.ZipInputStream;

/**
 * The mobium binary of the release matching this client's version,
 * downloaded on first use into the user's cache folder and checked against
 * the release's SHA256SUMS before anything is unpacked. {@code mobium mcp},
 * the CLI and {@code mobium skill install} all come with it.
 *
 * <p>The cache is the one the Go client uses, so the two share a download.
 */
public final class Release {

    static String base = "https://github.com/mobiumdev/mobium/releases/download";

    private static final Pattern RELEASE = Pattern.compile("\\d+\\.\\d+\\.\\d+(-[0-9A-Za-z.]+)?");

    private Release() {}

    /**
     * The release binary for this client's version and this machine.
     *
     * @return the binary's absolute path
     * @throws MobiumException if this jar is not a released package, or the download failed
     */
    public static String binary() {
        return binary(Connection.clientVersion(), os(), arch(), cacheDir()).toString();
    }

    static Path binary(String version, String os, String arch, Path cache) {
        if (version == null || !RELEASE.matcher(version).matches() || version.contains("SNAPSHOT")) {
            throw new MobiumException("this Java client is not a released package, so there is no release binary "
                    + "to match it: put mobium on PATH or set MOBIUM_BIN_PATH (got version " + version + ")");
        }
        String ext = archiveExt(os);
        if (!arch.equals("amd64") && !arch.equals("arm64")) {
            throw new MobiumException("mobium is released for amd64 and arm64, not " + arch);
        }
        String tag = "v" + version;
        String name = "mobium_" + version + "_" + os + "_" + arch;
        String exe = os.equals("windows") ? "mobium.exe" : "mobium";
        Path dir = cache.resolve(Paths.get("mobium", "release", tag, os + "_" + arch));
        Path bin = dir.resolve(exe);
        if (Files.isRegularFile(bin)) return bin;
        try {
            Files.createDirectories(dir);
            HttpClient http = HttpClient.newBuilder()
                    .followRedirects(HttpClient.Redirect.NORMAL)
                    .connectTimeout(Duration.ofSeconds(30))
                    .build();
            String url = base + "/" + tag;
            byte[] sums = fetch(http, url + "/SHA256SUMS", 1 << 20);
            String want = checksumFor(new String(sums, StandardCharsets.UTF_8), name + ext);
            byte[] archive = fetch(http, url + "/" + name + ext, 512 << 20);
            String got = HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(archive));
            if (!got.equals(want)) {
                throw new MobiumException(name + ext + " does not match its checksum (sha256 " + got
                        + ", SHA256SUMS says " + want + "): nothing was unpacked");
            }
            String member = name + "/" + exe;
            byte[] body = ext.equals(".zip") ? fromZip(archive, member) : fromTarGz(archive, member);
            Path tmp = Files.createTempFile(dir, ".mobium-", "");
            try {
                Files.write(tmp, body);
                tmp.toFile().setExecutable(true, false);
                Files.move(tmp, bin, StandardCopyOption.REPLACE_EXISTING, StandardCopyOption.ATOMIC_MOVE);
            } finally {
                Files.deleteIfExists(tmp);
            }
            return bin;
        } catch (IOException e) {
            throw new MobiumException("cannot fetch the mobium release binary: " + e.getMessage());
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            throw new MobiumException("interrupted fetching the mobium release binary");
        } catch (NoSuchAlgorithmException e) {
            throw new MobiumException("no SHA-256 in this JVM: " + e.getMessage());
        }
    }

    static String archiveExt(String os) {
        switch (os) {
            case "darwin":
            case "linux":
                return ".tar.gz";
            case "windows":
                return ".zip";
            default:
                throw new MobiumException("mobium is released for macOS, Linux and Windows, not " + os);
        }
    }

    static String os() {
        String n = System.getProperty("os.name", "").toLowerCase(Locale.ROOT);
        if (n.startsWith("mac")) return "darwin";
        if (n.startsWith("windows")) return "windows";
        if (n.startsWith("linux")) return "linux";
        return n;
    }

    static String arch() {
        String a = System.getProperty("os.arch", "").toLowerCase(Locale.ROOT);
        if (a.equals("x86_64") || a.equals("amd64")) return "amd64";
        if (a.equals("aarch64") || a.equals("arm64")) return "arm64";
        return a;
    }

    /** Where Go's os.UserCacheDir puts it, so the clients share one download. */
    static Path cacheDir() {
        String home = System.getProperty("user.home");
        switch (os()) {
            case "darwin":
                return Paths.get(home, "Library", "Caches");
            case "windows": {
                String local = System.getenv("LocalAppData");
                if (local == null || local.isEmpty()) throw new MobiumException("LocalAppData is not set: no cache folder");
                return Paths.get(local);
            }
            default: {
                String xdg = System.getenv("XDG_CACHE_HOME");
                return xdg != null && Paths.get(xdg).isAbsolute() ? Paths.get(xdg) : Paths.get(home, ".cache");
            }
        }
    }

    private static byte[] fetch(HttpClient http, String url, int limit) throws IOException, InterruptedException {
        HttpRequest req = HttpRequest.newBuilder(URI.create(url)).timeout(Duration.ofMinutes(5)).build();
        HttpResponse<InputStream> resp = http.send(req, HttpResponse.BodyHandlers.ofInputStream());
        try (InputStream in = resp.body()) {
            if (resp.statusCode() != 200) throw new IOException("download " + url + ": HTTP " + resp.statusCode());
            byte[] body = in.readNBytes(limit + 1);
            if (body.length > limit) throw new IOException("download " + url + ": larger than " + limit + " bytes");
            return body;
        }
    }

    static String checksumFor(String sums, String file) {
        for (String line : sums.split("\n")) {
            String[] f = line.trim().split("\\s+");
            if (f.length == 2 && f[1].replaceFirst("^\\*", "").equals(file)) {
                if (f[0].length() != 64) throw new MobiumException("the checksum for " + file + " is not a sha256");
                return f[0].toLowerCase(Locale.ROOT);
            }
        }
        throw new MobiumException("no checksum for " + file + " in SHA256SUMS");
    }

    /** One regular file out of a gzipped tar; the JDK has no tar reader. */
    static byte[] fromTarGz(byte[] archive, String member) throws IOException {
        try (InputStream in = new GZIPInputStream(new ByteArrayInputStream(archive))) {
            byte[] h = new byte[512];
            while (in.readNBytes(h, 0, 512) == 512 && !zero(h)) {
                String name = field(h, 0, 100);
                if (field(h, 257, 5).equals("ustar")) {
                    String prefix = field(h, 345, 155);
                    if (!prefix.isEmpty()) name = prefix + "/" + name;
                }
                String octal = field(h, 124, 12).trim();
                long size = octal.isEmpty() ? 0 : Long.parseLong(octal, 8);
                if (size < 0 || size > (512L << 20)) throw new IOException(name + " is " + size + " bytes");
                byte[] data = in.readNBytes((int) size);
                if (data.length != size) throw new IOException("truncated at " + name);
                in.skipNBytes((512 - size % 512) % 512);
                byte type = h[156];
                if ((type == '0' || type == 0) && name.equals(member)) return data;
            }
        }
        throw new IOException("no " + member + " in it");
    }

    static byte[] fromZip(byte[] archive, String member) throws IOException {
        try (ZipInputStream zin = new ZipInputStream(new ByteArrayInputStream(archive))) {
            for (ZipEntry e; (e = zin.getNextEntry()) != null; ) {
                if (e.getName().equals(member)) return zin.readAllBytes();
            }
        }
        throw new IOException("no " + member + " in it");
    }

    private static String field(byte[] h, int off, int len) {
        int end = off;
        while (end < off + len && h[end] != 0) end++;
        return new String(h, off, end - off, StandardCharsets.US_ASCII);
    }

    private static boolean zero(byte[] h) {
        for (byte b : h) if (b != 0) return false;
        return true;
    }
}
