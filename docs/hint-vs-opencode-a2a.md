# Hint and OpenCode for remote agent delegation

This note compares the two agents for a Mac-based orchestrator delegating work to an agent on a corporate virtual workstation (VARM).
The VARM holds the repository, the local OpenAI-compatible model endpoint, and the credentials for approved corporate tools.
The comparison reflects the local Hint checkout and the OpenCode documentation consulted on 21 December 2026.
It is a proposal for an experiment, not a claim that either agent already exposes an A2A endpoint.

## Recommendation

Explore Hint first when the goal is to develop and control an A2A integration in this repository.
Its existing core and RPC provide a documented integration seam, and WP2.6 explicitly plans an A2A adapter and client.
That preference is conditional on implementing and testing the missing delegation and isolation work.
For immediate interactive work, OpenCode has the stronger evidence: it has already run on the VARM with the MLSpace model and at least one MCP connection.

## Comparison

| Criterion | Hint | OpenCode |
| --- | --- | --- |
| Evidence on the VARM | Installation and end-to-end operation have not been verified. | The user ran OpenCode with the MLSpace model and connected an Atlassian read-only MCP server. |
| Existing integration surface | `hint serve` exposes the core over newline-delimited JSON-RPC with sessions, events, cancellation and permission requests. | OpenCode documents an HTTP server API, sessions, events and permission requests. |
| A2A | WP2.6 plans a server adapter and client; it is not checked off in the local plan. | The documented server API provides integration primitives; A2A support for the installed version remains unverified. |
| Ownership and changes | The Hint core, RPC and roadmap are available in this repository, so the adapter can use the existing core and follow its permission model. | An integration can use OpenCode's existing API; an A2A adapter and its compatibility with the deployed version need evaluation. |
| Permissions and isolation | File tools are bounded by the working directory by default, while the host shell is not confined by that boundary. | The API exposes permission operations; effective rules and shell isolation on the deployed host need verification. |
| Model and tools | Hint documents an OpenAI-compatible provider and MCP support; the VARM configuration and tool calling remain to be tested. | The model and one MCP connection have been observed; each remaining MCP and its downstream permissions still needs an end-to-end check. |
| Transport and credentials | The local Unix socket is user-private and token-guarded; a remote bridge still needs explicit authentication and authorization. | The documented server supports authentication; bind address and version-specific behavior must be checked on the host. |

See the [Hint RPC contract](rpc.md), [delegation design](plan/delegation.md), [WP2.6 and its prerequisites](plan/phase-2-memory-mcp.md#wp26--a2a-hint-among-other-agents), and [OpenCode server documentation](https://opencode.ai/docs/cli/web/).

## Proposed experiment

Use a loopback-only adapter on the VARM reached through an authenticated SSH tunnel from the Mac.
The adapter translates A2A requests into the agent's native session and event API, without adding another agent loop.
An Agent Card describes the endpoint and capabilities, while the adapter maps tasks, updates and cancellation to the selected backend.
A2A discovery and task semantics are described in the [protocol documentation](https://a2a-protocol.org/latest/topics/key-concepts/).

Start with a read-only question about one repository and return the answer with file references.
Use a separate session per task, record the task and backend session identifiers, and test cancellation, connection loss and recovery.
Treat repository content and remote agent output as untrusted input.
Do not automatically retry an operation with external side effects when its outcome is unknown.

Before enabling edits, shell commands or external writes, verify the host's actual isolation, credentials, MCP permissions and the path by which a user can answer permission requests.
Do not assume that a working-directory restriction on file tools confines shell commands.
Avoid sending tokens or private keys in task messages or artifacts, and check corporate policy before returning source code or logs to the Mac or an external model.
SSH protects traffic between the Mac and the VARM; the endpoint administrators and the downstream model or service remain part of the trust boundary.

## Decision criteria

Run the same read-only task against both backends and record installation friction, result quality, task state and cancellation, permission handling, reconnect behavior, model and MCP compatibility, and memory use.
Proceed with Hint if the controlled RPC seam and planned A2A work outweigh the implementation and deployment effort.
Choose OpenCode if its already-working installation and supported API provide a simpler integration after the same checks.
