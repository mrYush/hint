import { test } from 'node:test'
import assert from 'node:assert/strict'
import { offlineRequest } from './mxc-policy.mjs'

const root = 'C:\\Windows'
const system = root + '\\System32'
const dir = 'D:\\Temp\\Hint Job'
const work = dir + '\\work'
const scratch = dir + '\\scratch'
const command = 'echo "ok" > result'
const request = support => offlineRequest(support, root, dir, command)

test('unsupported or ambiguous capabilities cannot select a fallback', () => {
  for (const support of [
    null, {}, { isSupported: true }, { isSupported: true, availableMethods: 'processcontainer' },
    { isSupported: false, availableMethods: ['processcontainer'] },
    { isSupported: true, availableMethods: ['wslc', 'windows_sandbox'] }
  ]) assert.equal(request(support), null)
})

test('a relative path cannot select profile or workspace directories', () => {
  const support = { isSupported: true, availableMethods: ['processcontainer'] }
  for (const path of ['', 'work', 'D:work']) {
    assert.throws(() => offlineRequest(support, root, path, command), /absolute private job path/)
  }
})

test('the private profile stays outside the writable workspace and network access is denied', () => {
  const job = request({ isSupported: true, availableMethods: ['wslc', 'processcontainer'] })
  assert.deepEqual(job.containment, { type: 'processcontainer' })
  assert.deepEqual(job.filesystem, { readwritePaths: [work, scratch], readonlyPaths: [system] })
  assert.deepEqual(job.network, { egress: { default: 'deny' }, ingress: { default: 'deny', hostLoopback: 'deny' } })
  assert.equal(job.inheritDefaultEnvironment, false)
  assert.deepEqual(job.environment, {
    SystemRoot: root, COMSPEC: system + '\\cmd.exe', PATH: system,
    USERPROFILE: scratch, LOCALAPPDATA: scratch, APPDATA: scratch, TEMP: scratch, TMP: scratch
  })
  assert.equal(job.workingDirectory, work)
  assert.ok(job.command.startsWith('"' + system + '\\cmd.exe" /D /E:ON /V:OFF /S /C "'))
  assert.ok(job.command.endsWith(' & ' + command + '"'))
})

test('initialize the profile selected by Windows before running the exact user command', () => {
  const support = { isSupported: true, availableMethods: ['processcontainer'] }
  const input = 'echo "%LOCALAPPDATA%" && echo done > "a file.txt"'
  const job = offlineRequest(support, root, dir, input)
  const setup = job.command.slice(0, job.command.indexOf(input))
  for (const name of ['LOCALAPPDATA', 'APPDATA', 'TEMP', 'TMP']) {
    assert.ok(setup.includes(`if /I not "%${name}%"=="%USERPROFILE%" if not exist "%${name}%" (md "%${name}%" || exit /b 125)`))
  }
  assert.ok(!setup.includes(dir))
  assert.ok(job.command.endsWith(' & ' + input + '"'))
})
