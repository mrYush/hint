# Shell sandbox installation and policy redesign

> Historical proposal from 2026-12-12, retained for its requirements and open questions.
> It does not describe the accepted implementation: [PR #151](https://github.com/mrYush/hint/pull/151) selected a filtered synchronized copy rather than direct workspace access.
> Consult the [current decision](shell-sandbox-redesign.md) and [WP2.14](phase-2-memory-mcp.md#wp214--shell-sandbox) for implementation and qualification status.
> [Issue #185](https://github.com/mrYush/hint/issues/185) tracks reconciliation of the remaining questions.

Status: Proposal, 2026-12-12; implementation and native qualification are pending.
Owner: [WP2.14](phase-2-memory-mcp.md#wp214--shell-sandbox), [issue #142](https://github.com/mrYush/hint/issues/142), branch `dev/wp2.14-shell-sandbox`, [PR #150](https://github.com/mrYush/hint/pull/150).
The owner requires convenient use on macOS, Windows and Linux.
This proposal records the replacement direction; it does not claim that the current mount-based implementation satisfies it.
The [harness comparison](sandbox-harness-comparison.md) supplies the broader implementation survey, source snapshots, and reuse tradeoffs behind this evaluation.

## User experience requirements

Installing Hint must prepare ordinary shell isolation without Recovery Mode, reduced boot security, third-party filesystem drivers, manual ACL commands or a reboot.
Normal command execution must not request elevation.
Prefer installation without administrator privileges; whether one ordinary installer authorization is acceptable remains an owner decision.
The application selects and checks the backend automatically, and reports the effective workspace and network permissions in familiar terms.
Opening an existing project must preserve its contents, permissions and the user's ability to work in their editor.
Host writes and command writes remain immediately visible to each other, including after a missing lookup or a failed command.
Compiler installations and package caches need explicit, narrow access rather than a blanket grant to the user's home directory.
An unavailable backend refuses execution with one actionable explanation; it never silently runs with host permissions.
Docker and VM workloads retain separate setup and support status and are not prerequisites for ordinary shell commands.

## Recommended direction

Use the operating system to restrict a process tree accessing the real workspace.
Remove the mandatory FUSE, macFUSE and WinFsp view from the ordinary command path after the replacement passes the policy gates below.
Ship any Hint-specific launcher with the release artifact; users should not compile helpers or install Python wheels to enable ordinary commands.
Retain the CGO-free core and the existing permission checks, environment filtering, bounded output and explicit host-execution consent.

| Platform | Candidate implementation | Installation experience | Qualification gate |
|---|---|---|---|
| macOS | Built-in Seatbelt with a generated workspace policy and a packaged supervisor for the whole process tree. | No macFUSE, Python environment, kernel approval or reboot. | Denied paths and aliases, runtime compatibility, detached descendants and core-disconnect cleanup on supported macOS versions. |
| Linux | Existing bubblewrap launcher with private mount, PID and network namespaces; expose approved directories directly and remove FUSE. | Package-manager installation supplies bubblewrap and any required distribution policy integration. | Unprivileged namespaces, distribution restrictions, protected descendants, mounts, links and cleanup on x86-64 and arm64. |
| Windows | Evaluate AppContainer/LPAC over NTFS with scoped grants and the existing Job Object; compare MXC process isolation on compatible Windows versions before choosing the shipped backend. | Packaged native setup and launcher without WinFsp or manual permission edits. | Command and child startup, read exclusions, TCP/UDP isolation, concurrent-job separation and recovery of access changes. |

Windows is an explicit feasibility gate, not a promise that removing WinFsp resolves the existing NTFS child-launch failure.
AppContainer access uses ACLs as well as token capabilities; adding a SID to the whole project is not by itself a complete isolation policy.
If the compatible Windows implementation needs a dedicated restricted account and firewall setup, evaluate one installer authorization only after the owner accepts that installation model.
Do not silently substitute a restricted token with weaker read or network isolation.
MXC is not a universal Windows baseline: Microsoft's support table covers specific Windows 11 updates, and availability must be probed at runtime.
The current `windows-2022` CI job cannot establish MXC support on Windows 11.
Landlock may supplement Linux isolation, but kernel-dependent rights must be detected and it must not replace required isolation with a best-effort subset.

## Policy decisions before replacement

The current filesystem view performs core checks on filesystem operations and excludes hidden entries, links, special files and other volumes.
A direct directory grant does not reproduce those semantics automatically.
The replacement must describe its own enforceable contract instead of presenting it as an equivalent implementation of `tool.Root`.

| Concern | Proposed contract and required decision |
|---|---|
| Workspace scope | Commands receive explicitly approved read/write roots and explicit exclusions, captured at launch. A project grant covers its ordinary contents; arbitrary files do not become safe merely because they are in that project. |
| Core data and credentials | Hint configuration, sessions, undo data, credentials and unrelated user files remain outside command authority. Include protected descendants when a selected root contains them. Reject a policy the backend cannot enforce. |
| Hidden project files | Replace the blanket hidden-entry exclusion with explicit protection rules only after reviewing the compatibility and security change. Fixtures must cover ordinary dotfiles and in-project secrets. No broader grant is implemented by this proposal. |
| Git | Exercise ordinary status and diff operations. Define Git metadata and hook/config write permissions separately; this proposal does not authorize general Git mutations or writable host hooks. |
| Files created later | Declare whether a deny is an OS-enforced path rule or a launch-time object snapshot. A startup glob scan cannot claim to protect matching files created later. Required credential exclusions must survive creation, replacement and rename, or the backend must refuse that policy. |
| Links and aliases | Test symbolic links, hard links, Windows junctions/reparse points, case aliases and mount crossings against the actual OS policy. A preflight scan alone is not protection against a later swap. Unsupported alias guarantees block qualification. |
| Membership changes | Reuse `Lease.BeginShell` and session turn locking to hold authorized root boundaries until all descendants are reaped. Any supported revocation during execution must terminate and reap affected jobs before publishing the new authority; merely changing the next command's profile is insufficient. |
| Root replacement | Validate identity at launch and test root rename/replacement during execution. Define the allowed object lifetime explicitly; do not claim that a pathname policy continuously pins the original root. |
| Network | Keep offline commands offline for TCP, UDP, IPv4, IPv6 and access to host services, including relevant IPC endpoints. A future proxy mode is separate; proxy environment variables alone cannot enforce it. |
| Process lifetime | Cancellation, timeout, normal completion and core disconnect must leave no surviving descendants, including detached processes. Process groups alone are not sufficient evidence. |

The common policy should represent approved paths, exclusions, runtime read access, private scratch space, network mode and authority revision.
Each backend must either enforce that policy or return a precise unsupported result before the command starts.
File-tool access continues to use its existing rooted checks independently.
The proposed native mode is not a multi-tenant boundary against an administrator or a compromised host OS.
Do not expand filesystem access merely to make a compiler or package manager work; capture the missing requirement and grant only an approved toolchain or private cache.

## Work sequence and evidence

1. Review the policy differences above and settle the installation privilege requirement and supported OS/filesystem matrix.
2. Prototype direct Seatbelt access in a disposable workspace and test the policy with an unprivileged launch on macOS; do not ask users to enable macFUSE for this experiment.
3. Qualify Windows startup and the minimum filesystem/network contract on real Windows, separately from any virtual filesystem; choose the backend based on those results.
4. Adapt Linux namespace mounts and distribution packaging, retaining native x86-64 and Raspberry Pi/arm64 checks.
5. Integrate the common policy and lifecycle with the existing command and workspace code, then migrate one platform at a time.
6. Remove superseded mount helpers and dependencies only after the replacement passes native gates; update installation and support claims in the same change.

Cover a clean install, upgrade, missing dependencies and unsupported host policies without altering global security settings.
Native fixtures must exercise an offline build, a shell and child reading/writing approved files, denied private-file reads and outside writes, host-service isolation and descendant cancellation.
Keep the two HostWrite lookup histories as ordinary visibility tests without making their assertions depend on a FUSE mount.
Add fixtures for protected files created after launch, aliases, overlapping roots, grant changes, user-space toolchains and simultaneous jobs.
Windows setup tests must include interruption, cleanup, inherited ACLs and concurrent user edits; never restore a stale whole-tree ACL snapshot over user changes.
Run the macOS and Linux native fixtures on ordinary hosted runners when their built-in facilities suffice, and retain separate Windows coverage for every advertised backend.
A missing backend in a required native job is a failure, not a skipped success.
Local manual evidence supplements CI for OS versions that hosted runners do not cover.
Measure install steps, administrative prompts, time to the first successful sandboxed build and command startup overhead.

## Disposition of existing work

Preserve the current PR and uncommitted diagnostics while reviewing the replacement.
Further macFUSE approval troubleshooting and WinFsp-specific changes are paused as the default-installation direction is reconsidered.
The existing FSKit ENOENT result remains valid evidence about that backend, not evidence against Seatbelt or direct workspace access.
The kernel-backend macOS tests and the latest Windows access changes remain unqualified; the redesign does not turn them into passing results.
The current manual macOS acceptance procedure remains a description of the existing implementation until it is replaced.
No implementation is removed, committed, pushed or published by this design update.

## Sources checked on 2026-12-12

Codex documents [Seatbelt on macOS](https://learn.chatgpt.com/docs/agent-approvals-security#os-level-sandbox), and Claude Code documents [macOS sandboxing without additional installation](https://code.claude.com/docs/en/sandbox-setup#prerequisites).
[Gemini CLI](https://geminicli.com/docs/cli/sandbox/) also offers built-in Seatbelt; its default read and network permissions differ from Hint's intended offline contract.
[Bubblewrap](https://github.com/containers/bubblewrap#sandbox-security) supplies namespace mechanisms, while the caller remains responsible for the policy and distribution compatibility.
[Landlock](https://docs.kernel.org/userspace-api/landlock.html) documents ABI-dependent rights and limitations.
Microsoft documents [AppContainer setup](https://learn.microsoft.com/en-us/windows/win32/secauthz/implementing-an-appcontainer) and [MXC's OS support matrix](https://github.com/microsoft/mxc/blob/main/docs/backends/process-container/os-version-support.md).
Codex's [Windows sandbox documentation](https://learn.chatgpt.com/docs/windows/windows-sandbox) illustrates separate native implementations and setup requirements; its capability limits are not automatically acceptable for Hint.
