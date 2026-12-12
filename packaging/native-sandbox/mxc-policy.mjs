import { win32 } from 'node:path'

// Return no request unless the SDK explicitly advertises ProcessContainer.
export function offlineRequest(support, systemRoot, workspace, script) {
  if (support?.isSupported !== true || !Array.isArray(support.availableMethods) || !support.availableMethods.includes('processcontainer')) {
    return null
  }
  const system = win32.join(systemRoot, 'System32')
  const shell = win32.join(system, 'cmd.exe')
  return {
    containment: { type: 'processcontainer' },
    command: '"' + shell + '" /D /S /C "' + script + '"',
    workingDirectory: workspace,
    filesystem: { readwritePaths: [workspace], readonlyPaths: [system] },
    network: { egress: { default: 'deny' }, ingress: { default: 'deny', hostLoopback: 'deny' } },
    inheritDefaultEnvironment: false,
    environment: {
      SystemRoot: systemRoot, COMSPEC: shell, PATH: system,
      USERPROFILE: workspace, LOCALAPPDATA: workspace, TEMP: workspace, TMP: workspace
    },
    timeoutMs: 600000
  }
}
