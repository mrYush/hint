# Run from the repository root in an elevated PowerShell after installing WinFsp.
$ErrorActionPreference = 'Stop'
$dest = Join-Path ([Environment]::GetFolderPath('ProgramFiles')) 'Hint\Sandbox'
New-Item -ItemType Directory -Force $dest | Out-Null
$env:CGO_ENABLED = '0'
go build -tags hint_mount -o (Join-Path $dest 'hint-shell-mount.exe') ./cmd/hint-shell-mount
exit $LASTEXITCODE
