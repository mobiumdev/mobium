"""Builds the per-client quick-start pages from their examples.

    python3 docs/quickstart/build.py          # write the pages
    python3 docs/quickstart/build.py --check  # fail if a page is out of date

Each page embeds its example file and the output that example printed on a
real Android emulator and a real iOS simulator (docs/quickstart/output/), so a
page cannot show code that is not the code that ran, or output it did not
print. make quickstart writes them; make docs-check runs --check. When an
example changes, run it on both platforms, save what it printed into
output/<client>-<platform>.txt, and rebuild.
"""

import pathlib
import sys

HERE = pathlib.Path(__file__).resolve().parent

# The latest final release, as pip and npm install, so the client matches the
# binary; no version is named, so the page does not go stale.
CLONE = ("git clone https://github.com/mobiumdev/mobium.git ~/mobium\n"
         "git -C ~/mobium checkout \"$(git -C ~/mobium describe --tags --abbrev=0 --match 'v*' --exclude '*-rc*')\"")

CLIENTS = [
    {
        "slug": "cli", "name": "Command line", "file": "cli/quickstart.sh", "lang": "sh",
        "needs": "Nothing beyond `mobium` itself on your `PATH`.",
        "install": None,
        "run": {"dir": "", "cmd": "MOBIUM_PLATFORM={p} sh quickstart.sh"},
        "start": "`mobium session start --platform android --app com.android.settings`",
        "quit": "`mobium session end`",
        "notes": [
            "Every command after `session start` uses that session, so none of them "
            "needs `--driver`. With more than one device attached, pass the same "
            "`--device` to each.",
            "`mobium session status` lists the sessions open. `mobium daemon stop` "
            "ends all of them at once.",
        ],
    },
    {
        "slug": "mcp", "name": "MCP", "file": "mcp/quickstart.py", "lang": "python",
        "from": "an MCP client",
        "needs": "An agent that speaks MCP — Claude Code, or any MCP client — to drive "
                 "devices with Mobium's tools. The program on this page plays the "
                 "client's part by hand, to show exactly what goes over the wire; it "
                 "needs Python 3.9 or later and nothing beyond its standard library.",
        "install_heading": "Connect an agent",
        "install_note": "`mobium mcp` is an MCP server on stdio, so there is nothing to "
                        "install beyond `mobium` itself. Register it with your agent — in "
                        "Claude Code:",
        "install": "claude mcp add mobium -- mobium mcp",
        "install_after": "Other clients take the same command in their `mcpServers` "
                         "configuration; [the MCP guide](../guides/mcp.md#1-connect-it) "
                         "has the JSON. From then on, ask the agent for what you want "
                         "done on the device, and it calls the tools below itself.",
        "save_where": "",
        "run_note": "The output below was captured when Mobium had 75 tools. It has more "
        "now ([API.md](../API.md)), so the count line you see will differ.",
        "code_intro": "The calls an agent makes, made by a script instead: start the "
                      "server, open with the handshake, then one `tools/call` per step. "
                      "Every tool is an `app_` name with JSON arguments, and every answer "
                      "has text to read and, for most, `structuredContent` to use as data.",
        "run": {"dir": "", "cmd": "MOBIUM_PLATFORM={p} python3 quickstart.py"},
        "start": '`app_session` with `{"action": "start", "platform": ..., "app": ...}`',
        "quit": '`app_session` with `{"action": "end"}`, or the client closing the server\'s stdin',
        "notes": [
            "The server holds one session per device for as long as it runs. An agent's "
            "client ends it by closing the server's stdin when the agent exits, which "
            "also puts back the session's accessibility settings and network conditions.",
            "A tool that fails answers with `isError` and a code in "
            "`structuredContent`, never a JSON-RPC error: the agent reads the "
            "explanation and decides what to do. [The MCP guide](../guides/mcp.md) "
            "shows an agent at work, the handshake, every kind of answer, and sharing "
            "a device with the command line.",
        ],
    },
    {
        "slug": "python", "name": "Python", "file": "python/quickstart.py", "lang": "python",
        "needs": "Python 3.9 or later.",
        "install_note": "From PyPI. On Windows the venv's programs are in "
                        "`.venv\\Scripts`, not `.venv/bin`.",
        "install": ('mkdir quickstart && cd quickstart\n'
                    'python3 -m venv .venv\n'
                    '.venv/bin/pip install mobium'),
        "run": {"dir": "", "cmd": "MOBIUM_PLATFORM={p} .venv/bin/python quickstart.py"},
        "start": "`start(platform=..., app=...)`",
        "quit": "`device.quit()`, or leaving the `with` block",
        "notes": [
            "`with start(...) as device:` quits when the block ends, even on an "
            "exception. Without `with`, call `device.quit()` yourself — in a "
            "`finally`.",
            "`connect()` still exists: it opens a connection without touching the "
            "device, and its `close()` leaves the session open for whoever started it.",
        ],
    },
    {
        "slug": "javascript", "name": "JavaScript", "file": "javascript/quickstart.mjs", "lang": "js",
        "needs": "Node.js 18 or later.",
        "install_note": "From npm.",
        "install": "mkdir quickstart && cd quickstart\nnpm init -y\nnpm install mobium",
        "run": {"dir": "", "cmd": "MOBIUM_PLATFORM={p} node quickstart.mjs"},
        "start": "`await start({ platform, app })`",
        "quit": "`await device.quit()`",
        "notes": [
            "Put `quit()` in a `finally`, as the example does, so an error part-way "
            "still ends the session. A second `quit()` does nothing.",
            "`connect()` still exists: it opens a connection without touching the "
            "device, and its `close()` leaves the session open.",
        ],
    },
    {
        "slug": "go", "name": "Go", "file": "go/main.go", "lang": "go",
        "needs": "Go 1.24 or later.",
        "install_note": "From GitHub: `go get` resolves the latest tagged release.",
        "install": "mkdir quickstart && cd quickstart\ngo mod init quickstart\ngo get github.com/mobiumdev/mobium/clients/go",
        "run": {"dir": "", "cmd": "MOBIUM_PLATFORM={p} go run ."},
        "start": "`mobium.Start(ctx, mobium.WithPlatform(...), mobium.WithApp(...))`",
        "quit": "`device.Quit(ctx)`",
        "notes": [
            "`defer device.Quit(ctx)` right after a successful `Start` is the usual "
            "shape. A second `Quit` does nothing, so an explicit one before it is fine.",
            "The example in the repository builds against the client beside it, "
            "through a `replace` line in its `go.mod`; your own module uses `go get`.",
            "`mobium.Connect` still exists: it opens a connection without touching "
            "the device, and `Close` leaves the session open.",
        ],
    },
    {
        "slug": "java", "name": "Java", "file": "java/Quickstart.java", "lang": "java",
        "needs": "Java 17 or later.",
        "install_note": "Not on Maven Central yet. Until it is, it installs into your local Maven repository from "
                        "a clone of the latest release. Once a release is on Central, depend on its version, not "
                        "`-SNAPSHOT`, and skip the clone.",
        "install": CLONE + "\ncd ~/mobium/clients/java && ./mvnw install -DskipTests && cd -\n"
                   "mkdir quickstart && cd quickstart",
        "run": {
            "dir": "",
            "cmd": "MOBIUM_PLATFORM={p} java -cp ~/.m2/repository/dev/mobium/mobium/0.2.0-SNAPSHOT/mobium-0.2.0-SNAPSHOT.jar Quickstart.java",
        },
        "start": "`Mobium.builder().platform(...).app(...).start()`",
        "quit": "`device.quit()`, or leaving try-with-resources",
        "notes": [
            "`./mvnw install` puts the jar in your local Maven repository. In a Maven "
            "project, depend on it with:\n\n"
            "  ```xml\n  <dependency>\n    <groupId>dev.mobium</groupId>\n"
            "    <artifactId>mobium</artifactId>\n    <version>0.2.0-SNAPSHOT</version>\n"
            "  </dependency>\n  ```\n\n"
            "  That is the scope this example runs with, from `src/main/java`; in a test "
            "suite, add `<scope>test</scope>` (Gradle: `testImplementation`).\n\n"
            "  In Gradle — verified with Gradle 9.8, running this example on both "
            "platforms — `build.gradle.kts`:\n\n"
            "  ```kotlin\n  plugins { application }\n\n"
            "  repositories {\n      mavenLocal()     // until dev.mobium:mobium is on Maven Central\n"
            "      mavenCentral()\n  }\n\n"
            "  dependencies { implementation(\"dev.mobium:mobium:0.2.0-SNAPSHOT\") }\n\n"
            "  application { mainClass = \"Quickstart\" }\n  ```\n\n"
            "  with `Quickstart.java` in `src/main/java/`, then `gradle run`.",
            "try-with-resources around `start()` quits when it ends. Around "
            "`connect()` it only closes the connection, leaving the session open.",
        ],
    },
    {
        "slug": "dotnet", "name": ".NET", "file": "dotnet/Program.cs", "lang": "csharp",
        "needs": "The .NET SDK 8 or later. The package targets netstandard2.0, so it "
                 "also runs on .NET Framework 4.6.1+.",
        "install_note": "Not on NuGet yet. Until it is, it installs from a local package built from a clone of the "
                        "latest release; after "
                        "that, `dotnet add package Mobium` needs nothing else. A build from a clone has a "
                        "development version, which NuGet adds only with `--prerelease`.",
        "install": (CLONE + "\ndotnet pack ~/mobium/clients/dotnet/Mobium -o ~/mobium-packages\n"
                    "dotnet new console -o quickstart && cd quickstart\n"
                    "dotnet add package Mobium --prerelease --source ~/mobium-packages"),
        "save_note": ", replacing the one `dotnet new` generated",
        "run": {"dir": "", "cmd": "MOBIUM_PLATFORM={p} dotnet run"},
        "start": "`Device.Builder().Platform(...).App(...).Start()`",
        "quit": "`device.Quit()`, or leaving the `using` block",
        "notes": [
            "A `using` block around `Start()` quits when it ends, even on an "
            "exception. Around `Connect()` it only closes the connection.",
        ],
    },
]

PLATFORM_NAMES = {"android": "Android", "ios": "iOS"}


def page(c):
    code = (HERE / "examples" / c["file"]).read_text()
    fname = pathlib.Path(c["file"]).name
    lines = [
        f"# Quick start: {c['name']}",
        "",
        "<!-- Generated by docs/quickstart/build.py from examples/ and output/. "
        "Edit those, then run `make quickstart`. -->",
        "",
        f"Start a session on a device, launch Settings, tap a row, take a "
        f"screenshot, and quit — from {c.get('from', c['name'] if c['slug'] != 'cli' else 'the command line')}. "
        f"Starts with {c['start']}; ends with {c['quit']}.",
        "",
        "Before this page: [install mobium and prepare a device](README.md).",
        "",
        "## 1. What you need",
        "",
        c["needs"],
        "",
    ]
    if c["install"]:
        lines += [
            f"## 2. {c.get('install_heading', 'Install the client')}",
            "",
            c["install_note"],
            "",
            "```sh",
            c["install"],
            "```",
            "",
        ]
        if c.get("install_after"):
            lines += [c["install_after"], ""]
        n = 3
    else:
        n = 2
    lines += [
        f"## {n}. The code",
        "",
        f"Save this as `{fname}`"
        + c.get("save_where", " in the project folder" if c["install"] else "")
        + c.get("save_note", "")
        + f" — it is [examples/{c['file']}](examples/{c['file']}).",
        "",
    ]
    if c.get("code_intro"):
        lines += [c["code_intro"], ""]
    lines += [
        f"```{c['lang']}",
        code.rstrip(),
        "```",
        "",
        "Settings is on every Android and iOS device with nothing to install. The "
        "row and the screen after it are the only things that differ by platform.",
        "",
        f"## {n + 1}. Run it",
        "",
    ]
    if c.get("run_note"):
        lines += [c["run_note"], ""]
    for p in ("android", "ios"):
        out = (HERE / "output" / f"{c['slug']}-{p}.txt").read_text().rstrip()
        lines += [
            f"### {PLATFORM_NAMES[p]}",
            "",
            "```sh",
            c["run"]["cmd"].format(p=p),
            "```",
            "",
            f"What it printed on {'an Android 17 emulator' if p == 'android' else 'an iOS 27.0 simulator'}:",
            "",
            "```",
            out,
            "```",
            "",
            f"| After start | After the tap |",
            "| --- | --- |",
            f"| ![Settings, as start left it](images/{p}-1-start.jpg) "
            f"| ![The screen the tap opened](images/{p}-2-tapped.jpg) |",
            "",
        ]
    lines += [
        "The first start on a device is slow: it installs the UiAutomator2 server "
        "on Android, and on a real iPhone builds WebDriverAgent. Later starts take "
        "seconds.",
        "",
        "## Notes",
        "",
    ]
    lines += [f"- {n_}" for n_ in c["notes"]]
    lines += [
        "- With more than one device of the session's platform running — two "
        "Android devices, or two among the booted simulators and attached iPhones "
        "— `start` refuses to guess and lists them. One Android device and one iOS "
        "device are not ambiguous: the platform picks. Name one with "
        "`MOBIUM_DEVICE=<serial or UDID>`, which the example passes on as the device.",
        "",
        "Next: [the rest of the tool surface](../API.md), and "
        "[setting up phones and simulators](../SETUP.md). Changing the client "
        "itself? [DEVELOPMENT.md](../DEVELOPMENT.md) is the contributor's guide.",
        "",
    ]
    return "\n".join(lines)


def main():
    check = "--check" in sys.argv[1:]
    stale = []
    for c in CLIENTS:
        path = HERE / f"{c['slug']}.md"
        text = page(c)
        if check:
            if not path.exists() or path.read_text() != text:
                stale.append(path.name)
        else:
            path.write_text(text)
    if stale:
        print("quick-start pages out of date: " + ", ".join(stale) + " — run `make quickstart`",
              file=sys.stderr)
        sys.exit(1)
    print(f"quick start: {len(CLIENTS)} pages {'checked' if check else 'written'}")


if __name__ == "__main__":
    main()
