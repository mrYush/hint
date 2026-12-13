# Native helper packaging

The core remains a CGO-free Go binary.
A desktop release archive contains the CLI and the matching offline helper installer.
Verify the archive against the release checksum and install the helper from that revision as an administrator.
The Homebrew cask and Scoop install the CLI without automatically elevating to run the helper installer.
Keep the helper up to date alongside the CLI.
Normal shell calls use fixed installation paths without elevation.
No filesystem driver, project ACL edit or boot security change is required.
Use `hint sandbox status` as the intended user and check the [platform restrictions](../../docs/shell-sandbox.md).

## Linux

The Debian package depends on the distribution bubblewrap package.
For a tarball installation, install bubblewrap at `/usr/bin/bwrap`.
The kernel must allow unprivileged user namespaces, seccomp and Landlock.
The executable includes the second-stage policy loader.
On [Ubuntu 24.04](https://documentation.ubuntu.com/release-notes/24.04/), the default AppArmor policy can prevent bubblewrap from configuring the private network namespace.
An administrator can review and enable the distribution's [bwrap-userns-restrict](https://packages.ubuntu.com/noble-updates/all/apparmor-profiles/filelist) profile from the updated apparmor-profiles package.
The [Ubuntu CI job](../../.github/workflows/ci.yml) loads that profile only on the disposable runner.
Keep system-wide namespace restrictions enabled.

## macOS

Open `hint-sandbox.pkg` from the extracted archive in Installer.
The universal package installs the procage 0.8.0 Seatbelt supervisor at `/usr/local/libexec/hint-sandbox/private-job-v1/hint-seatbelt`.
The helper has no Python or macFUSE requirement.

To build from source on macOS, install Rust with both Apple targets and run the packaging script from the repository root.
The script runs the Rust tests, builds with Cargo.lock, verifies the two Mach-O architectures and includes third-party notices.

```sh
export RUSTUP_TOOLCHAIN=1.100.1
rustup toolchain install "$RUSTUP_TOOLCHAIN" --profile minimal --target aarch64-apple-darwin,x86_64-apple-darwin
packaging/native-sandbox/build-macos.sh .tmp/package
```

## Windows

Open `hint-sandbox.msi` from the extracted archive for your native Windows 11 architecture.
Windows Installer places Node, the MXC SDK and the launcher under `%ProgramFiles%\Hint\sandbox\private-job-v1`.
The installer runs without npm or internet access.
Confirm native ProcessContainer support before declaring the image ready.
Review the SDK's [diagnostic data policy](https://github.com/microsoft/mxc/blob/main/docs/telemetry.md).
A Windows Server test of package loading is insufficient for qualification.

To build from source, use PowerShell with native Node 24.24.0, npm and the .NET 8 SDK.
The build script installs WiX 5.0.2 into a temporary directory and stages the SDK with `npm ci` from the committed lockfile.
The build runs without administrator access.

```powershell
$env:DOTNET_ROLL_FORWARD = 'Major'
./packaging/native-sandbox/build-windows.ps1 -OutputDirectory .tmp/package
```

## Signing on a trusted packaging host

The build scripts accept optional signing parameters when the host already has the required certificates.
They never import private keys.
On macOS pass the shared identity suffix as the third argument.
The script signs the universal executable and the installer, requests timestamps and verifies both identities before copying the package to the output directory.

```sh
packaging/native-sandbox/build-macos.sh .tmp/signed "$VERSION" "$DEVELOPER_ID_NAME_AND_TEAM"
```

On Windows use the Windows SDK SignTool, a certificate in the current user's certificate store and the issuing authority's RFC 3161 timestamp service.
The script verifies the Authenticode signature, signer thumbprint and timestamp before exporting the MSI.

```powershell
./packaging/native-sandbox/build-windows.ps1 -OutputDirectory .tmp/signed -Version $Version -SigningThumbprint $Thumbprint -TimestampUrl $TimestampUrl
```

## Verification and release

[Native acceptance](../../.github/workflows/native-shell.yml) builds each installer once, installs it on clean runners and exercises the helper through an attached core.
It also compares the packages in all four desktop snapshot archives byte for byte with the tested installers.
[Release CI](../../.github/workflows/release.yml) requires these same installers from its own tagged run before publishing.
A local GoReleaser snapshot without staged installers remains suitable for testing the standalone CLI.
The versioned helper directory prevents an older launcher from mistaking the private job directory for a project.

These are experimental packages.
The hosted workflows currently produce unsigned installers and never request signing identities.
Before public distribution, review third-party licenses and diagnostic behavior, sign the packages, notarize the macOS package and verify installation with normal OS trust checks enabled.
Do not bypass operating system trust checks.
