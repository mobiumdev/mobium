#!/usr/bin/env node
// The mobium command for an npm install: runs the binary this package's
// platform package carries, with the same arguments, stdio and exit status.
// `npx mobium mcp` is the MCP server; `npx mobium boot` the CLI.
//
// It never walks PATH: npm puts this file on PATH as `mobium`, so a lookup
// there could find itself. MOBIUM_BIN_PATH still wins, as in the client.
import { spawn } from 'node:child_process'
import { bundledBinary } from '../index.js'

const bin = process.env.MOBIUM_BIN_PATH || bundledBinary()
if (!bin) {
  console.error(
    `mobium: no binary for ${process.platform}-${process.arch} was installed with this package.\n` +
      'Reinstall without --omit=optional, or download mobium from ' +
      'https://github.com/mobiumdev/mobium/releases and set MOBIUM_BIN_PATH.',
  )
  process.exit(1)
}

const child = spawn(bin, process.argv.slice(2), { stdio: 'inherit' })
// The terminal sends Ctrl-C to both; a kill names only this process.
for (const sig of ['SIGINT', 'SIGTERM', 'SIGHUP']) {
  process.on(sig, () => child.kill(sig))
}
child.on('error', (e) => {
  console.error(`mobium: could not run ${bin}: ${e.message}`)
  process.exit(1)
})
child.on('exit', (code, signal) => {
  if (signal) {
    process.removeAllListeners(signal)
    process.kill(process.pid, signal)
  } else {
    process.exit(code ?? 1)
  }
})
