"""Builds one Python wheel per platform, each carrying that platform's mobium
binary, from the pure wheel and the archives `make dist` wrote.

    python3 packaging/platform_wheels.py <pure wheel> <dist dir> <version> <out>

<version> is the archives' (the tag's, without its v). The binary goes in
the wheel's .data/scripts, which pip copies unchanged into the environment's
bin (Scripts on Windows), so `pip install mobium` puts `mobium` on PATH and
the client finds it without one. The pure wheel stays as it is: pip takes it
only where no platform wheel matches, and the client then looks on PATH.

The Go binary is static (CGO_ENABLED=0), so one Linux wheel serves glibc and
musl alike. macOS 12 is the oldest Go 1.25 runs on.
"""

from __future__ import annotations

import base64
import csv
import hashlib
import io
import os
import sys
import tarfile
import zipfile

TAGS = {
    ("darwin", "arm64"): "macosx_12_0_arm64",
    ("darwin", "amd64"): "macosx_12_0_x86_64",
    ("linux", "arm64"): "manylinux_2_17_aarch64.manylinux2014_aarch64.musllinux_1_1_aarch64",
    ("linux", "amd64"): "manylinux_2_17_x86_64.manylinux2014_x86_64.musllinux_1_1_x86_64",
    ("windows", "arm64"): "win_arm64",
    ("windows", "amd64"): "win_amd64",
}

# Every zip entry gets the same time, so a rebuild is byte for byte the same.
EPOCH = (1980, 1, 1, 0, 0, 0)


def archive_files(dist: str, version: str, goos: str, goarch: str) -> dict[str, bytes]:
    """The binary and the notices it ships with, read from its release archive."""
    name = f"mobium_{version}_{goos}_{goarch}"
    exe = "mobium.exe" if goos == "windows" else "mobium"
    want = {exe, "THIRD_PARTY_NOTICES.md"}
    got: dict[str, bytes] = {}
    if goos == "windows":
        with zipfile.ZipFile(os.path.join(dist, name + ".zip")) as z:
            for base in want:
                got[base] = z.read(f"{name}/{base}")
    else:
        with tarfile.open(os.path.join(dist, name + ".tar.gz")) as t:
            for base in want:
                f = t.extractfile(f"{name}/{base}")
                if f is None:
                    sys.exit(f"{name}: {base} is not a file")
                got[base] = f.read()
    return got


def digest(data: bytes) -> str:
    return "sha256=" + base64.urlsafe_b64encode(hashlib.sha256(data).digest()).rstrip(b"=").decode()


def build(pure: str, dist: str, version: str, out: str) -> list[str]:
    base = os.path.basename(pure)
    prefix = "-py3-none-any.whl"
    if not base.endswith(prefix):
        sys.exit(f"{base} is not a pure py3-none-any wheel")
    stem = base[: -len(prefix)]  # mobium-0.1.0
    dist_info = stem + ".dist-info"
    data = stem + ".data"

    with zipfile.ZipFile(pure) as z:
        entries = {i.filename: z.read(i) for i in z.infolist()}

    written = []
    for (goos, goarch), tag in TAGS.items():
        files = dict(entries)
        extra = archive_files(dist, version, goos, goarch)
        exe = "mobium.exe" if goos == "windows" else "mobium"
        script = f"{data}/scripts/{exe}"
        files[script] = extra[exe]
        notices = f"{dist_info}/licenses/THIRD_PARTY_NOTICES.md"
        files[notices] = extra["THIRD_PARTY_NOTICES.md"]

        # The binary lands in bin, not in the package, so the wheel is no
        # longer pure: its root is platlib and it names its platforms.
        wheel = files[f"{dist_info}/WHEEL"].decode()
        lines = [ln for ln in wheel.splitlines() if not ln.startswith(("Root-Is-Purelib:", "Tag:"))]
        lines.append("Root-Is-Purelib: false")
        lines += [f"Tag: py3-none-{t}" for t in tag.split(".")]
        files[f"{dist_info}/WHEEL"] = ("\n".join(lines) + "\n").encode()

        meta = files[f"{dist_info}/METADATA"].decode()
        head, sep, body = meta.partition("\n\n")
        head += "\nLicense-File: THIRD_PARTY_NOTICES.md"
        files[f"{dist_info}/METADATA"] = (head + sep + body).encode()

        record_name = f"{dist_info}/RECORD"
        buf = io.StringIO()
        w = csv.writer(buf, lineterminator="\n")
        for name in sorted(files):
            if name != record_name:
                w.writerow([name, digest(files[name]), len(files[name])])
        w.writerow([record_name, "", ""])
        files[record_name] = buf.getvalue().encode()

        path = os.path.join(out, f"{stem}-py3-none-{tag}.whl")
        with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as z:
            # RECORD last, as the wheel spec recommends.
            for name in sorted(files, key=lambda n: (n == record_name, n)):
                info = zipfile.ZipInfo(name, EPOCH)
                info.compress_type = zipfile.ZIP_DEFLATED
                mode = 0o755 if name == script else 0o644
                info.external_attr = (0o100000 | mode) << 16
                z.writestr(info, files[name])
        written.append(path)
        print(f"  {os.path.basename(path)}")
    return written


if __name__ == "__main__":
    if len(sys.argv) != 5:
        sys.exit(__doc__)
    build(*sys.argv[1:])
