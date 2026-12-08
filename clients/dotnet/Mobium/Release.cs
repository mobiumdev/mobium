using System;
using System.Diagnostics;
using System.IO;
using System.IO.Compression;
using System.Net.Http;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using System.Text;
using System.Text.RegularExpressions;

namespace Mobium
{
    /// <summary>
    /// The mobium binary of the release matching this client's version,
    /// downloaded on first use into the user's cache folder and checked
    /// against the release's SHA256SUMS before anything is unpacked.
    /// <c>mobium mcp</c>, the CLI and <c>mobium skill install</c> all come
    /// with it.
    /// </summary>
    /// <remarks>
    /// The cache is the one the Go and Java clients use, so they share a
    /// download.
    /// </remarks>
    public static class Release
    {
        internal static string Base = "https://github.com/mobiumdev/mobium/releases/download";

        private static readonly Regex ReleaseVersion = new Regex(@"^\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$");

        private static readonly HttpClient Http = new HttpClient { Timeout = TimeSpan.FromMinutes(5) };

        /// <summary>The release binary for this client's version and this machine.</summary>
        /// <returns>The binary's absolute path.</returns>
        /// <exception cref="MobiumException">This client is not a released package, or the download failed.</exception>
        public static string Binary() => Binary(PackageVersion(), Os(), Arch(), CacheDir());

        /// <summary>The package version, prerelease included, without build metadata.</summary>
        internal static string? PackageVersion()
        {
            var attr = typeof(Release).GetTypeInfo().Assembly.GetCustomAttribute<AssemblyInformationalVersionAttribute>();
            var v = attr?.InformationalVersion;
            if (v == null) return null;
            var plus = v.IndexOf('+');
            return plus < 0 ? v : v.Substring(0, plus);
        }

        internal static string Binary(string? version, string os, string arch, string cache)
        {
            if (version == null || !ReleaseVersion.IsMatch(version) || version.Contains("-dev") || version.Contains("SNAPSHOT"))
            {
                throw new MobiumException("this .NET client is not a released package, so there is no release binary " +
                    "to match it: put mobium on PATH or set MOBIUM_BIN_PATH (got version " + (version ?? "none") + ")");
            }
            var ext = ArchiveExt(os);
            if (arch != "amd64" && arch != "arm64")
                throw new MobiumException("mobium is released for amd64 and arm64, not " + arch);
            var tag = "v" + version;
            var name = "mobium_" + version + "_" + os + "_" + arch;
            var exe = os == "windows" ? "mobium.exe" : "mobium";
            var dir = Path.Combine(cache, "mobium", "release", tag, os + "_" + arch);
            var bin = Path.Combine(dir, exe);
            if (File.Exists(bin)) return bin;
            try
            {
                Directory.CreateDirectory(dir);
                var url = Base + "/" + tag;
                var sums = Fetch(url + "/SHA256SUMS", 1 << 20);
                var want = ChecksumFor(Encoding.UTF8.GetString(sums), name + ext);
                var archive = Fetch(url + "/" + name + ext, 512 << 20);
                string got;
                using (var sha = SHA256.Create()) got = Hex(sha.ComputeHash(archive));
                if (got != want)
                {
                    throw new MobiumException(name + ext + " does not match its checksum (sha256 " + got +
                        ", SHA256SUMS says " + want + "): nothing was unpacked");
                }
                var member = name + "/" + exe;
                var body = ext == ".zip" ? FromZip(archive, member) : FromTarGz(archive, member);
                var tmp = Path.Combine(dir, ".mobium-" + Guid.NewGuid().ToString("N"));
                try
                {
                    File.WriteAllBytes(tmp, body);
                    // The machine's, not the archive's: a test fetches another platform's.
                    if (Os() != "windows") MakeExecutable(tmp);
                    if (File.Exists(bin)) return bin;
                    File.Move(tmp, bin);
                }
                finally
                {
                    if (File.Exists(tmp)) File.Delete(tmp);
                }
                return bin;
            }
            catch (MobiumException)
            {
                throw;
            }
            catch (Exception e) when (e is IOException || e is HttpRequestException || e is UnauthorizedAccessException ||
                                      e is InvalidDataException || e is OperationCanceledException)
            {
                throw new MobiumException("cannot fetch the mobium release binary: " + e.Message);
            }
        }

        internal static string ArchiveExt(string os)
        {
            switch (os)
            {
                case "darwin":
                case "linux":
                    return ".tar.gz";
                case "windows":
                    return ".zip";
                default:
                    throw new MobiumException("mobium is released for macOS, Linux and Windows, not " + os);
            }
        }

        internal static string Os()
        {
            if (RuntimeInformation.IsOSPlatform(OSPlatform.OSX)) return "darwin";
            if (RuntimeInformation.IsOSPlatform(OSPlatform.Windows)) return "windows";
            if (RuntimeInformation.IsOSPlatform(OSPlatform.Linux)) return "linux";
            return RuntimeInformation.OSDescription;
        }

        internal static string Arch()
        {
            switch (RuntimeInformation.OSArchitecture)
            {
                case Architecture.X64: return "amd64";
                case Architecture.Arm64: return "arm64";
                default: return RuntimeInformation.OSArchitecture.ToString().ToLowerInvariant();
            }
        }

        /// <summary>Where Go's os.UserCacheDir puts it, so the clients share one download.</summary>
        internal static string CacheDir()
        {
            var home = Environment.GetFolderPath(Environment.SpecialFolder.UserProfile);
            switch (Os())
            {
                case "darwin":
                    return Path.Combine(home, "Library", "Caches");
                case "windows":
                    var local = Environment.GetEnvironmentVariable("LocalAppData");
                    if (string.IsNullOrEmpty(local)) throw new MobiumException("LocalAppData is not set: no cache folder");
                    return local!;
                default:
                    var xdg = Environment.GetEnvironmentVariable("XDG_CACHE_HOME");
                    return !string.IsNullOrEmpty(xdg) && Path.IsPathRooted(xdg) ? xdg! : Path.Combine(home, ".cache");
            }
        }

        private static byte[] Fetch(string url, int limit)
        {
            using (var resp = Http.GetAsync(url, HttpCompletionOption.ResponseHeadersRead).ConfigureAwait(false).GetAwaiter().GetResult())
            {
                if (!resp.IsSuccessStatusCode)
                    throw new IOException("download " + url + ": HTTP " + (int)resp.StatusCode);
                using (var stream = resp.Content.ReadAsStreamAsync().ConfigureAwait(false).GetAwaiter().GetResult())
                using (var buf = new MemoryStream())
                {
                    var chunk = new byte[81920];
                    int n;
                    while ((n = stream.Read(chunk, 0, chunk.Length)) > 0)
                    {
                        buf.Write(chunk, 0, n);
                        if (buf.Length > limit) throw new IOException("download " + url + ": larger than " + limit + " bytes");
                    }
                    return buf.ToArray();
                }
            }
        }

        internal static string ChecksumFor(string sums, string file)
        {
            foreach (var line in sums.Split('\n'))
            {
                var f = line.Trim().Split(new[] { ' ', '\t' }, StringSplitOptions.RemoveEmptyEntries);
                if (f.Length == 2 && f[1].TrimStart('*') == file)
                {
                    if (f[0].Length != 64) throw new MobiumException("the checksum for " + file + " is not a sha256");
                    return f[0].ToLowerInvariant();
                }
            }
            throw new MobiumException("no checksum for " + file + " in SHA256SUMS");
        }

        /// <summary>One regular file out of a gzipped tar; netstandard2.0 has no tar reader.</summary>
        internal static byte[] FromTarGz(byte[] archive, string member)
        {
            using (var gz = new GZipStream(new MemoryStream(archive), CompressionMode.Decompress))
            {
                var h = new byte[512];
                while (ReadFull(gz, h, 512) && !Zero(h))
                {
                    var name = Field(h, 0, 100);
                    if (Field(h, 257, 5) == "ustar")
                    {
                        var prefix = Field(h, 345, 155);
                        if (prefix.Length > 0) name = prefix + "/" + name;
                    }
                    var octal = Field(h, 124, 12).Trim();
                    var size = octal.Length == 0 ? 0 : Convert.ToInt64(octal, 8);
                    if (size < 0 || size > (512L << 20)) throw new InvalidDataException(name + " is " + size + " bytes");
                    var data = new byte[size];
                    if (!ReadFull(gz, data, (int)size)) throw new InvalidDataException("truncated at " + name);
                    var pad = (int)((512 - size % 512) % 512);
                    if (pad > 0 && !ReadFull(gz, new byte[pad], pad)) throw new InvalidDataException("truncated at " + name);
                    var type = h[156];
                    if ((type == (byte)'0' || type == 0) && name == member) return data;
                }
            }
            throw new InvalidDataException("no " + member + " in it");
        }

        internal static byte[] FromZip(byte[] archive, string member)
        {
            using (var zip = new ZipArchive(new MemoryStream(archive), ZipArchiveMode.Read))
            {
                var entry = zip.GetEntry(member) ?? throw new InvalidDataException("no " + member + " in it");
                using (var s = entry.Open())
                using (var buf = new MemoryStream())
                {
                    s.CopyTo(buf);
                    return buf.ToArray();
                }
            }
        }

        // netstandard2.0 has no File.SetUnixFileMode.
        private static void MakeExecutable(string path)
        {
            var p = new ProcessStartInfo("/bin/chmod") { UseShellExecute = false };
            p.Arguments = "755 " + Connection.BuildArguments(new[] { path });
            using (var proc = Process.Start(p) ?? throw new IOException("could not run /bin/chmod"))
            {
                proc.WaitForExit();
                if (proc.ExitCode != 0) throw new IOException("chmod 755 " + path + " exited " + proc.ExitCode);
            }
        }

        private static bool ReadFull(Stream s, byte[] buf, int count)
        {
            var off = 0;
            while (off < count)
            {
                var n = s.Read(buf, off, count - off);
                if (n == 0) return false;
                off += n;
            }
            return true;
        }

        private static string Field(byte[] h, int off, int len)
        {
            var end = off;
            while (end < off + len && h[end] != 0) end++;
            return Encoding.ASCII.GetString(h, off, end - off);
        }

        private static bool Zero(byte[] h)
        {
            foreach (var b in h) if (b != 0) return false;
            return true;
        }

        private static string Hex(byte[] b)
        {
            var sb = new StringBuilder(b.Length * 2);
            foreach (var x in b) sb.Append(x.ToString("x2"));
            return sb.ToString();
        }
    }
}
