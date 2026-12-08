"""Writes one npm package per platform, each carrying that platform's mobium
binary, from the archives `make dist` wrote. The mobium package lists them
as optional dependencies; npm installs only the one whose os and cpu match.

    python3 packaging/npm_platforms.py <dist dir> <version> <out>

Each lands in <out>/<os>-<cpu>/, ready for `npm pack`.
"""

from __future__ import annotations

import json
import os
import sys

from platform_wheels import archive_files

# Go's names, then npm's (process.platform and process.arch).
TARGETS = [
    ("darwin", "arm64", "darwin", "arm64"),
    ("darwin", "amd64", "darwin", "x64"),
    ("linux", "arm64", "linux", "arm64"),
    ("linux", "amd64", "linux", "x64"),
    ("windows", "arm64", "win32", "arm64"),
    ("windows", "amd64", "win32", "x64"),
]


def build(dist: str, version: str, out: str, root: str) -> None:
    for goos, goarch, os_, cpu in TARGETS:
        files = archive_files(dist, version, goos, goarch)
        exe = "mobium.exe" if goos == "windows" else "mobium"
        pkg = os.path.join(out, f"{os_}-{cpu}")
        os.makedirs(os.path.join(pkg, "bin"), exist_ok=True)
        path = os.path.join(pkg, "bin", exe)
        with open(path, "wb") as f:
            f.write(files[exe])
        os.chmod(path, 0o755)
        with open(os.path.join(pkg, "THIRD_PARTY_NOTICES.md"), "wb") as f:
            f.write(files["THIRD_PARTY_NOTICES.md"])
        for name in ("LICENSE", "NOTICE"):
            with open(os.path.join(root, name), "rb") as src, open(os.path.join(pkg, name), "wb") as dst:
                dst.write(src.read())
        name = f"@mobium/{os_}-{cpu}"
        with open(os.path.join(pkg, "README.md"), "w") as f:
            f.write(
                f"# {name}\n\nThe mobium binary for {os_} {cpu}. Install "
                "[mobium](https://www.npmjs.com/package/mobium), which depends on it.\n"
            )
        meta = {
            "name": name,
            "version": version,
            "description": f"The mobium binary for {os_} {cpu}.",
            "homepage": "https://github.com/mobiumdev/mobium",
            "repository": {"type": "git", "url": "git+https://github.com/mobiumdev/mobium.git"},
            "license": "Apache-2.0",
            "author": "Lana Begunova",
            "os": [os_],
            "cpu": [cpu],
            "files": [f"bin/{exe}", "THIRD_PARTY_NOTICES.md", "NOTICE"],
            "preferUnplugged": True,
        }
        with open(os.path.join(pkg, "package.json"), "w") as f:
            json.dump(meta, f, indent=2)
            f.write("\n")
        print(f"  {name}")


if __name__ == "__main__":
    if len(sys.argv) != 4:
        sys.exit(__doc__)
    build(*sys.argv[1:], root=os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
