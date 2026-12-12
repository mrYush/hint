// Only the trusted install directory contains this script and the native SDK.
import { getPlatformSupport, spawn } from '@microsoft/mxc-sdk/v1'
import { offlineRequest } from './mxc-policy.mjs'

async function run() {
  const [, , workspace, script] = process.argv
  const request = offlineRequest(await getPlatformSupport(), process.env.SystemRoot, workspace, script)
  if (!request) {
    console.error('MXC ProcessContainer unavailable on this Windows build')
    return 125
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
