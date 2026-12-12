# Stage a private runtime for the trusted helper. Never resolve Node from a project.
$ErrorActionPreference = 'Stop'
$base = Join-Path $env:ProgramFiles 'Hint\sandbox'
$runtime = (Get-Command node.exe -CommandType Application).Source
New-Item -ItemType Directory -Force -Path $base | Out-Null
Copy-Item -LiteralPath $runtime -Destination "$base\node.exe"
Copy-Item -LiteralPath "$PSScriptRoot\mxc.mjs" -Destination $base
Copy-Item -LiteralPath "$PSScriptRoot\mxc-policy.mjs" -Destination $base
npm.cmd install --prefix "$base" --ignore-scripts --omit=dev --no-audit --no-fund --save-exact '@microsoft/mxc-sdk@1.1.0'
if ($LASTEXITCODE -ne 0) { throw 'MXC SDK installation failed' }
& "$base\node.exe" --check "$base\mxc.mjs"
if ($LASTEXITCODE -ne 0) { throw 'MXC supervisor syntax check failed' }
