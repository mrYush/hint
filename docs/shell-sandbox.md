# Shell isolation

Hint selects the shell executor on the core host after the existing execute permission check.
The agent can require isolation for one tool call by sending `runtime: "sandbox"`, including when the user has enabled host execution for the session.
The default `shell` runtime follows the user's session setting.
If the core cannot start an isolated command, the agent should explain the reason and continue with file tools where possible.
Chat and file tools work without installing or starting a shell backend.
Use `hint sandbox status` for local dependency diagnostics, `hint sandbox status --connect` for the running core, and `/sandbox` for the current conversation.

## Native shell

The experimental runtime runs shell commands on the core host in a private, filtered copy of the selected project.
The process keeps its native operating system and a restricted set of tools.
The original project is never a writable sandbox mount.
Ordinary commands do not require a filesystem driver, a virtualization service or the Docker workload setup.
On the core host, install the matching [native backend](../packaging/native-sandbox/README.md) from the release archive.
Homebrew and Scoop users also need that helper for isolated desktop shells.
The profile and temporary files of a desktop command stay outside the synchronized project.
The core removes the working copy and temporary profile after completion or cancellation.
If an output remains unreadable at completion, check the [recovery instructions](#project-changes).

| Core host | Required mechanism | Qualification |
|---|---|---|
| Linux amd64 or arm64 | Distribution bubblewrap at `/usr/bin/bwrap`, unprivileged user namespaces, Landlock ABI 1 or later and seccomp | Require the namespace, compiler, RPC and detached-child tests on both architectures. |
| macOS | [Hint Seatbelt supervisor](../packaging/native-sandbox/README.md) with procage 0.8.0 | Require an actual shell, build, editor exchange and detached-child cancellation on macOS. |
| Windows 11 | [Packaged MXC runtime](../packaging/native-sandbox/README.md) with native ProcessContainer support and a kill-on-close Job Object | Require the same checks on an updated client OS. A hosted Windows Server refusal is separate evidence. |
| Android and iOS | Desktop helpers excluded at build time | The mobile core cannot use a desktop host grant. |
| Other hosts | No native implementation | The command fails before execution. |

`hint sandbox status` checks prerequisites.
A positive prerequisite check still requires the OS to accept the policy at launch.
Linux checks namespace creation, Landlock and seccomp against an empty directory before it prepares a workspace.
If the kernel refuses the check on Ubuntu, ask the administrator to verify the [distribution bubblewrap profile](../packaging/native-sandbox/README.md#linux).
On Windows, shell network denial does not disable [Microsoft's MXC diagnostic events](https://github.com/microsoft/mxc/blob/main/docs/telemetry.md) on eligible systems.
An unsupported backend must not run a command as an ordinary host process.
Use [the qualification plan](plan/shell-sandbox-redesign.md) to review exactly what is being tested.

### Project changes

The core pins both roots, checks the session grant, copies ordinary files and directories and rechecks access during synchronization.
It skips dot-prefixed entries, protected paths, symbolic links, files with multiple hard links, special files and other volumes.
The parent project also skips nested Git repositories and separately registered workspace roots.
For example, the default shell has no project `.git` metadata.
Linux and macOS preserve literal colons, backslashes, trailing spaces and trailing periods in ordinary file names.
Windows rejects these spellings within a path component to avoid aliases and alternate data streams.
Do not place secrets in otherwise readable project files.
An offline process can return file contents as command output to the model.
The current limit is 100,000 visible entries and 2 GiB per tree.
A command may require additional temporary disk space.

The initial copy and subsequent transfers preserve regular-file modification times to the precision of the destination filesystem, including changes made by `touch`.
A timestamp-only change updates the existing file so a process can continue writing through an open handle.
If the file's directory is read-only, the core can check timestamp precision in a writable workspace ancestor or in its temporary directory on the same volume.
If the probe confirms that the destination cannot represent the source date, synchronization reports a range error.
If the probe stores a different timestamp from the one observed on the file, synchronization reports a conflict and preserves the file’s timestamp.
If the core cannot verify the discrepancy, it reports the probe error and leaves the observed timestamp in place.
A timestamp update finishes after the core rechecks the grant and file identity.
If that check fails, the core restores the previous time on the open file when its state still matches the update and preserves a subsequent editor change.
If both sides independently reach the same contents and execution mode with different modification times, the project timestamp takes precedence.
During the command the core waits 250 ms before the first synchronization pass and between completed passes.
Scanning and hashing large trees can take longer.
The [workspace timing table](plan/shell-sandbox-redesign.md#workspace-exchange-timing) shows the cost of publishing one changed file at three project sizes.
The IDE can see new files while a command runs and a shell can see subsequent editor writes, even after an earlier missing lookup.
This is polling, with no promise of instantaneous visibility or a consistent multi-file snapshot.
A child can create temporary names in its private directory.
The core rejects attempts to publish a protected path.
If two sides edit the same file differently, the core reports a conflict and stops the command.
The core defers a file that changes while it is being read, continues with other files and retries the busy file.
If an editor or build tool renames or replaces a file between scanning and copying or during a read, the core discards the stale copy and scans again.
At startup and completion it allows three retries before reporting an incomplete copy.
When replacing an existing file, the core checks the displaced content and restores a conflicting editor save.
If another save prevents restoration, keep the current file and compare it with the adjacent `.hint-recovery-*` file named in the error.
After an unexpected core exit, check for these recovery files before resuming.
On Windows or filesystems without native exchange support, the original name can briefly disappear during replacement.
Open writers can still write to an older file after a rename.
Use file tools for precise edits and undo.
Deleting a file in the job does not delete the original.
If the editor deletes a previously synchronized file while the job still has its copy, synchronization reports a conflict.
Once a scan observes the file missing on both sides, a later creation at that name is treated as a new file.
The destination of a rename may appear as an additional file.
On Unix, content edits preserve the destination file's permission bits, with execute bits adjusted when executability changes.
File ownership, extended attributes and ACLs are not synchronized.
Directories and ordinary files are the supported exchange format.

Completed transfers survive a failed shell.
The core makes a final pass on normal process completion, including nonzero exits.
Cancellation stops further transfer and discards unpublished state.
If the final copy fails or times out, the tool reports incomplete synchronization even if the command itself succeeded.
If a regular output is still unreadable after the retries, Hint reports the affected name and tries to retain the file in a private `recovery` directory on the core host.
The error gives the temporary directory path when recovery succeeds.
Inspect the retained files promptly, restore read permission if needed, copy the files you want to keep and remove the recovery directory.
The core keeps the original file permissions and never imports these files automatically.
Inspect the project before retrying a command with side effects.
Changes already published by the shell are outside the file-tool undo journal.
Files read before revocation cannot be recalled.
Do not use this prototype with sensitive projects until qualification is complete.

### Native acceptance

Run the following on an installed target to exercise the attached RPC client.

```sh
HINT_TEST_NATIVE_SHELL=required go test -count=1 -timeout=4m -v -run '^TestNativeShellAcceptance$' ./cmd/hint
```

In PowerShell set `$env:HINT_TEST_NATIVE_SHELL = 'required'` before the same Go command.
Use `unavailable` on clean desktop hosts to verify the refusal path.
On Linux also set `HINT_TEST_BWRAP=/usr/bin/bwrap` and `HINT_TEST_CORE_SANDBOX=1` for the extra namespace and compiler fixtures in [CI](../.github/workflows/ci.yml).
[Native desktop CI](../.github/workflows/native-shell.yml) runs macOS and Windows 11 ARM64 acceptance and separate missing-helper checks.
Use a trusted workflow dispatch for Windows 11 x64 and Linux KVM on disposable runners.
The workflow must exist on the default branch before it can receive a manual dispatch.
The Windows runner needs the label `hint-mxc-disposable` and a clean Windows 11 x64 installation.
The job installs the MSI from the current workflow run.
The KVM runner needs the [offline guest image](../packaging/docker-sandbox/README.md) and label `hint-kvm-disposable`.
The [hardware qualification issue](https://github.com/mrYush/hint/issues/152) tracks these runs and physical Raspberry Pi acceptance.
Each target remains experimental until its own run passes.

## Host commands

A host shell runs with the core user's OS privileges and the existing filtered process environment.
It can access the user's files, credentials and local services.
The execute confirmation mode still applies.
When a prompt is required, it identifies the executor as `native sandbox`, `Docker VM`, `HOST` or `HOST once`.
Only the exact one-use command can consume a `HOST once` grant, and it cannot use or create a remembered command approval.
A failed sandboxed command is never repeated automatically.

| Operator action | Effect |
|---|---|
| `/sandbox once <exact command>` | Return to sandboxed execution and preview one host command in the primary root. |
| `/sandbox confirm` | Authorize that exact command once in the next turn on this connection, within two minutes of preview, with a foreground shell timeout of at most 60 seconds. |
| `/sandbox host` | Run native shell calls on the core host for this connection and session. |
| `/sandbox on` | Cancel pending grants and restore the sandbox default. |
| `hint --host-shell -p '…'` | Explicitly request host execution for an unattended invocation. |
| `hint -r --host-shell` | Request host execution after the first successful selection in the session picker. |
| `hint serve --allow-host-shell` | Permit authenticated clients to request host execution on this server. |

Reading `/sandbox status` repeats a pending preview on its originating connection.
After confirmation it shows the exact one-use command, its directory and the expiry in UTC until the next turn or revocation.
A host command can start services or detached work that continues after the foreground shell exits.
Use the isolated runtime for a job whose descendants must end with the call.

The default socket server refuses host grants.
A new connection, successful session change or fork starts with sandboxed execution.
If session selection fails, the current session retains its shell mode.
When a one-use grant expires while the operator reviews the command, Hint declines to launch it and requests fresh authorization.
Explicit native sandbox and Docker calls both preserve the isolation requested by the agent.
In an unattended harness already confined by its operator, select host execution explicitly when adopting this version of Hint.
The existing Harbor adapter pins its baseline binary and arguments to a previous release.

## Docker workloads

The experimental Docker runtime on Linux x86-64 uses a private virtual machine per call.
Installation and acceptance require a prepared guest image and KVM.
See the [guest setup and artifact contract](../packaging/docker-sandbox/README.md).
