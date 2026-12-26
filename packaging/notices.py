"""Holds THIRD_PARTY_NOTICES.md to the Go modules the released binaries link.

    python3 packaging/notices.py         # fail if a module or version is missing or stale
    python3 packaging/notices.py add     # write the missing and stale ones from the module cache

Every linked module needs a row in the table and a section with its license
in full, at the version go.mod selects.
"""

import os
import pathlib
import re
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
FILE = ROOT / "THIRD_PARTY_NOTICES.md"
SYSTEMS = {"darwin": "macOS", "linux": "Linux", "windows": "Windows"}
ROW = re.compile(r"^\| \[(\S+)\]\([^)]*\) \| (v\S+) \| [^|]+ \| ([^|]+) \|$", re.M)
SECTION = re.compile(r"^## (\S+) (v\S+)$", re.M)
LICENSE_FILE = re.compile(r"(LICEN[CS]E|COPYING|NOTICE)(\.\w+)?$", re.I)


def linked():
    """{module: (version, where it is linked, its folder)}, over the released systems."""
    found = {}
    for goos, name in SYSTEMS.items():
        out = subprocess.run(
            ["go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}", "./cmd/mobium"],
            cwd=ROOT, env={**os.environ, "GOOS": goos, "CGO_ENABLED": "0"},
            check=True, capture_output=True, text=True).stdout
        for line in set(filter(None, out.splitlines())):
            path, version, folder = line.split("\t")
            found.setdefault(path, (version, [], folder))[1].append(name)
    if not found:
        sys.exit("go list named no modules: nothing was checked")
    return {p: (v, "all" if len(on) == len(SYSTEMS) else on, d) for p, (v, on, d) in found.items()}


def spans(text):
    marks = list(SECTION.finditer(text))
    for m, after in zip(marks, marks[1:] + [None]):
        yield m[1], m[2], m.start(), after.start() if after else len(text)


def licenses(path, folder):
    files = sorted(f for f in pathlib.Path(folder).iterdir() if LICENSE_FILE.fullmatch(f.name))
    if not files:
        sys.exit(f"{path} carries no license file; add it by hand")
    return [(f.name, f.read_text().strip("\n")) for f in files]


def problems(text, mods):
    rows = {m[1]: (m[2], m[3]) for m in ROW.finditer(text)}
    sections = {path: (version, text[start:end]) for path, version, start, end in spans(text)}
    for path, (version, on, folder) in sorted(mods.items()):
        if path not in rows or path not in sections:
            yield f"{path} {version} is linked and has no notice"
            continue
        if rows[path][0] != version or sections[path][0] != version:
            yield f"{path} is linked at {version}; its notice says {rows[path][0]} and {sections[path][0]}"
        for name, body in licenses(path, folder):
            if body not in sections[path][1]:
                yield f"{path}'s notice does not hold its {name} in full"
        said = rows[path][1]
        if (said == "all") != (on == "all") or (on != "all" and set(said.split(", ")) != set(on)):
            yield f"{path} is linked on {on if on == 'all' else ', '.join(on)}; its notice says {said}"
    for path in sorted((set(rows) | set(sections)) - set(mods)):
        yield f"{path} has a notice and is not linked"


def kind(text):
    names = [name for name, mark in (
        ("Apache-2.0", "Apache License"),
        ("MIT", "Permission is hereby granted, free of charge"),
        ("BSD-3-Clause", "Neither the name"),
    ) if mark in text]
    if "Redistribution and use" in text and "BSD-3-Clause" not in names:
        names.append("BSD-2-Clause")
    if not names:
        sys.exit("unrecognized license; add this module by hand:\n" + text[:400])
    return " and ".join(names)


def add(text, mods):
    for path, (version, on, folder) in sorted(mods.items()):
        if not any(p.startswith((path + " ", path + "'")) for p in problems(text, {path: mods[path]})):
            continue
        body = [b for _, b in licenses(path, folder)]
        license = kind("\n".join(body))
        row = f"| [{path}](https://pkg.go.dev/{path}) | {version} | {license} | {on if on == 'all' else ', '.join(on)} |"
        section = f"## {path} {version}\n\nLicense: {license}\n" + "".join(f"\n```text\n{b}\n```\n" for b in body)
        old = next((m for m in ROW.finditer(text) if m[1] == path), None)
        at = list(ROW.finditer(text))[-1].end()
        text = text[:old.start()] + row + text[old.end():] if old else text[:at] + "\n" + row + text[at:]
        span = next(((a, b) for p, _, a, b in spans(text) if p == path), None)
        if span:
            text = text[:span[0]] + section + ("\n" if text[span[1]:] else "") + text[span[1]:]
        else:
            text = text.rstrip("\n") + "\n\n" + section
    return text


if __name__ == "__main__":
    mods, text = linked(), FILE.read_text()
    if sys.argv[1:] == ["add"]:
        text = add(text, mods)
        FILE.write_text(text)
    bad = list(problems(text, mods))
    if bad:
        bad.append("python3 packaging/notices.py add writes what is missing or stale; read the diff")
    print("\n".join(bad) if bad else f"third-party notices match the {len(mods)} linked modules")
    sys.exit(bool(bad))
