# Stage the locked SDK without elevation. The offline installer never runs npm.
param(
    [Parameter(Mandatory)][string]$OutputDirectory,
    [ValidatePattern('^\d+\.\d+\.\d+$')][string]$Version = '0.0.1',
    [ValidatePattern('^[A-Fa-f0-9]{40}$')][string]$SigningThumbprint,
    [ValidatePattern('^https?://')][string]$TimestampUrl
)
$ErrorActionPreference = 'Stop'
if ([bool]$SigningThumbprint -ne [bool]$TimestampUrl) {
    throw 'Signing requires both a certificate thumbprint and an RFC 3161 timestamp service'
}
# Hosted runners have both setup-node and a preinstalled Node on PATH.
# Ask the active runtime for its own path so the MSI contains that exact binary.
$runtime = node.exe -p process.execPath
if ($LASTEXITCODE -ne 0 -or !(Test-Path -LiteralPath $runtime -PathType Leaf)) {
    throw 'Cannot locate the active Node runtime'
}
$arch = & $runtime -p process.arch
if ($arch -notin 'x64', 'arm64') { throw 'Expected native Windows x64 or ARM64 Node' }
$stage = New-Item -ItemType Directory -Path (Join-Path $env:TEMP ([guid]::NewGuid()))
try {
    $payload = New-Item -ItemType Directory -Path "$stage\payload"
    Copy-Item -LiteralPath $runtime -Destination "$payload\node.exe"
    Copy-Item -LiteralPath (Join-Path (Split-Path $runtime) 'LICENSE') -Destination "$payload\NODE-LICENSE.txt"
    foreach ($name in 'package.json', 'package-lock.json', 'mxc.mjs', 'mxc-policy.mjs') {
        Copy-Item -LiteralPath "$PSScriptRoot\$name" -Destination $payload
    }
    npm.cmd ci --prefix $payload --ignore-scripts --omit=dev --no-audit --no-fund --no-bin-links
    if ($LASTEXITCODE -ne 0) { throw 'MXC SDK installation failed' }
    $modules = "$payload\node_modules"
    if (!(Test-Path "$modules\@microsoft\mxc-sdk\bin\$arch\mxc_ffi.dll") -or
        !(Test-Path "$modules\@koromix\koffi-win32-$arch")) { throw "Missing $arch native runtime" }
    Get-ChildItem "$modules\@microsoft\mxc-sdk\bin" -Directory |
        Where-Object Name -ne $arch | Remove-Item -Recurse -Force
    Get-ChildItem "$modules\node-pty\prebuilds" -Directory |
        Where-Object Name -ne "win32-$arch" | Remove-Item -Recurse -Force

    dotnet tool install wix --version 5.0.2 --tool-path "$stage\tools"
    if ($LASTEXITCODE -ne 0) { throw 'Cannot install the WiX build tool' }
    $package = "$stage\hint-sandbox.msi"
    & "$stage\tools\wix.exe" build "$PSScriptRoot\windows.wxs" -arch $arch `
        -bindpath "payload=$payload" -d "Version=$Version" -out $package
    if ($LASTEXITCODE -ne 0) { throw 'Cannot build the MXC package' }
    if ($SigningThumbprint) {
        # The Windows SDK signing tool uses the installed certificate directly.
        signtool.exe sign /sha1 $SigningThumbprint /fd SHA256 /tr $TimestampUrl /td SHA256 $package
        if ($LASTEXITCODE -ne 0) { throw 'MSI signing failed' }
        signtool.exe verify /pa $package
        if ($LASTEXITCODE -ne 0) { throw 'MSI verification failed' }
        $signature = Get-AuthenticodeSignature -FilePath $package
        if ($signature.Status -ne 'Valid' -or $signature.SignerCertificate.Thumbprint -ne $SigningThumbprint -or
            !$signature.TimeStamperCertificate) { throw 'Unexpected MSI signer or missing timestamp' }
    }
    $out = New-Item -ItemType Directory -Force -Path $OutputDirectory
    Copy-Item -LiteralPath $package -Destination $out
} finally {
    Remove-Item -LiteralPath $stage.FullName -Recurse -Force
}
