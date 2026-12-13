import { win32 } from 'node:path'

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
    command: '"' + shell + '" /D /S /C "' + script + '"',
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
