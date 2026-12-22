# Sandbox implementation comparison

> Historical research snapshot from 2026-12-12, before [PR #151](https://github.com/mrYush/hint/pull/151).
> References below to the current branch, existing implementation, proposed replacement and remaining decisions describe that snapshot, not today's `develop`.
> The [current sandbox decision](shell-sandbox-redesign.md) uses a filtered synchronized copy, not the direct workspace access proposed here.
> [Issue #185](https://github.com/mrYush/hint/issues/185) tracks review and a user-workflow comparison; this report is not evidence that native qualification is complete.

Status: Research report, 2026-12-12; no replacement backend is implemented or qualified by this report.
Owner: [WP2.14](phase-2-memory-mcp.md#wp214--shell-sandbox), [issue #142](https://github.com/mrYush/hint/issues/142), branch `dev/wp2.14-shell-sandbox`, [PR #150](https://github.com/mrYush/hint/pull/150).
Related historical proposal: [Shell sandbox installation and policy redesign](shell-sandbox-redesign-proposal-2026-12-12.md).

## Scope and evidence

This report compares all ten harnesses discussed during the WP2.14 redesign: Codex, Claude Code, Gemini CLI, Cursor, GitHub Copilot, OpenCode, OpenHands, Hermes Agent, Kimi Code, and DeepSeek Harness.
Docker Sandboxes, Microsoft MXC, and Anthropic sandbox-runtime are included separately as execution infrastructure rather than additional harnesses.
Hint's existing implementation is the baseline, not a qualified replacement.
This is a bounded comparison of these products, not a census of every coding agent.

Evidence consists of official product documentation, upstream architecture descriptions, selected source paths, and Hint's existing recorded native results.
No competing product was installed, benchmarked, or subjected to adversarial execution tests for this report.
An upstream implementation claim is not independent proof that every escape is prevented.
Development-branch source describes the inspected source state and may differ from a published package or installed desktop version.
Where support is not established by the reviewed material, the report says so rather than assuming equivalent behavior.

| Evidence label | Meaning |
|---|---|
| Documented | An official product guide or architecture document describes the behavior. |
| Source inspected | A relevant implementation or shipped configuration was read; this is not a full code audit. |
| Hint evidence | Results already recorded in this repository or supplied during PR #150 diagnosis. |
| Recommendation | A proposed decision for Hint, requiring implementation and native qualification. |

## Main findings

Ordinary local shell isolation does not inherently require a virtual filesystem or third-party filesystem driver.
Several inspected products restrict processes that access the real workspace, using different operating-system mechanisms behind a common policy interface.
This supports evaluating the driver-free direction for Hint, but does not establish equivalence to Hint's current filtered workspace semantics.

The decisive comparison is the combination of read restrictions, write restrictions, network restrictions, process lifetime, and the operations covered by the boundary.
A product with write confinement and unrestricted reads cannot satisfy Hint's private-file requirement merely because its mode is called `workspace-write`.
Likewise, an HTTP proxy is not an enforced network boundary when a process can connect directly or use a host service on its behalf.

Windows needs its own qualification decision.
The alternatives include WSL2, native account/token/ACL isolation, newer MXC process containment, and a VM.
They have different compatibility, administrative setup, and persistent host-state costs.
No single reviewed implementation establishes Hint's full policy across every supported OS and filesystem.

## What is being isolated

| Mechanism | What it provides | What must not be inferred |
|---|---|---|
| Approval rules | A decision before an operation starts. | Restrictions on arbitrary syscalls after an approved program starts. |
| File-tool path checks | Checks on operations routed through that tool. | Equivalent restrictions on shell, plugins, hooks, or MCP servers. |
| Worktree or copied directory | Separate project state and easier change review. | Process, credential, or network isolation. |
| Native process sandbox | Kernel-enforced restrictions on the covered processes. | Protection for the unsandboxed orchestrator or all other tools. |
| Container | An execution environment with configured mounts, namespaces, and privileges. | A separate kernel on a native Linux host, or offline networking by default. |
| gVisor | A userspace kernel mediating container operations. | Universal syscall compatibility or automatic policy correctness. |
| MicroVM or VM | A separate guest kernel and an explicit host/guest boundary. | Safety of writable host shares, forwarded credentials, or host integrations. |
| Remote executor | Execution on another machine or service. | Restricted privileges on that machine without additional containment. |

These distinctions are the analytical framework for the comparisons below.
The specific implementations and qualifications are linked in each product entry.

## Platform and execution matrix

| Harness or layer | macOS local execution | Linux local execution | Windows execution | Evidence |
|---|---|---|---|---|
| Codex | Seatbelt. | bubblewrap and seccomp. | MXC on compatible systems; legacy elevated/unelevated backends; Linux backend in WSL2. | [Platform guide][codex-security], [Windows guide][codex-windows]. |
| Claude Code | Seatbelt-based Bash sandbox. | bubblewrap-based Bash sandbox. | Product documentation directs sandbox users to WSL2. | [Overview][claude-overview], [setup][claude-setup], [runtime][srt]. |
| Gemini CLI | Seatbelt or container. | Docker/Podman, optional runsc, experimental LXC/LXD. | Container options and a documented native Windows mode. | [Sandbox guide][gemini]. |
| Cursor | Seatbelt. | Landlock and seccomp with filesystem overlays. | WSL2 in the published architecture. | [Engineering article, 2026-02-18][cursor]. |
| GitHub Copilot | MXC Seatbelt backend. | MXC bubblewrap backend. | Native containment on sufficiently recent Windows 11. | [Local sandbox guide][copilot-local]. |
| OpenCode | Local process; external isolation optional. | Same. | Same security model; host installation compatibility is separate. | [Security policy][opencode-security]. |
| OpenHands | Host backend or container/remote deployment. | Host, Docker/Kubernetes, or managed backend. | Deployment-dependent; Docker guide uses Docker Desktop. | [Canvas architecture][openhands-architecture], [Docker deployment][openhands-docker]. |
| Hermes Agent | Local or selected executor. | Local or selected executor. | Local or selected executor; no uniform native OS boundary established here. | [Backend security comparison][hermes-security]. |
| Kimi Code | Ordinary local shell or configured executor. | Same. | Git Bash locally; configured remote targets also supported. | [Bash source][kimi-bash], [installation][kimi-readme], [remote environments][kimi-remote]. |
| DeepSeek Harness | Seatbelt. | bubblewrap, then Landlock if usable. | Restricted token, Low Integrity, and ACL grants. | [Local backend][deepseek-local]. |
| Docker Sandboxes | MicroVM on supported Apple silicon Macs. | MicroVM with KVM on supported hosts. | MicroVM with Windows Hypervisor Platform. | [Installation][docker-install], [security model][docker-security]. |

Cursor's row records its dated published architecture, not a claim that every later build has identical internals.
The native Windows implementation in a library must not be substituted for the documented platform support of a consuming product.

## Access and defaults matrix

The table describes ordinary documented modes or the inspected default configuration, not the strongest possible custom deployment.

| Product | Filesystem boundary | Network boundary | Coverage or default caveat |
|---|---|---|---|
| Codex | Workspace writes; configurable read permissions and exclusions. | Normally disabled for local agent commands. | Approval and sandbox settings are separate; Windows fallback guarantees differ. [Sources][codex-security] [Windows][codex-windows]. |
| Claude Code | Workspace/temp writes; broad reads with credential exclusions. | Allowed destinations through sandbox controls. | Opt-in; shell tools are covered, while other operations remain outside. [Overview][claude-overview] [reference][claude-reference]. |
| Gemini CLI | Depends on backend and profile. | Default macOS `permissive-open` permits network. | Tool-level and whole-process modes differ. [Guide][gemini]. |
| Cursor | Generated workspace policy and ignore handling. | Broader access can require approval. | Exact default policy for every current client was not established. [Architecture][cursor]. |
| Copilot | Deny-by-default policy with automatic project, runtime, and toolchain grants. | Configurable; Windows proxy guarantees differ. | Local sandboxing is off by default; local MCP/LSP are sandboxed by default when enabled. [Overview][copilot-local] [filesystem][copilot-filesystem]. |
| OpenCode | No built-in OS sandbox. | No built-in agent sandbox. | Permissions are explicitly described as UX controls. [Security policy][opencode-security]. |
| OpenHands | Selected host/container/managed deployment. | Deployment policy. | Canvas itself is not a sandbox. [Architecture][openhands-architecture]. |
| Hermes | Local mode has no OS isolation; Docker/cloud modes provide separate environments. | Backend/configuration-dependent. | File-tool guards do not confine terminal commands. [Security][hermes-security]. |
| Kimi Code | Local permission checks; optional separate execution environment. | No local OS network fence established in inspected launch path. | Approval mode is not kernel containment. [Local process][kimi-process] [permissions][kimi-permissions]. |
| DeepSeek Harness | Primarily write confinement; Windows explicitly partial. | Outside the sandbox mode contract. | Default bundle uses `workspace-write` plus approval. [Contract][deepseek-contract] [bundle][deepseek-bundle]. |
| Docker Sandboxes | Guest filesystem plus explicitly shared resources. | Host-mediated network policy. | Writable shares and host integrations remain intentional authority. [Security][docker-security]. |

## Product findings

### Codex

The local model separates OS enforcement from permission escalation.
It is a useful reference for exposing readable/writable roots, offline execution, and a command that exercises the sandbox directly.
The current Linux mechanism is bubblewrap plus seccomp; treating the historical Landlock command alias as proof of the current backend would be misleading. [Security guide][codex-security].

Windows MXC avoids the legacy administrator-approved account/firewall setup on compatible hosts.
The elevated legacy backend requires setup authorization, while commands themselves remain unprivileged.
The unelevated fallback has weaker network protection and lacks denied-read support.
MXC availability depends on specific Windows capabilities, and a fallback acceptable to Codex is not automatically acceptable to Hint. [Windows guide][codex-windows].

Hint implication: adopt separate policy and approval concepts, but qualify a Windows backend against required capabilities rather than merely copying a product preset.

### Claude Code

Bash sandboxing is opt-in and covers Bash, PowerShell, Monitor, their descendants, and subagents using those tools.
The product explicitly does not present this feature as a boundary containing the entire agent; its documentation recommends an enclosing container or VM when that is required. [Overview][claude-overview].

The reference documents broad reads, inherited environment variables, and selected default credential exclusions.
Built-in file tools and other unsandboxed paths have different enforcement.
It also documents Linux/WSL limitations for protected locations created or replaced after command startup. [Reference][claude-reference].

macOS uses built-in facilities, while Linux/WSL require sandbox dependencies. [Setup][claude-setup].
Hint implication: borrow the low-friction macOS installation, but do not assume that shell isolation alone contains every agent capability or that startup masks protect future files.

### Gemini CLI

Gemini offers a particularly broad selection: Seatbelt, Docker/Podman, native Windows, runsc, and experimental LXC/LXD.
The macOS default permits broad reads and networking while restricting writes; stricter and proxied profiles are separate choices.
Tool sandboxing and sandboxing the whole CLI have different boundaries.
runsc requires Linux, Docker, and runtime setup; LXC requires an existing running container.
The Windows guide records persistent Low Integrity labels applied using `icacls`. [Sandbox guide][gemini].

The reviewed Windows section is insufficient to establish a complete read/network/cleanup guarantee.
Hint implication: selectable environments are useful, but a large backend menu increases the support matrix and does not eliminate per-backend acceptance tests.
Persistent workspace permission changes need an explicit product decision.

### Cursor

The engineering account describes a common API with platform-specific implementations.
On Linux, overlay mounts and Landlock-denied copies support ignored files; this is more than allowing a directory through Landlock.
On macOS, policy generation includes protected project metadata.
The Windows implementation described there uses WSL2. [Architecture][cursor].

Hint implication: exclusions inside an otherwise writable project are a first-class policy problem.
WSL2 is a viable Linux execution option, but does not preserve native Windows toolchain behavior.
No independent startup-overhead or escape-resistance measurements were collected here.

### GitHub Copilot

Copilot delegates native policy application to MXC.
Its documented baseline is macOS 15+, Linux with bubblewrap and additional networking prerequisites, and recent Windows 11 capabilities.
Windows host filtering/proxying can depend on programs honoring proxy settings, unlike the documented enforced proxy path on macOS/Linux. [Local sandbox guide][copilot-local].

Shell/search processes and local MCP/LSP processes receive OS enforcement.
Built-in file tools instead apply software checks in the CLI.
Policy generation grants development tools and supporting paths automatically, which improves compatibility but broadens the effective readable surface. [Filesystem policy][copilot-filesystem].

Cloud sessions are a separate Linux execution service with cloned repositories and retained session state.
They do not share the local sandbox's settings or mean live access to arbitrary local files. [Cloud guide][copilot-cloud].

Hint implication: investigate reusable native containment, expose the resolved grants, and keep remote execution a distinct mode.

### OpenCode

The project's security policy explicitly says that OpenCode does not sandbox the agent and that its permission system is not security isolation.
It recommends Docker or a VM for that requirement and excludes external MCP behavior from its boundary. [Security policy][opencode-security].

This is a coherent product choice with minimal native sandbox setup, but it does not meet Hint's currently recorded private-file and offline-shell requirements.
Adopting it would be a change of security contract, not an implementation simplification with equivalent protection.

### OpenHands

Current Agent Canvas documentation separates the browser client, Agent Server, automation, and the selected workspace.
A host-process backend executes directly on its host; a remote host is still not automatically a restricted environment.
Docker/Kubernetes and managed services provide their configured execution boundaries. [Architecture][openhands-architecture].

The Docker distribution shares only the configured resources, but its example mounts project directories and persistent settings/state.
The guide's optional privileged mode for nested Docker substantially weakens host isolation. [Docker deployment][openhands-docker].

Legacy documentation describing Docker as a universal default should not be used to characterize every current Canvas installation.
Hint implication: separate orchestration from execution, and isolate Docker workloads without granting the ordinary shell the host Docker socket or broad kernel privileges.

### Hermes Agent

The security guide distinguishes unrestricted local execution from SSH, container, and cloud backends.
Its file-tool guards are explicitly not a boundary around terminal commands.
Docker configuration drops capabilities and adds selected ones back, sets no-new-privileges, and limits process/resources.
Network access is independently configurable; container selection alone is not an offline guarantee.
Credential forwarding is another explicit policy surface. [Security guide][hermes-security].

Hint implication: an execution-provider interface can cover Docker and remote services, but every provider must declare capabilities rather than inherit a generic “sandboxed” label.
Do not copy an approval bypass justified only by a backend name.

### Kimi Code

The inspected Bash tool starts the configured shell with `-c`; the local process service uses ordinary child-process spawning.
No Seatbelt, namespace, or token wrapper appears in this local execution path. [Bash implementation][kimi-bash] [process service][kimi-process].

Permission modes determine which tool calls need confirmation.
They do not establish OS confinement of an approved program. [Permission guide][kimi-permissions].

SSH, Docker, and custom executors can move file/shell execution elsewhere while model requests and session credentials stay local.
The executor must be prepared; lost connectivity does not silently execute remotely intended commands on the host.
Web tools, hooks, and some MCP integrations remain local, and Windows descendant cleanup has documented limitations. [Remote environments][kimi-remote].

Hint implication: the executor split and no-local-fallback rule are useful patterns; ordinary local approval mode does not meet Hint's shell isolation contract.

### DeepSeek Harness

The inspected default bundle enables `workspace-write` and approval.
Its local provider chooses Seatbelt, bubblewrap/Landlock, or a Windows ACL runner and refuses unavailable confinement. [Default bundle][deepseek-bundle] [local provider][deepseek-local].

The contract describes file effects, not network isolation.
The Seatbelt profile allows other operations and denies writes except approved roots; the Linux bubblewrap profile exposes the host tree read-only with writable exceptions. [Contract][deepseek-contract] [profiles][deepseek-profiles] [bubblewrap][deepseek-bwrap].

Windows uses a write-restricted token, Low Integrity, capability grants, and a kill-on-close Job.
Reads and networking remain outside that restriction.
The package records partial enforcement, hard-link aliasing, child-pipe compatibility limits, and standing workspace ACL/label changes that survive sessions.
The retained Low label can permit other same-user Low Integrity processes to modify that workspace. [Windows implementation notes][deepseek-windows].

Hint implication: reuse the distinction between unavailable, denied, and partially enforced policies.
The existing Windows design is not an equivalent substitute for Hint's required read/network boundary or its goal of preserving workspace permissions.

## Execution infrastructure and reuse

### Docker Sandboxes

This is an external execution layer for multiple agents, not evidence that each integrated harness has its own sandbox.
The primary boundary is a microVM with its own kernel and Docker daemon.
Direct mode shares the host working tree; clone mode uses a private working copy.
Host MCP integrations and forwarded resources remain outside or across that boundary. [Security model][docker-security].

The current `sbx` installation does not require Docker Desktop or Docker Engine.
It supports macOS 14+ on Apple silicon, Windows 11 x64 with Hypervisor Platform for local execution, and supported Ubuntu 24.04+ systems with KVM.
Windows feature activation requires elevation; Linux needs KVM access.
Docker sign-in is part of the documented workflow. [Installation][docker-install].

Hint implication: an optional VM mode can isolate package installation and Docker execution, but adds virtualization requirements and a Linux guest toolchain.
It should not be the prerequisite for every ordinary local command.

### Microsoft MXC

MXC provides multiple containment backends behind Rust, .NET, and Node SDKs, with standalone JSON-driven executors also documented.
Its native defaults are ProcessContainer on compatible Windows, bubblewrap on Linux, and Seatbelt on macOS; other backends have separate availability and maturity.
The SDK listing does not include Go, so Hint needs a reviewed helper protocol or integration layer. [Repository overview][mxc].

The repository is MIT-licensed. [License][mxc-license].
Windows support must be checked against the exact required capability and OS build rather than inferred from the name “Windows 11.” [OS support][mxc-os].
Review runtime assets, updates, signing, diagnostics, and telemetry before selecting it as a shipped dependency.
Its README documents required telemetry in eligible Windows builds, so dependency evaluation also includes that behavior. [Repository overview][mxc].

### Anthropic sandbox-runtime

The standalone runtime offers a CLI/library with Seatbelt, bubblewrap, and proxy mediation.
It describes itself as a research preview and is Apache-2.0-licensed. [Runtime][srt] [license][srt-license].

Its Windows support must be distinguished from Claude Code's documented WSL2 support.
The alpha account/WFP backend needs an elevated setup and documents network residuals involving token impersonation and system services.
An experimental MXC backend avoids account/ACL setup, but has capability and tool-compatibility constraints, including MSYS2 startup limitations in the reviewed source.
Neither is an established drop-in implementation of Hint's Windows contract. [Runtime Windows sections][srt].

Hint implication: prototype reusable runtime integration against the same tests as an in-house launcher.
An existing library reduces implementation work; it does not remove responsibility for policy, lifecycle, compatibility, or support.

## Hint baseline and migration implications

The current branch is based on commit `98ce10b089fb8843df5946fca15aed168d6a0779` with additional uncommitted changes.
Linux uses bubblewrap plus a filtered FUSE workspace; macOS uses a macFUSE workspace plus Seatbelt; Windows uses WinFsp plus a per-job AppContainer and Job Object.
The filtered view excludes hidden entries, links, special files, other volumes, and protected paths through core checks. [Current guide](../shell-sandbox.md), [owning phase](phase-2-memory-mcp.md#wp214--shell-sandbox).

| Existing observation | Established result | Limit of that evidence |
|---|---|---|
| Linux desktop and Raspberry Pi native fixtures | Recorded file/network restrictions, build execution, and descendant cancellation. | Applies to those environments and the existing design. |
| macOS 26.7 FSKit HostWrite diagnostic | A previously missing name remained ENOENT without another Getattr; a name without prior lookup was visible. | Locates the stale-lookup behavior before the helper callback; does not qualify a replacement backend. |
| macFUSE kernel backend | Proposed fix uses `novncache`; installation requires kernel-extension approval. | Passing native acceptance is still pending in the recorded state. |
| Windows access corrections | Network-volume and launcher changes are present with controls. | Native confirmation remains pending; cross-compilation is not launch evidence. |

The current disposition and remaining evidence are recorded in [WP2.14](phase-2-memory-mcp.md#wp214--shell-sandbox).
The convenient-installation requirement is accepted, but changing hidden-file handling, root semantics, or Windows protection still needs a concrete policy decision.
This comparison does not tick native acceptance gates or declare PR #150 complete.

## Recommended direction for Hint

### Ordinary shell execution

Use a common policy contract over native platform backends and direct workspace access.
Make readable roots, writable roots, exclusions, private scratch space, network mode, and authority revision explicit.
Keep file tools under their existing rooted checks and enumerate which other tools execute outside the shell boundary.
Report capabilities individually rather than collapsing them into a single “secure” flag.

On macOS, prototype direct Seatbelt access with a packaged supervisor.
On Linux, reuse the existing namespace lifecycle and evaluate direct mounts without the FUSE view.
On Windows, compare compatible MXC process containment with an AppContainer/LPAC candidate using real native tests before choosing a supported baseline.
WSL2 can be an explicit Linux environment, but must not be presented as native Windows execution.

Do not implement automatic fallback that drops required read or network restrictions.
A backend that cannot express the requested policy must return an actionable unsupported result before executing the command.
The owner decision about allowing one ordinary installer authorization remains open; this report does not settle it.

### Optional execution environments

Keep container/VM workloads separate from ordinary shell execution, especially when the agent needs Docker itself or package installation privileges.
Consider SSH/cloud execution later through an environment interface with explicit file transport, credentials, lifecycle, and network semantics.
Failure to contact a remote executor must never change execution to the local host.
Keep native, Linux-guest, and remote toolchain compatibility visible in the product.

### Candidate disposition

| Candidate | Disposition for Hint | Required evidence before adoption |
|---|---|---|
| Direct Seatbelt | Preferred macOS prototype. | Protected descendants, later-created secrets, aliases, runtime access, and full process cleanup. |
| Existing bubblewrap without FUSE | Preferred Linux prototype. | Equivalent approved scope, namespace availability, aliases/mounts, and Pi compatibility. |
| MXC | Evaluate reusable SDK/executor, particularly Windows. | OS capabilities, policy parity, native toolchains, helper packaging, lifecycle, and telemetry choice. |
| AppContainer/LPAC | Retain as a Windows feasibility comparison. | Direct NTFS child startup, read/network enforcement, scoped grants, and non-destructive cleanup. |
| Anthropic runtime | Evaluate as a reusable execution layer. | Same policy tests; Windows limitations and runtime/packaging costs. |
| WSL2 | Optional Linux execution environment. | Explicit setup and workspace-sharing contract; no native Windows promise. |
| VM/container | Optional stronger environmental separation. | Safe sharing, credentials, network policy, nested builds, and cancellation. |
| Approval-only local shell | Explicit host-execution mode only. | Clear consent; cannot satisfy mandatory sandbox requests. |

## Qualification plan

The following is a proposed shared test matrix, not a claim that the compared products passed it.

| Dimension | Required checks |
|---|---|
| Installation | Clean machine, ordinary user, missing dependencies, upgrade, managed-host restrictions, and unsupported OS versions; record every elevation or restart requirement. |
| Workspace behavior | Build/test fixture, dirty and untracked files, host-to-shell and shell-to-host writes, both missing-lookup histories, and writes surviving failure/cancellation as specified. |
| Read confidentiality | Unrelated private files, core state, undo snapshots, in-project secrets, inherited descriptors, environment credentials, and files created/replaced after launch. |
| Write scope | Outside roots, nested denied paths, Git hooks/config, caches, multiple roots, and attempts through another tool or host integration. |
| Aliases and races | Symlinks, hard links, junctions/reparse points, case aliases, root rename/replacement, mount crossings, and changes during execution. |
| Networking and IPC | TCP/UDP, IPv4/IPv6, DNS, loopback/LAN, direct connections ignoring proxy settings, host sockets/pipes, and service-mediated access. |
| Process lifetime | Shell, child, detached grandchild, normal exit, timeout, cancellation, core disconnect, and executor crash; verify no surviving job authority. |
| Windows state | ACL inheritance, workspace labels, overlapping sessions, interrupted setup, cleanup, and concurrent user permission edits without stale whole-tree restoration. |
| Toolchains | System and per-user installations, Git, Go, Python, Node/package managers, native Windows children, pipes, and private cache behavior. |
| Control plane | Hooks, local/remote MCP, LSP, web tools, subagents, approval escalation, and policy mutation; identify their execution world and authority explicitly. |
| CI | Required native jobs fail when the backend is unavailable; separate mocked/unit coverage, cross-builds, and real OS evidence. |

Measure time to the first successful isolated build, command startup latency, peak memory, install size, and cleanup time on the same fixtures.
Do not publish performance rankings from incomparable vendor examples or unmeasured architectural assumptions.
Re-run qualification for changed OS capabilities, runtime dependencies, and policy translation.

## Source snapshot and remaining uncertainty

All web documents were reviewed on 2026-12-12; they are living sources and can change.
The following upstream branch heads were recorded during the review for reproducibility.
The product entries distinguish source inspection from documentation-only evidence; no release-wide verification is implied.

| Repository | Branch | Recorded revision |
|---|---|---|
| MoonshotAI/kimi-code | main | `2c23a7cce15492b98874c4aa4d1d850dec0cfee1` |
| deepseek-ai/deepseek-harness | master | `741a7ae1a55f760398cf93ae3fd9dbd97cb07e90` |
| anomalyco/opencode | dev | `2f7773037bee39775b9e071342a68f83664b06fd` |
| OpenHands/docs | main | `0a620676f69e2a8e6e1b08370e1120b53c375d1b` |
| NousResearch/hermes-agent | main | `3bfec1d909b981c2ff92dfe35fd78dca6cdf5871` |
| anthropics/sandbox-runtime | main | `0bbebed0aa9a8e628dc4df8bc30293550a1988eb` |
| microsoft/mxc | main | `50a71480700dff73b990691cbd945b36edce9147` |

Remaining work is experimental: exact supported OS/filesystem baselines, native Windows feasibility, future-file exclusion semantics, cleanup after crashes, and integration costs for a CGO-free Go core.
The report supports the replacement evaluation; it does not authorize or certify a dependency change.

[codex-security]: https://learn.chatgpt.com/docs/agent-approvals-security
[codex-windows]: https://learn.chatgpt.com/docs/windows/windows-sandbox
[claude-overview]: https://code.claude.com/docs/en/sandboxing
[claude-setup]: https://code.claude.com/docs/en/sandbox-setup
[claude-reference]: https://code.claude.com/docs/en/sandbox-reference
[gemini]: https://geminicli.com/docs/cli/sandbox/
[cursor]: https://cursor.com/blog/agent-sandboxing
[copilot-local]: https://docs.github.com/en/copilot/concepts/security-governance-and-network-settings/about-cloud-and-local-sandboxes
[copilot-filesystem]: https://docs.github.com/en/copilot/concepts/security-governance-and-network-settings/understanding-local-sandboxing
[copilot-cloud]: https://docs.github.com/en/copilot/concepts/security-governance-and-network-settings/about-cloud-sandboxes
[opencode-security]: https://github.com/anomalyco/opencode/blob/2f7773037bee39775b9e071342a68f83664b06fd/SECURITY.md
[openhands-architecture]: https://github.com/OpenHands/docs/blob/0a620676f69e2a8e6e1b08370e1120b53c375d1b/openhands/usage/agent-canvas/architecture.mdx
[openhands-docker]: https://github.com/OpenHands/docs/blob/0a620676f69e2a8e6e1b08370e1120b53c375d1b/openhands/usage/agent-canvas/backend-setup/docker.mdx
[hermes-security]: https://github.com/NousResearch/hermes-agent/blob/3bfec1d909b981c2ff92dfe35fd78dca6cdf5871/apps/docs/content/en/user-guide/security.md
[kimi-readme]: https://github.com/MoonshotAI/kimi-code/blob/2c23a7cce15492b98874c4aa4d1d850dec0cfee1/README.md
[kimi-bash]: https://github.com/MoonshotAI/kimi-code/blob/2c23a7cce15492b98874c4aa4d1d850dec0cfee1/packages/agent-core-v2/src/agent/tools/os/bash/bashTool.ts
[kimi-process]: https://github.com/MoonshotAI/kimi-code/blob/2c23a7cce15492b98874c4aa4d1d850dec0cfee1/packages/agent-core-v2/src/os/backends/node-local/hostProcessService.ts
[kimi-permissions]: https://moonshotai.github.io/kimi-code/en/guides/interaction.html
[kimi-remote]: https://www.kimi.com/code/docs/en/kimi-code-cli/guides/remote-environment.html
[deepseek-local]: https://github.com/deepseek-ai/deepseek-harness/blob/741a7ae1a55f760398cf93ae3fd9dbd97cb07e90/packages/sandbox/sandbox-local/README.md
[deepseek-contract]: https://github.com/deepseek-ai/deepseek-harness/blob/741a7ae1a55f760398cf93ae3fd9dbd97cb07e90/docs/subsystems/sandbox.md
[deepseek-bundle]: https://github.com/deepseek-ai/deepseek-harness/blob/741a7ae1a55f760398cf93ae3fd9dbd97cb07e90/packages/bundle/base/cordis.patch.yml
[deepseek-profiles]: https://github.com/deepseek-ai/deepseek-harness/blob/741a7ae1a55f760398cf93ae3fd9dbd97cb07e90/packages/sandbox/sandbox-local/src/profiles.ts
[deepseek-bwrap]: https://github.com/deepseek-ai/deepseek-harness/blob/741a7ae1a55f760398cf93ae3fd9dbd97cb07e90/packages/util/bwrap/README.md
[deepseek-windows]: https://github.com/deepseek-ai/deepseek-harness/blob/741a7ae1a55f760398cf93ae3fd9dbd97cb07e90/packages/sandbox/sandbox-windows-acl/README.md
[docker-security]: https://docs.docker.com/ai/sandboxes/security/
[docker-install]: https://docs.docker.com/ai/sandboxes/install/
[mxc]: https://github.com/microsoft/mxc/blob/50a71480700dff73b990691cbd945b36edce9147/README.md
[mxc-license]: https://github.com/microsoft/mxc/blob/50a71480700dff73b990691cbd945b36edce9147/LICENSE.md
[mxc-os]: https://github.com/microsoft/mxc/blob/50a71480700dff73b990691cbd945b36edce9147/docs/backends/process-container/os-version-support.md
[srt]: https://github.com/anthropics/sandbox-runtime/blob/0bbebed0aa9a8e628dc4df8bc30293550a1988eb/README.md
[srt-license]: https://github.com/anthropics/sandbox-runtime/blob/0bbebed0aa9a8e628dc4df8bc30293550a1988eb/LICENSE
