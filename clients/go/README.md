# Mobium for Go

Drive mobile apps on Android emulators, Android phones, iOS simulators and
iPhones — map the screen, tap, type, wait and screenshot — through the same
tools as the [mobium](https://github.com/mobiumdev/mobium) command line and
MCP server. Standard library only.

```sh
go get github.com/mobiumdev/mobium/clients/go
```

The client drives the `mobium` binary. It uses one on PATH, or
`MOBIUM_BIN_PATH`. With neither, it downloads the release matching its own
version on first use, into your cache folder, and checks it against the
release's `SHA256SUMS` first.

The same binary gives you the command line, the MCP server and the agent
skill. Install it as `mobium`, from this module, with nothing but the
standard library:

```sh
go install github.com/mobiumdev/mobium/clients/go/cmd/mobium@latest
mobium mcp                # the MCP server
mobium skill install      # the mobile-check skill, into .claude/skills
```

```go
ctx := context.Background()
dev, err := mobium.Start(ctx, mobium.WithPlatform("android"), mobium.WithApp("com.android.settings"))
if err != nil {
	log.Fatal(err)
}
defer dev.Quit(ctx) // ends the session on the device

elements, err := dev.Map(ctx)
// find a row by its label, tap its ref, wait for the next screen ...
```

`Start` opens a session on the device and launches the app fresh;
`Quit` ends it. `WithPlatform("ios")` drives an
iOS simulator or iPhone the same way.

- [Quick start for Go](https://github.com/mobiumdev/mobium/blob/main/docs/quickstart/go.md)
  — the whole program, run on Android and iOS
- [Every tool](https://github.com/mobiumdev/mobium/blob/main/docs/API.md) and
  [setting up devices](https://github.com/mobiumdev/mobium/blob/main/docs/SETUP.md)

Apache License 2.0; see LICENSE and NOTICE.
