# Native shell isolation decision

[WP2.14](phase-2-memory-mcp.md#wp214--shell-sandbox) · [Issue #142](https://github.com/mrYush/hint/issues/142) · 2026-12-12

The selected implementation is experimental.
The release decision depends on native evidence for each target.

## Why the implementation changed

[PR #150](https://github.com/mrYush/hint/pull/150) combined process isolation with filesystem drivers.
Its Linux FUSE fixtures on amd64 and Raspberry Pi remain reference results.
On macOS 26.7 a missing FSKit lookup stayed stale for 78 reads, while a name without prior lookup appeared immediately.
The proposed kernel extension requires approval and a restart.
In the [last desktop run](https://github.com/mrYush/hint/actions/runs/48868680538) the Mac stopped at runner preparation.
Windows passed both NTFS reads, failed both WinFsp reads and failed all four child starts, including NTFS alone.
The Windows result separates child launch from filesystem visibility.
The AppContainer control on NTFS could read its fixtures, but the child-start checks failed even there.
Qualifying AppContainer would require demonstrating native child launch and cleanup with scoped access to the private copy on a Windows client.
Keep that PR and its branch as a diagnostic baseline pending replacement qualification.

## Process boundary

- Linux starts [bubblewrap](https://github.com/containers/bubblewrap) with private namespaces, dropped capabilities, explicit read-only runtime paths and private scratch.
  A second invocation of the CGO-free binary applies no-new-privileges, [Landlock](https://docs.kernel.org/userspace-api/landlock.html) and a seccomp filter on the OS thread that replaces itself with the shell.
  ABI 1 supplies basic write controls, ABI 2 adds cross-directory references and ABI 3 adds truncation.
  ABI 4 adds TCP bind and connect restrictions, and ABI 6 scopes signals and abstract Unix sockets.
  Mount permissions remain mandatory on every ABI.
- macOS uses the [procage Seatbelt backend](https://hupe1980.github.io/procage/docs/macos/) in a standalone helper with the agent workspace v3 profile.
  A pipe from the core controls lifetime even when a session disconnects.
  Verify detached-child cleanup after normal exit, cancellation and parent loss on each supported macOS version.
  Private OS interfaces and process discovery remain compatibility risks.
- Windows runs the [MXC SDK](https://github.com/microsoft/mxc) with explicit ProcessContainer selection, using a kill-on-close Job Object around the packaged runtime.
  Check [Windows capabilities](https://github.com/microsoft/mxc/blob/main/docs/backends/process-container/os-version-support.md) before launching.
  Validate the request separately from the SDK and distinguish an unsupported backend from a broken installation.
  Reject unavailable support instead of switching automatically to AppContainer, a restricted token, WSL or a host command.
  MXC Windows builds can send required diagnostic events independently of workload networking.
  Review [telemetry](https://github.com/microsoft/mxc/blob/main/docs/telemetry.md) before distribution.
- Docker uses a separate offline [QEMU/KVM guest](../../packaging/docker-sandbox/README.md) for each job.
  Host execution still needs operator consent.

## File boundary

A direct writable grant to the selected root cannot express all of Hint's dynamic path rules on every host.
The core instead pins both trees, filters names and file identities, and compares SHA-256 content against the last synchronized version.
A fresh file under the checked parent stages each transfer.
Publication rechecks access and verifies the displaced file against the last synchronized digest.
Linux and macOS exchange the two directory entries under a pinned parent when the filesystem supports it.
On Windows and filesystems without exchange support, Hint moves the original to a private recovery name in the same directory and publishes with a no-replace hard link.
If the original cannot safely be restored, the error identifies the retained recovery file.
Private profile and temporary directories stay outside the synchronized tree.
The host directory is never used as the sandbox working directory.
The [user guide](../shell-sandbox.md) defines exclusions, limits, cancellation and the behavior of deletes.
This tradeoff spends CPU and disk space on synchronization and does not provide filesystem-level consistency.
Polling cannot establish that an observed file is closed.
Readers on filesystems without native exchange support can briefly observe a missing name during replacement.
Writers that keep a descriptor open across replacement can still write to the old file.
Synchronization does not preserve ACLs and extended attributes.
Treat directory renames, concurrent changes and large repositories as release gates.
The process still needs its OS sandbox even on a filtered copy.

## Qualification

Run native Linux amd64 and arm64 jobs, the Seatbelt supervisor on macOS 15 and 26 and ProcessContainer on [Windows 11 ARM64](https://github.com/actions/runner-images/blob/main/images/windows/Windows11-VS2026-Arm64-Readme.md).
Require a compiler and child process, private and late-created files, host connection denial, bidirectional editor exchange after an earlier missing lookup, a failed command with published edits, and detached-child cleanup.
Exercise a missing backend independently of the positive job.
Repeat cancellation tests with a timeout and core failure, and measure startup, repeated scans, memory, I/O and latency on representative repositories.
The host fixture controls TCP over IPv4 and IPv6 and checks delivery to a UDP listener.
Test platform IPC and external routes separately.
Record runner version, filesystem and backend versions together with the test result.
A cross-build verifies portability only.
The [ASAP backlog](phase-2-memory-mcp.md#asap-backlog--2026-12-13) tracks Windows 11 x64 and KVM runner acquisition and acceptance.
The release workflow reuses the native jobs and downloads the installers tested in the same run.
The archive check compares their contents byte for byte with the packages under test.
Do not enable public outbound connections or delegated host execution through the shell policy.

### Workspace exchange timing

The table gives median milliseconds from three local runs on an Apple M5, macOS 26.7 arm64, APFS and Go 1.26.10.
Each fixture consists of regular 4 KiB files in one directory.
Each edit changes the contents of one existing file and measures a full synchronization pass, with a content check at the destination after the timer stops.

| Files | Prepare copy | Unchanged pass | Editor to job | Job to editor | Cleanup |
|---:|---:|---:|---:|---:|---:|
| 100 | 49.0 | 18.5 | 17.6 | 17.8 | 3.3 |
| 1,000 | 502.6 | 181.5 | 179.1 | 175.7 | 31.6 |
| 5,000 | 2,565 | 924 | 911 | 902 | 187 |

Reproduce on the filesystem used for qualification with the following command.

```sh
go test -run '^$' -bench '^BenchmarkMirror$' -benchmem -benchtime=1x -count=3 ./internal/sandbox
```

These are core file-exchange timings.
Live editor visibility also depends on when the edit occurs, the 250 ms wait between passes and the time the editor takes to observe the result.
Record each target's OS, CPU, filesystem and Go version when comparing results.

## Platform boundaries

Go selects Linux source files for Android and Darwin files for iOS unless explicitly excluded.
The [mobile guard](../../.github/workflows/ci.yml) checks the selected source set and cross-builds the relevant packages.
Mobile builds refuse desktop shells, host grants and the Linux Docker launcher.
[Phase 5](phase-5-mobile.md#wp55--store-compliance) keeps the core on the device and replaces shell actions with native file and intent tools.
An Android isolated service or a bounded interpreter for shipped modules needs separate device qualification.
Full remote builds would need a distinct authenticated, user-approved connection.

Raspberry Pi OS or Debian on arm64 uses the Linux policy when all kernel checks pass.
The CI arm64 runner does not qualify a Pi kernel or storage device.
Repeat the native tests on Pi 4 and Pi 5 with real memory pressure, verify that GPIO and host services remain unavailable to shell commands, and measure workspace synchronization before claiming support.
