import { win32 } from 'node:path'

// PSEC may redirect these variables into a per-container profile after spawn.
// The core already created USERPROFILE. Its parent is outside the grant, so
// probing the grant root by name can fail even when writing inside it works.
const prepareProfile = ['LOCALAPPDATA', 'APPDATA', 'TEMP', 'TMP'].map(name =>
  `(if /I not "%${name}%"=="%USERPROFILE%" if not exist "%${name}%" (md "%${name}%" || exit /b 125))`
).join(' & ')

// Return no request unless the SDK explicitly advertises ProcessContainer.
export function offlineRequest(support, systemRoot, job, script) {
  if (support?.isSupported !== true || !Array.isArray(support.availableMethods) || !support.availableMethods.includes('processcontainer')) {
    return null
  }
  if (!win32.isAbsolute(job)) throw new Error('an absolute private job path is required')
  const workspace = win32.join(job, 'work')
  const scratch = win32.join(job, 'scratch')
  const system = win32.join(systemRoot, 'System32')
  const shell = win32.join(system, 'cmd.exe')
  return {
    containment: { type: 'processcontainer' },
    command: '"' + shell + '" /D /E:ON /V:OFF /S /C "' + prepareProfile + ' & ' + script + '"',
    workingDirectory: workspace,
    filesystem: { readwritePaths: [workspace, scratch], readonlyPaths: [system] },
    network: { egress: { default: 'deny' }, ingress: { default: 'deny', hostLoopback: 'deny' } },
    inheritDefaultEnvironment: false,
    environment: {
      SystemRoot: systemRoot, COMSPEC: shell, PATH: system,
      USERPROFILE: scratch, LOCALAPPDATA: scratch, APPDATA: scratch, TEMP: scratch, TMP: scratch
    },
    timeoutMs: 600000
  }
}
