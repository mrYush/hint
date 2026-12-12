// Only the trusted install directory contains this script and the native SDK.
import { getPlatformSupport, spawn } from '@microsoft/mxc-sdk/v1'
import { join } from 'node:path'

async function run() {
  const [, , workspace, script] = process.argv
  const support = getPlatformSupport()
  if (!support.isSupported || !support.availableMethods.includes('processcontainer')) {
    throw new Error('MXC ProcessContainer unavailable on this Windows build')
  }
  const system = join(process.env.SystemRoot, 'System32')
  const shell = join(system, 'cmd.exe')
  const request = {
    containment: { type: 'processcontainer' },
    command: '"' + shell + '" /D /S /C "' + script + '"',
    workingDirectory: workspace,
    filesystem: { readwritePaths: [workspace], readonlyPaths: [system] },
    network: { egress: { default: 'deny' }, ingress: { default: 'deny', hostLoopback: 'deny' } },
    inheritDefaultEnvironment: false,
    environment: {
      SystemRoot: process.env.SystemRoot, COMSPEC: shell, PATH: system,
      USERPROFILE: workspace, LOCALAPPDATA: workspace, TEMP: workspace, TMP: workspace
    },
    timeoutMs: 600000
  }
  const child = await spawn(request)
  child.standardInput?.end()
  child.standardOutput?.pipe(process.stdout, { end: false })
  child.standardError?.pipe(process.stderr, { end: false })
  const result = await child.wait()
  return result.timedOut ? 124 : result.exitCode
}

run().then(code => { process.exitCode = code }).catch(error => {
  console.error('MXC ProcessContainer failure:', error.code ?? 'unsupported configuration')
  process.exitCode = 125
})
