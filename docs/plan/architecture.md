# Architecture

> Status: reference document, updated as contracts evolve.

## Principle: core as a service, shells as clients

One Go core (agent runtime) exposes an API over stdio or a localhost socket.
The CLI and TUI use version 1 of Hint RPC (JSON-RPC 2.0) over stdio, a local socket or an in-process connection. [RPC reference](../rpc.md)
The core runs OpenAI-compatible chat, tool calls, provider fallback and MCP sessions.

The proposed editor clients share this engine: Zed through ACP, VS Code and Cursor through a shared extension speaking Hint RPC over stdio. [Editor work packages](phase-4-desktop-widgets.md#work-packages)
Native desktop widgets may add a gRPC adapter for the resident service.
The mobile design embeds the core through gomobile, with device capture in the native shell.
Vision, speech and sensor support are planned capabilities.

### Planned controls for standalone modules

Every standalone module can be enabled or disabled independently through configuration, by the agent on its own initiative, or at the user's request in ordinary conversation.
Configuration sets the default, and the shared core lets the agent change the active state during a task even when the module's own tools are unloaded.
For example, the agent can enable the file mind map when a search stalls and disable it after locating the relevant files.
If the user asks to keep the map off for the rest of the conversation, that instruction takes precedence over automatic changes for that conversation.
Using an enabled module follows the ordinary permission checks for its actions. [File mind map example](https://github.com/mrYush/hint/issues/158)

## Target package layout

```
hint/
├── cmd/hint/                   # CLI shell: an RPC client of the core it serves in-process
│   └── rpcengine.go            # engine wiring for the CLI and RPC service
├── internal/
│   ├── rpc/                    # JSON-RPC server (socket, loopback TCP, stdio) and Client (WP1.1, WP1.3)
│   ├── provider/               # implementations of the modality interfaces
│   │   ├── openai/             # openai-compatible client (chat+stream+tools)
│   │   └── router/             # default/fallback routing
│   ├── tool/                   # Tool registry, schema generation
│   │   └── builtin/            # read,write,edit,ls,glob,grep,bash,todo
│   ├── mcp/                    # MCP client: servers, tool adapters, schema budget (WP2.1)
│   ├── permission/             # modes, allow-list, prompting
│   ├── diff/                   # line diff + unified rendering (permission previews, TUI)
│   ├── attach/                 # attachment resolution, extraction and content-addressed store (WP3.5)
│   ├── termimage/              # terminal graphics detection, encoders and half-block fallback (WP3.6)
│   ├── session/                # JSONL store, resume, list (WP0.7)
│   ├── console/                # the one stdin line reader: prompts, session picker, REPL
│   ├── project/                # HINT.md, auto-context, gitignore
│   ├── debuglog/               # the --debug trace: one file per run, secrets redacted on write
│   └── config/                 # profiles, sources, limits (extends the current package)
└── pkg/agentapi/               # PUBLIC contract — future SDK base:
                                #   wire types (Message, ContentPart, ToolCall,
                                #   ToolResult, ToolSchema, Usage, Error),
                                #   event streams (ChatEvent, Event),
                                #   interfaces (ChatProvider, Embedder,
                                #   Transcriber, Speaker, VisionProvider, Tool),
                                #   ActionClass
```

Note the split: the interfaces and the types they exchange live in
`pkg/agentapi`; `internal/provider` and `internal/tool` hold only
implementations and wiring. That is what lets a provider or a tool be written
outside this module. `ActionClass` lives in `pkg/agentapi` for the same
reason — a third-party tool has to be able to declare its own class, which it
could not do if the type stayed in `internal/permission`.

### Workspace and indexing boundaries

The [Phase 2 plan](phase-2-memory-mcp.md#wp22--repo-map) defines the following private package boundaries for v0.4.
WP2.2 implements the workspace and code-catalog baseline in its owner-authorized scope exception; document/notes and semantic-search capabilities remain later work.
The phase checklist distinguishes implemented baseline components from final acceptance and the remaining document/notes work.

| Package boundary | Responsibility |
|---|---|
| `internal/workspace` | User-attached roots, stable root/entry identities, immutable primary root, session membership, nested ownership, instruction readiness and authorized navigation. |
| `internal/index` | Shared disk catalog/frontier, observed generations, bounded scans, retention and source invalidation; later document/notes capabilities consume these identities without duplicating the catalog. |
| `internal/repomap` | Code extraction and bounded deterministic declaration queries, plus the baseline shared manager admitting discovery, navigation, validation and maintenance; the read-class `repo_map` tool consumes that same admission path. |

Workspace authorization precedes both live and cached access; derived data never grants access or enables a module.
Keep durable user/agent notes and root configuration separate from rebuildable catalogs, postings and symbol caches, even if one local storage engine hosts both.
Cache eviction/rebuild must not delete notes, and note validation/invalidation must not rewrite source files.
One scheduler owns background resource admission across roots and adapters; `repo_map` consumes bounded leases rather than adding a worker pool.
The code catalog uses modernc SQLite, and [the implemented extractors](../../internal/repomap/extract/README.md) use Go AST and WASM parsers.
The document-search backend and optional document extractors still need selection and target-device measurements.
The [WP2.2 contract](../../internal/repomap/README.md) records consumed authority, freshness and scheduling invariants.
User commands such as `/repos` remain RPC clients of the core; these private packages do not become shell imports or additional public SDK surface.

### File checkpoints and restore

The core routes approved `write_file` and `edit_file` mutations in recorded sessions through `internal/fileundo`.
It stores the first preimage for each edited path beside the session journal and obtains current access to the path through `internal/workspace`.
The TUI and plain REPL preview and confirm restores through `session.undo`.
For a selected message, the core follows the recorded edits across turns and publishes the selected endpoint once per file.
A private restore record lets a reopened session reconcile the file with its checkpoint before offering another restore.
The transport reports partial progress, and each client displays the same recovery instructions. [RPC contract](../rpc.md#file-undo)

## Key interfaces (contract)

The [package documentation](../../pkg/agentapi/doc.go) defines the JSON conventions and links the types shared by providers, sessions and tools.
The [provider interfaces](../../pkg/agentapi/provider.go) include the implemented chat contract and the proposed modalities.
The [wire-format tests](../../pkg/agentapi/json_test.go) check fields and round trips.
Readers can distinguish unknown discriminators from malformed payloads through `Validate` and `ErrUnknownKind`.
The release target for a stable public SDK is [Phase 7](phase-7-feature-store.md#wp75--sdk-and-templates).

## Implications noted for the plan

1. WP2.1 limits the schema budget and can hide whole MCP servers. WP2.8 would let an agent discover and call an individual hidden tool. [MCP work packages](phase-2-memory-mcp.md#wp28--lazy-mcp-tool-disclosure)

2. **Two router policies worth adding to the offline story (Phase 2–3,
   `internal/provider`).** (a) A *data-minimising escalation* mode: the local
   model drives the loop and the frontier model is asked a text question
   without files or tool results — on a Raspberry Pi or a phone this is
   likely more realistic than running the whole loop on a 3B model. (b) A
   *preview before leaving the device* step on the cloud fallback path, so
   the user sees what a fallback would send. Both sit on the WP0.3 router and
   would make "offline as a first-class mode" (PLAN.md §1.4) a concrete
   guarantee instead of a positioning claim.
3. The RPC core routes shell commands through the [shell execution policy](../shell-sandbox.md). [Shell sandbox](phase-2-memory-mcp.md#wp214--shell-sandbox)
4. Harbor exercises the production headless loop and records verifier outcomes. The real GLM run and the broader task-quality scorecard remain open. [Harbor acceptance](phase-2r-review.md#wp2r3--harbor-benchmark-integration)
5. WP2.13 restores files by turn or message through the core, with conflict detection and explicit confirmation.
   WP2.3 plans opt-in vector search and a local graph database for source-backed relationships across sessions. [Phase 2 and 2R register](phase-2r-review.md#phase-2-and-2r-decisions)

## Platform matrix

| Platform | Phase | Shell technology | Core | Offline models |
|---|---|---|---|---|
| Linux/PC, Mac, Windows (CLI/TUI) | 0–1 | Go (Bubble Tea) | native binary | Ollama |
| Raspberry Pi | 0, 3, 6 | same CLI + GPIO MCP | linux/arm64 binary | Ollama / llama.cpp (small models) |
| Zed (planned) | 4 | ACP agent panel | Hint core via ACP adapter | Configured Hint profile |
| VS Code and Cursor (planned) | 4 | Shared extension | `hint --mode rpc` | Configured Hint profile |
| Mac (widget) | 4 | SwiftUI menu bar | `hint serve` (launchd) | Ollama |
| Windows/Linux (widget) | 4 | WinUI/Wails | `hint serve` | Ollama |
| iPhone / iPad | 5 | SwiftUI | gomobile xcframework | llama.cpp / MLC / Apple FM |
| Android | 5 | Kotlin/Compose | gomobile AAR | llama.cpp / MLC / AICore |

## Provider enrichment sequence

| Step (phase) | Modality | Cloud (openai-compatible) | Offline fallback |
|---|---|---|---|
| 0 | LLM chat + tools | `/v1/chat/completions` (OpenAI, OpenRouter, api-bar.ru and other aggregators) | Ollama `/v1` |
| 2 | Embeddings | `/v1/embeddings` | Ollama (nomic-embed etc.) |
| 3 | VLM | image content in chat | Ollama (llava/qwen-vl), llama.cpp mmproj |
| 3 | STT | `/v1/audio/transcriptions` | whisper.cpp |
| 3 | TTS | `/v1/audio/speech` | piper |
| 5 | On-device LLM | — | llama.cpp/MLC inside the mobile app |

## Note on api-bar.ru

The service's public documentation is not indexable (the site is an "AnyAPI
Admin" SPA), so the exact `base_url`, model list, and modality support
(embeddings/vision/audio) are pinned from the dashboard after registration.
This does not affect code — the profile is configured via config. The [live provider checks](../../internal/provider/openai/testdata/README.md#live-tests) exercise configured endpoints separately from the fixture-based CI suite.
