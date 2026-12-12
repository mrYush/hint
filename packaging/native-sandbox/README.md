# Native helper packaging

The core remains a CGO-free Go binary.
Only the desktop supervisors require separate packaging.
Use an administrator-controlled installation directory and distribute verified helper artifacts.
The commands below are for packagers and CI.
They do not require changing boot security or installing a filesystem driver.

## Linux

Install the distribution bubblewrap package at `/usr/bin/bwrap`.
The kernel must allow unprivileged user namespaces, seccomp and Landlock.
The executable includes the second-stage policy loader.
On [Ubuntu 24.04](https://documentation.ubuntu.com/release-notes/24.04/), the default AppArmor policy can prevent bubblewrap from configuring the private network namespace.
An administrator can review and enable the distribution's [bwrap-userns-restrict](https://packages.ubuntu.com/noble-updates/all/apparmor-profiles/filelist) profile from the updated apparmor-profiles package.
The [Ubuntu CI job](../../.github/workflows/ci.yml) loads that profile only on the disposable runner.
Keep system-wide namespace restrictions enabled.
Run `hint sandbox status` as the intended user to exercise the kernel policy before granting a project.

## macOS

Build on macOS with Rust 1.99 or later.

```sh
cargo build --release --manifest-path packaging/native-sandbox/seatbelt/Cargo.toml
sudo install -d -m 755 /usr/local/libexec/hint-sandbox
sudo install -m 755 packaging/native-sandbox/seatbelt/target/release/hint-seatbelt /usr/local/libexec/hint-sandbox/
```

Use a signed helper for distribution.
The supervisor uses the procage 0.8.0 Rust binding to apply Seatbelt.
There is no Python environment or macFUSE requirement.

## Windows

Stage the runtime on a supported Windows 11 image with Node 24 and npm available.
Run `packaging/native-sandbox/install-windows.ps1` from an elevated packaging shell.
The script copies Node and the launcher into Program Files and installs the pinned Microsoft SDK.
Normal shell calls use the fixed installation path without elevation.
Confirm native ProcessContainer support before declaring the image ready.
Review the SDK's [diagnostic data policy](https://github.com/microsoft/mxc/blob/main/docs/telemetry.md).
A Windows Server test of package loading is insufficient for qualification.

## Release gate

Before public distribution, lock and review transitive dependencies, sign the packages and integrate them with the release installers.
Run the [acceptance suite](../../docs/shell-sandbox.md#native-acceptance) as an ordinary user.
