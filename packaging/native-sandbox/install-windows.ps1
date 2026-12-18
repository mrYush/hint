# Exercise the exact release installer on a clean disposable Windows runner.
param(
    [Parameter(Mandatory)][string]$Package,
    [Parameter(Mandatory)][ValidateSet('x64','arm64')][string]$Architecture,
    [switch]$ExpectUnavailable
)
$ErrorActionPreference = 'Stop'
$base = Join-Path $env:ProgramFiles 'Hint\sandbox\private-job-v1'
if (Test-Path $base) { throw 'Native acceptance requires a clean machine' }
if ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString() -ne $Architecture) {
    throw "Expected a native $Architecture runner"
}
$msi = (Resolve-Path -LiteralPath $Package).Path
$install = Start-Process msiexec.exe -ArgumentList "/i `"$msi`" /qn /norestart" -PassThru -Wait
if ($install.ExitCode -ne 0) { throw "MXC installer failed with code $($install.ExitCode)" }
if ((& "$base\node.exe" -p process.arch) -ne $Architecture) { throw 'Wrong packaged Node architecture' }
$required = @(
    'NODE-LICENSE.txt',
    'node_modules\@microsoft\mxc-sdk\LICENSE.md',
    "node_modules\@microsoft\mxc-sdk\bin\$Architecture\mxc_ffi.dll",
    'node_modules\koffi\LICENSE.txt',
    'node_modules\node-pty\LICENSE'
)
foreach ($file in $required) {
    if ((Get-Item -LiteralPath "$base\$file").Length -eq 0) { throw "Empty package file: $file" }
}
foreach ($name in 'mxc.mjs', 'mxc-policy.mjs') {
    if ((Get-FileHash "$base\$name").Hash -ne (Get-FileHash "$PSScriptRoot\$name").Hash) {
        throw "$name differs from the checked-out revision"
    }
}

$job = New-Item -ItemType Directory -Path (Join-Path $env:TEMP ([guid]::NewGuid()))
try {
    New-Item -ItemType Directory -Path "$job\work", "$job\scratch" | Out-Null
    $result = & "$base\node.exe" "$base\mxc.mjs" --private-job $job.FullName 'echo hint-control' 2>&1
    if ($ExpectUnavailable) {
        if ($LASTEXITCODE -ne 125 -or "$result" -notmatch 'MXC ProcessContainer unavailable') {
            throw "Expected an unsupported backend, got $result"
        }
    } elseif ($LASTEXITCODE -ne 0 -or "$result".Trim() -ne 'hint-control') {
        throw "The packaged MXC launcher failed the Windows 11 control: $result"
    }
} finally {
    Remove-Item -LiteralPath $job.FullName -Recurse -Force
}
exit 0
