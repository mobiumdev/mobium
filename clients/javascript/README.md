# Mobium for JavaScript

Drive mobile apps on Android emulators, Android phones, iOS simulators and
iPhones — map the screen, tap, type, wait and screenshot — through the same
tools as the [mobium](https://github.com/mobiumdev/mobium) command line and
MCP server. No dependencies; TypeScript declarations included.

```js
import { start } from 'mobium'

const device = await start({ platform: 'android', app: 'com.android.settings' })
try {
  const elements = await device.map()
  const row = elements.find((e) => e.label.startsWith('Network & internet'))
  await device.tap(row.ref)
  await device.waitFor('text=Airplane mode')
  await device.screenshot('settings.png')
} finally {
  await device.quit()   // ends the session on the device
}
```

`start()` opens a session on the device and launches the app fresh;
`quit()` ends it. `platform: 'ios'` drives an iOS
simulator or iPhone the same way.

## Install

```sh
npm install mobium
```

## Requirements

- Node.js 18 or later.
- **The `mobium` binary**, which this package installs.
  The packages for macOS, Linux and Windows, on arm64 and x64, carry it:
  `npm install mobium` installs the one for this machine, the client finds
  it, and `npx mobium` runs it. `npx mobium mcp` is the MCP server, so an
  agent needs no other install:

  ```sh
  claude mcp add mobium -- npx -y mobium mcp
  ```

  Elsewhere, or to pin another build, put it on your `PATH` or name it with
  `MOBIUM_BIN_PATH`, which wins. Download it from a
  [release](https://github.com/mobiumdev/mobium/releases), as
  [SETUP.md](https://github.com/mobiumdev/mobium/blob/main/docs/SETUP.md#installing-a-release)
  says, or install it with Go 1.25+:

  ```sh
  go install github.com/mobiumdev/mobium/cmd/mobium@latest
  ```

- A device: an Android emulator or phone, or on macOS an iOS simulator or
  iPhone. `mobium doctor` checks the setup and names the fix for anything
  missing.

## Documentation

- [Quick start for JavaScript](https://github.com/mobiumdev/mobium/blob/main/docs/quickstart/javascript.md)
  — from nothing to a running script, on Android and iOS
- [Every tool](https://github.com/mobiumdev/mobium/blob/main/docs/API.md) and
  [setting up devices](https://github.com/mobiumdev/mobium/blob/main/docs/SETUP.md)

## Errors

Every failure rejects with `MobiumError` or a subclass named for its code —
`NoSuchElementError`, `AmbiguousLocatorError`, `TimedOutError` and the rest,
the same set in every Mobium client — with `code`, `remedy` and `retryable`.

## License

Apache License 2.0; see LICENSE and NOTICE.
