# Shell isolation

Hint selects the shell executor on the core host after the existing execute permission check.
The agent can require isolation for one tool call by sending `runtime: "sandbox"`, including when the user has enabled host execution for the session.
The default `shell` runtime follows the user's session setting.
If the core cannot start an isolated command, the agent should explain the reason and continue with file tools where possible.
Chat and file tools work without installing or starting a shell backend.
Use `hint sandbox status` for local dependency diagnostics, `hint sandbox status --connect` for the running core, and `/sandbox` for the current conversation.

## Native shell

On Linux the offline shell uses bubblewrap namespaces, a private home and temp directory, and a FUSE view of the selected workspace.
Install the distribution's bubblewrap and FUSE 3 packages and enable unprivileged user namespaces and access to `/dev/fuse` for the user running Hint.
Hint expects the system helpers at `/usr/bin/bwrap` and `/usr/bin/fusermount3`.
The host kernel must support `openat2`.
A missing or rejected backend returns a tool error.
The system runtime and compiler paths are read-only and the selected project is available at `/workspace`.
Files written in the project are immediately visible to the IDE, including changes made before a failed build.
The workspace view currently exposes ordinary directories and single-link regular files.
Hidden entries, symlinks, special files, other mounts and protected core paths are excluded.
Directory renames and project Git metadata are unavailable in this initial backend.
A project rooted at the home directory or a broad system directory cannot be exposed.
Local dependencies must already be in the workspace or a mounted system toolchain.
Writes by the shell are outside the file-tool undo journal.

The sandbox has no external network route.
The future outbound mode needs a separately verified filter for TCP and UDP on each platform.
On macOS and Windows an optional mount helper exposes the active project through the core's file checks.
The desktop view supports regular files, directories and same-directory file renames.
Install it on the core host using the [desktop setup guide](../packaging/desktop-sandbox/README.md).

| Platform or backend | Evidence on this branch |
|---|---|
| Linux x86-64, bubblewrap and FUSE | An attached RPC client compiled and ran a C program with a private file excluded from the workspace. A separate native test checked cancellation of a detached child. |
| Linux arm64, Raspberry Pi 4 Model B Rev 1.1 | On Debian 13.5 with kernel `6.18.34+rpt-rpi-v8`, bubblewrap 0.12.0 and fusermount3 3.17.2, the native fixtures verified file access limits, isolation from a host TCP listener and cancellation of a detached child. An attached RPC client compiled and ran C code with GCC 14.2.0. |
| Linux Landlock | The Linux 5.15 acceptance host exposed ABI 1. Its filesystem rules alone cannot implement network isolation or mediate operations against live session membership. |
| macOS | Apple silicon uses the macFUSE kernel backend with vnode name caching disabled and a Seatbelt supervisor. Native qualification requires a prepared runner with the kernel extension approved. FSKit failed host-created file visibility after a missing lookup on macOS 26.7 with macFUSE 5.5.0. |
| Windows | A per-call AppContainer uses a WinFsp workspace and the process-tree Job Object. The strict Windows job qualifies the installed backend. |
| Linux x86-64, QEMU/KVM | Verified an offline Docker build, container run, artifact import and cancellation of a job with a detached container on an Ubuntu 22.04 host. |

On the Linux x86-64 acceptance host, three 12-iteration runs of `BenchmarkOfflineShell` measured 23–29 ms per sandboxed `true` call and 1.7–1.9 ms per host call.
On the Raspberry Pi 4, three runs of the same benchmark with 12 iterations each reported median run averages of 6.49 ms on the host and 66.88 ms in the sandbox.
The extra 60.39 ms per sandboxed `true` call includes creating and releasing the workspace mount and starting the isolated shell.
A complete Docker fixture took about 75 seconds on this KVM host, including guest startup, build, container run, shutdown and artifact import.
Use a timeout that covers the whole job.

## Desktop acceptance

The [desktop workflow](../.github/workflows/desktop-shell.yml) runs `TestNativeShellAcceptance` through an attached RPC client on macOS and Windows.
Pull requests and manual runs require an offline native compilation, isolation, live workspace updates and cancellation to pass independently on both native runners.
Clean hosted runners verify refusal when the helper is missing.
On macOS the job reports loaded kernel extensions and tests the macFUSE kernel backend.
The installed helper must mount, read and unmount a test workspace, and observe host-created files both with and without a preceding missing-file lookup.
On Windows the job first reads a text marker and starts a probe in a temporary NTFS directory with read and execute access for the test AppContainer.
It then repeats each operation against identical files on WinFsp and checks access between the two working directories using the same AppContainer.
The live workspace test acts as an editor: it reads a generated file while the command is still running, writes a reply back to the command and verifies that the generated file survives a failed command.

| `HINT_TEST_NATIVE_SHELL` | Required result |
|---|---|
| `unavailable` | The core reports isolation as unavailable and refuses an execute call in yolo mode before it can create a marker file. |
| `required` | A workspace program and its child read and write allowed files, cannot access protected files or the host TCP listener, and both exit after the client cancels their turn with the child in its own process group. |

A missing desktop backend fails the required job.
To reproduce it locally, set `HINT_TEST_NATIVE_SHELL=required` on the target machine and run `go test -v -count=1 -timeout=3m -run '^TestNativeShellAcceptance$' ./cmd/hint`.
With the same environment, run `go test -v -count=1 -run '^TestWinFspAppContainerControl$' ./internal/sandbox` on Windows to compare the two working directories.
On macOS, approve the kernel extension using the [desktop setup guide](../packaging/desktop-sandbox/README.md), restart, and run `go test -v -count=1 -timeout=90s -run '^TestMacFUSEWorkspaceMount$' ./internal/sandbox` from Terminal with the same environment.
Use `unavailable` on a machine without a backend to check the refusal separately.
The Linux CI job also runs the shared filesystem and network fixture and checks cancellation with its PID-namespace fixture.

The positive macOS job requires a disposable Apple silicon runner image with macFUSE installed, its kernel extension approved, and macOS restarted.
An ordinary GitHub-hosted runner cannot complete the required interactive approval and restart during a job.
Give the prepared runner a unique label and set the repository Actions variable `HINT_MACOS_SANDBOX_RUNNER` to that label.
Without that variable the macOS acceptance job fails with setup instructions.
Use a fresh VM from that image for each PR job, with the Xcode command line tools and passwordless installation privileges available to the runner.
The workflow builds and installs the Hint helper from the checkout being tested.

## Host commands

A host shell runs with the core user's OS privileges and the existing filtered process environment.
It can access the user's files, credentials and local services.
The execute confirmation mode still applies.
A failed sandboxed command is never repeated automatically.

| Operator action | Effect |
|---|---|
| `/sandbox once <exact command>` | Return to sandboxed execution and preview one host command in the primary root. |
| `/sandbox confirm` | Authorize that exact command once in the next turn on this connection, within two minutes of preview, with a foreground shell timeout of at most 60 seconds. |
| `/sandbox host` | Run native shell calls on the core host for this connection and session. |
| `/sandbox on` | Cancel pending grants and restore the sandbox default. |
| `hint --host-shell -p '…'` | Explicitly request host execution for an unattended invocation. |
| `hint serve --allow-host-shell` | Permit authenticated clients to request host execution on this server. |

Reading `/sandbox status` repeats the pending preview on its originating connection.
A host command can start services or detached work that continues after the foreground shell exits.
Use the isolated runtime for a job whose descendants must end with the call.

The default socket server refuses host grants.
A new connection, session change or fork starts with sandboxed execution.
Explicit native sandbox and Docker calls both preserve the isolation requested by the agent.
In an unattended harness already confined by its operator, select host execution explicitly when adopting this version of Hint.
The existing Harbor adapter pins its baseline binary and arguments to a previous release.

## Docker workloads

The experimental Docker runtime on Linux x86-64 uses a private virtual machine per call.
Installation and acceptance require a prepared guest image and KVM.
See the [guest setup and artifact contract](../packaging/docker-sandbox/README.md).
