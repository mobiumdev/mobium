using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.IO.Compression;
using System.Linq;
using System.Net;
using System.Net.Sockets;
using System.Security.Cryptography;
using System.Text;
using System.Threading;
using Mobium;

namespace Mobium.Tests
{
    /// <summary>Release.Binary against a local server laid out as GitHub lays out a release.</summary>
    internal static class ReleaseTests
    {
        private static Action<string, object?, object?> _eq = null!;
        private static Action<string, bool> _yes = null!;

        internal static void Run(Action<string, object?, object?> eq, Action<string, bool> yes)
        {
            _eq = eq;
            _yes = yes;
            DownloadsChecksAndCaches("darwin", "arm64");
            DownloadsChecksAndCaches("windows", "amd64");
            RefusesAnArchiveThatDoesNotMatchItsChecksum();
            RefusesAnArchiveWithNoChecksum();
            NeedsAReleaseVersion();
            FollowsTheRedirectGitHubAnswersWith();
            FromGitHub();
        }

        private sealed class Server : IDisposable
        {
            private readonly HttpListener _http = new HttpListener();
            private readonly Thread _loop;
            internal readonly Dictionary<string, byte[]> Files = new Dictionary<string, byte[]>();
            internal int Requests;
            internal readonly string Url;

            internal Server()
            {
                var probe = new TcpListener(IPAddress.Loopback, 0);
                probe.Start();
                var port = ((IPEndPoint)probe.LocalEndpoint).Port;
                probe.Stop();
                Url = "http://127.0.0.1:" + port;
                _http.Prefixes.Add(Url + "/");
                _http.Start();
                _loop = new Thread(Serve) { IsBackground = true };
                _loop.Start();
            }

            private void Serve()
            {
                while (_http.IsListening)
                {
                    HttpListenerContext ctx;
                    try { ctx = _http.GetContext(); }
                    catch (HttpListenerException) { return; }
                    catch (ObjectDisposedException) { return; }
                    Interlocked.Increment(ref Requests);
                    var path = ctx.Request.Url!.AbsolutePath;
                    if (path.StartsWith("/moved/", StringComparison.Ordinal))
                    {
                        ctx.Response.StatusCode = 302;
                        ctx.Response.RedirectLocation = path.Substring("/moved".Length);
                    }
                    else if (Files.TryGetValue(path, out var body))
                    {
                        ctx.Response.ContentLength64 = body.Length;
                        ctx.Response.OutputStream.Write(body, 0, body.Length);
                    }
                    else
                    {
                        ctx.Response.StatusCode = 404;
                    }
                    ctx.Response.Close();
                }
            }

            public void Dispose()
            {
                _http.Stop();
                _http.Close();
            }
        }

        private static Server Serve(string os, string arch, byte[] body, Func<string, string, string>? sums)
        {
            var s = new Server();
            var ext = Release.ArchiveExt(os);
            var name = "mobium_0.9.0_" + os + "_" + arch;
            var archive = ext == ".zip" ? Zip(name + "/mobium.exe", body) : TarGz(name + "/mobium", body);
            var line = sums == null ? Sha(archive) + "  " + name + ext + "\n" : sums(name + ext, Sha(archive));
            s.Files["/v0.9.0/" + name + ext] = archive;
            s.Files["/v0.9.0/SHA256SUMS"] = Encoding.UTF8.GetBytes(
                "0000000000000000000000000000000000000000000000000000000000000000  other.tar.gz\n" + line);
            Release.Base = s.Url;
            return s;
        }

        private static string TempDir()
        {
            var d = Path.Combine(Path.GetTempPath(), "mobium-cache-" + Guid.NewGuid().ToString("N"));
            Directory.CreateDirectory(d);
            return d;
        }

        private static void DownloadsChecksAndCaches(string os, string arch)
        {
            var body = Encoding.UTF8.GetBytes("binary for " + os);
            var cache = TempDir();
            using (var s = Serve(os, arch, body, null))
            {
                var bin = Release.Binary("0.9.0", os, arch, cache);
                _eq("release " + os + ": the binary unpacked", "binary for " + os, File.ReadAllText(bin));
                _eq("release " + os + ": named for the platform", os == "windows" ? "mobium.exe" : "mobium", Path.GetFileName(bin));
                _yes("release " + os + ": kept per version and platform", bin.Contains(Path.Combine("v0.9.0", os + "_" + arch)));
                if (os != "windows" && !OperatingSystem.IsWindows())
                    _yes("release " + os + ": executable", (File.GetUnixFileMode(bin) & UnixFileMode.UserExecute) != 0);
                _eq("release " + os + ": first use asks for SHA256SUMS and the archive", 2, s.Requests);
                _eq("release " + os + ": second use is the cache", bin, Release.Binary("0.9.0", os, arch, cache));
                _eq("release " + os + ": second use downloads nothing", 2, s.Requests);
            }
        }

        private static void RefusesAnArchiveThatDoesNotMatchItsChecksum()
        {
            var cache = TempDir();
            using (var s = Serve("linux", "arm64", Encoding.UTF8.GetBytes("planted"),
                       (asset, _) => Sha(Encoding.UTF8.GetBytes("something else")) + "  " + asset + "\n"))
            {
                var msg = Refusal(() => Release.Binary("0.9.0", "linux", "arm64", cache));
                _yes("release: a mismatched archive is refused (" + msg + ")", msg.Contains("does not match its checksum"));
                _eq("release: the mismatch was found after downloading both", 2, s.Requests);
                var dir = Path.Combine(cache, "mobium", "release", "v0.9.0", "linux_arm64");
                _eq("release: a refused archive leaves nothing", 0, Directory.GetFileSystemEntries(dir).Length);
            }
        }

        private static void RefusesAnArchiveWithNoChecksum()
        {
            var cache = TempDir();
            using (var s = Serve("darwin", "amd64", new byte[] { 1 }, (_, _) => ""))
            {
                var msg = Refusal(() => Release.Binary("0.9.0", "darwin", "amd64", cache));
                _yes("release: an archive with no checksum is refused (" + msg + ")",
                    msg.Contains("no checksum for mobium_0.9.0_darwin_amd64.tar.gz"));
                _eq("release: with no checksum the archive is never downloaded", 1, s.Requests);
            }
        }

        private static void NeedsAReleaseVersion()
        {
            var cache = TempDir();
            using (var s = Serve("darwin", "arm64", new byte[] { 1 }, null))
            {
                foreach (var v in new[] { null, "0.1.0-dev", "0.1.0-SNAPSHOT", "not a version" })
                {
                    var msg = Refusal(() => Release.Binary(v, "darwin", "arm64", cache));
                    _yes("release: version " + (v ?? "none") + " is refused naming MOBIUM_BIN_PATH", msg.Contains("MOBIUM_BIN_PATH"));
                }
                _eq("release: no version looked for", 0, s.Requests);
                _eq("release: this tree's package is not a release", "0.1.0-dev", Release.PackageVersion());
            }
        }

        private static void FollowsTheRedirectGitHubAnswersWith()
        {
            var cache = TempDir();
            using (var s = Serve("linux", "amd64", Encoding.UTF8.GetBytes("moved"), null))
            {
                Release.Base = s.Url + "/moved";
                var bin = Release.Binary("0.9.0", "linux", "amd64", cache);
                _eq("release: fetched through a redirect", "moved", File.ReadAllText(bin));
            }
        }

        /// <summary>A published release, downloaded and run: MOBIUM_NETWORK_TESTS=1, MOBIUM_RELEASE (default 0.2.0-rc1).</summary>
        private static void FromGitHub()
        {
            if (Environment.GetEnvironmentVariable("MOBIUM_NETWORK_TESTS") != "1") return;
            var version = Environment.GetEnvironmentVariable("MOBIUM_RELEASE") ?? "0.2.0-rc1";
            Release.Base = "https://github.com/mobiumdev/mobium/releases/download";
            var bin = Release.Binary(version, Release.Os(), Release.Arch(), TempDir());
            var p = Process.Start(new ProcessStartInfo(bin, "--version") { RedirectStandardOutput = true, UseShellExecute = false })!;
            var output = p.StandardOutput.ReadToEnd();
            p.WaitForExit();
            _yes("release from GitHub runs and says " + version + ": " + output.Trim(), output.Contains(version));
        }

        private static string Refusal(Action a)
        {
            try { a(); }
            catch (MobiumException e) { return e.Message; }
            return "(no refusal)";
        }

        private static string Sha(byte[] b) => Convert.ToHexString(SHA256.HashData(b)).ToLowerInvariant();

        private static byte[] Zip(string name, byte[] body)
        {
            var buf = new MemoryStream();
            using (var z = new ZipArchive(buf, ZipArchiveMode.Create, leaveOpen: true))
            using (var e = z.CreateEntry(name).Open())
                e.Write(body, 0, body.Length);
            return buf.ToArray();
        }

        /// <summary>A gzipped ustar archive: the folder, then the file, as the release's are.</summary>
        private static byte[] TarGz(string name, byte[] body)
        {
            var buf = new MemoryStream();
            using (var gz = new GZipStream(buf, CompressionLevel.Fastest, leaveOpen: true))
            {
                gz.Write(Header(name.Substring(0, name.IndexOf('/') + 1), 0, '5'));
                gz.Write(Header(name, body.Length, '0'));
                gz.Write(body);
                gz.Write(new byte[(512 - body.Length % 512) % 512]);
                gz.Write(new byte[1024]);
            }
            return buf.ToArray();
        }

        private static byte[] Header(string name, int size, char type)
        {
            var h = new byte[512];
            Put(h, 0, name);
            Put(h, 100, "0000755");
            Put(h, 124, Convert.ToString(size, 8).PadLeft(11, '0'));
            Put(h, 136, "00000000000");
            h[156] = (byte)type;
            Put(h, 257, "ustar");
            Put(h, 263, "00");
            for (var i = 148; i < 156; i++) h[i] = (byte)' ';
            var sum = h.Sum(b => b);
            Put(h, 148, Convert.ToString(sum, 8).PadLeft(6, '0'));
            h[154] = 0;
            return h;
        }

        private static void Put(byte[] h, int off, string s)
        {
            var b = Encoding.ASCII.GetBytes(s);
            Array.Copy(b, 0, h, off, b.Length);
        }
    }
}
