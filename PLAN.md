# hint — Development Plan

> Status: living document · Last updated: 2026-12-30
> Source of truth for the roadmap.
> Detailed per-phase breakdowns live in [`docs/plan/`](docs/plan/).

## Vision

A cross-platform personal multimodal agent with a Go core.
It starts as a CLI developer assistant (the evolution of today's `hint`), and grows into a universal agent with "eyes" (camera + VLM), "ears and voice" (microphone + STT/TTS), cross-session memory (vector search and a graph of source-backed facts), and access to device sensors.
It works with any OpenAI-compatible API and degrades gracefully to local models when offline (Ollama on desktop, on-device runtimes on mobile).
It is extensible through tools: built-in, MCP servers, other agents over A2A, HTTP APIs described by OpenAPI, and — eventually — a public catalog ("feature store") for third-party developers.
Instructions and knowledge come in the same open way: rule files in the repository, MCP prompts and resources, local databases and document indexes.

## Core architectural principle: "core as a service, shells as clients"

One Go core (agent runtime) exposes an API over stdio or a localhost socket.
Every interface is a thin client of that core.
The CLI and TUI use version 1 of the [Hint RPC protocol](docs/rpc.md) over JSON-RPC 2.0.
Phase 4 proposes an ACP adapter for Zed and a shared extension using Hint RPC over stdio for VS Code and Cursor.
A native desktop widget that connects to the resident service from outside Go would add a gRPC adapter on the same engine.
The in-process mobile core (Phase 5, gomobile) does not go through either wire.

```
                    ┌─────────────────────────────┐
   CLI / TUI ──────►│                             │
   Desktop widget ─►│      AGENT CORE (Go)        │──► Providers (LLM/VLM/STT/TTS/Embed)
   iOS/iPadOS ─────►│  loop · tools · sessions ·  │──► Local models (Ollama/llama.cpp)
   Android ────────►│  permissions · memory       │──► MCP servers (third-party tools)
   Raspberry Pi ───►│                             │──► Sensors/camera/mic (via the client)
                    └─────────────────────────────┘
```

See [`docs/plan/architecture.md`](docs/plan/architecture.md) for the package layout, key interfaces, and the platform/provider matrices.

## What makes this different

The claims below are argued in full — with their price, and with the conditions under which the project should be folded into someone else's core — in [`docs/plan/why-hint.md`](docs/plan/why-hint.md).

1. **Not only code.**
   Coding agents are the starting scenario because it is the most mature and testable one, but the target is a personal assistant with perception: camera→VLM, mic→STT, TTS replies, device sensors as context sources.
2. **Offline as a first-class mode.**
   A provider router with degradation: cloud → Ollama → on-device.
   Automatic fallback, not a "plug it in yourself" option.
3. **One runtime on every platform.**
   The Go core cross-compiles natively for macOS/Linux/Windows/Raspberry Pi and embeds into iOS/Android via gomobile — thin native shells instead of rewriting the logic.
4. **Feature store.**
   A catalog of tools/skills for third-party developers built on MCP plus the Pi packages model (install from npm/git/URL with a trust mechanism).

## Roadmap

Phases describe independently useful outcomes.
The post-v0.4 review determines which outcomes warrant their own release.
Estimates assume one developer part-time; roughly halve them for full-time.

| Phase | Name | Release | Duration | Detailed plan |
|---|---|---|---|---|
| 0 | MVP CLI: agent loop, tools, permissions, sessions | v0.2.0 | 6–10 wk | [phase-0-mvp-cli.md](docs/plan/phase-0-mvp-cli.md) |
| — | Install indexes: apt + Scoop, cask cleanup. Parallel with Phase 1; does not gate v0.3 | v0.3.1 | — | [WP0.14](docs/plan/phase-0-mvp-cli.md#wp014--install-indexes-for-debian-and-windows) |
| 1 | Core as a service + TUI | v0.3 | 4–6 wk | [phase-1-core-service-tui.md](docs/plan/phase-1-core-service-tui.md) |
| 2 | Workspace/index, memory, MCP client, A2A, open integration surfaces, code maturity | v0.4.0 shipped part of this scope | Size remaining work after review | [phase-2-memory-mcp.md](docs/plan/phase-2-memory-mcp.md) |
| 2 | Local delegation: one Hint worker and a two-worker experiment | After v0.5.0 | — | [WP2.15](docs/plan/phase-2-memory-mcp.md#wp215--delegate-independent-checks-to-local-hint-workers) |
| 2R | Post-v0.4 global review, product research and roadmap reset | Review in progress | Original timebox 2–3 wk | [phase-2r-review.md](docs/plan/phase-2r-review.md) |
| — | First-attempt full solves scored by an external verifier | v0.5.0 | To estimate | [Release criteria](docs/plan/phase-2r-review.md#release-decisions) |
| 2R | P1 decision interface and deterministic checks | v0.5.0 | To estimate | [WP2R.7](docs/plan/phase-2r-review.md#wp2r7--evaluate-a-cpu-model-for-stop-or-continue-decisions) · [#157](https://github.com/mrYush/hint/issues/157) |
| 2R | Local decision model research and training | Parallel research, live comparison by v0.6.0 | To estimate | [WP2R.14](docs/plan/phase-2r-review.md#wp2r14--train-and-evaluate-a-small-local-decision-model) · [#229](https://github.com/mrYush/hint/issues/229) |
| 2U | TUI UX, trust profiles and internet search | v0.5.0 | To estimate after search and isolation decisions | [Phase 2U](docs/plan/phase-2u-ux-trust-search.md) |
| 3 | Multimodality, attachments, terminal images and voice | v0.6.0 | Re-estimate with Phase 4 | [Phase 3](docs/plan/phase-3-multimodality.md) |
| 4 | Desktop GUI, editor and application integrations | v0.6.0 | Joint scope with Phase 3 | [Phase 4](docs/plan/phase-4-desktop-widgets.md) |
| 5 | iPhone, iPad and Android clients | v0.7.0 | 10–16 wk | [Phase 5](docs/plan/phase-5-mobile.md) |
| 6 | Sensors and devices, parallel with Phase 5 | v0.7.0 | 8–12 wk | [Phase 6](docs/plan/phase-6-sensors.md) |
| — | System efficiency, energy use and SDK readiness | v0.8.0 | Continuous from v0.5.0 | [Efficiency criteria](docs/plan/phase-2r-review.md#continuous-optimization-and-v080-acceptance) |
| 7 | Preview SDK, extension API and Feature Store | v0.9.0 | Re-estimate after v0.8.0 | [Phase 7](docs/plan/phase-7-feature-store.md) |
| 7 | Stable public platform and extension ecosystem | v1.0.0 | After compatibility testing | [Release boundaries](docs/plan/phase-7-feature-store.md#release-boundaries) |

Version numbers start at `v0.2.0` (decided 2026-09-27): the `v0.1.0` tag already in the repository belongs to the earlier, substantially different application and is left as is.
Pre-release tags carry a suffix (`v0.2.0-alpha`); every tag is full semver, as Go modules require.

## Current status

On 2026-12-24, `develop` started again from [v0.4.3](https://github.com/mrYush/hint/releases/tag/v0.4.3) at `0144015`.
The [protected archive](https://github.com/mrYush/hint/tree/ae8562546d9aeb63a83b1d72cd3f684eaad684e8) holds the previous candidate at `develop-bu`.
File undo, native shell isolation, sandbox timestamp preservation, `/goon` and the additional verification instruction are absent from this baseline.

**The primary measure for v0.5.0 is the number of tasks fully solved on the first attempt at equal allowances.**
An independent verifier grades the submitted work.
The owner also assigned [TUI UX, trust profiles and internet search](docs/plan/phase-2u-ux-trust-search.md) to v0.5.0 on 2026-12-29; these are additional release scope, not a replacement for the existing measurement gates.
The [archive transfer table](docs/plan/phase-2r-review.md#archive-transfer-order) lists each original PR, release target, owning issue and cleanup criteria.
The [#201 image inspection plan](docs/plan/phase-2r-review.md#image-inspection-in-v050) targets v0.5.0 with a built-in skill enabled by default on vision-capable routes.
Command discovery and input-area warning fixes join v0.5.0 at P1.
MCP diagnostics and the tested sandbox matrix support this release.
Manual MCP budgets, the remote-delegation comparison and model and connection selection target v0.6.0.
Evaluate adaptive budgets and model routing at v0.8.0 alongside the efficiency checks.
Run optimization alongside product development from v0.5.0 onward.
Ship measured improvements in any release that preserves verified quality.
Apply the full efficiency and SDK readiness checks in v0.8.0 before distributing extensions.

As of 2026-12-25, `develop` at `adb51dc` includes the zero-reasoning, MCP naming and two SQLite fixes listed in the [integration record](docs/plan/phase-2r-review.md#integration-record).
The effect on verified solves has yet to be measured.

1. Verify explicit gateway replay in [#199](https://github.com/mrYush/hint/issues/199) and repair header forwarding in [#200](https://github.com/mrYush/hint/issues/200).
   Evaluate [#193](https://github.com/mrYush/hint/issues/193) independently for MCP health reporting.
2. Check retry accounting, runtime mounts, queue recovery and offline grading against the [benchmark restart checklist](docs/plan/phase-2r-review.md#benchmark-restart-checklist).
   Resume paid diagnostics before scheduling a full comparison.
3. Isolate the verification instruction, then compare early delivery and loop recovery under frozen conditions.
   Return archived work individually with regression tests.
4. Freeze defaults and evaluate unseen task families against the original v0.4.3 tag.
   A competitive claim requires a separate paired study.

See the [ordered work and release criteria](docs/plan/phase-2r-review.md#phase-2-and-2r-decisions), [experimental evidence](docs/plan/review-2026-12-24-quality.md) and [archive transfer list](docs/plan/phase-2r-review.md#archive-transfer-order).

Cross-cutting risks and mitigations are tracked in the [risk register](docs/plan/risks.md).

## Deferred WP2.2 review follow-ups

Recorded on 2026-11-06 for [WP2.2](docs/plan/phase-2-memory-mcp.md#wp22--repo-map) and [issue #93](https://github.com/mrYush/hint/issues/93).
These are documentation/review findings with explicit dispositions; remaining publication work stays open.
R1–R5 below identify this review's findings, not the cross-cutting risk register.
At each checkpoint, either apply the correction or explicitly dismiss the item with a dated rationale; retain the disposition here and reflect any contract/scope decision in the phase file.
Review the remaining publication item alongside the Phase 2 follow-ups.

- ✅ **R1 — Discovery contract; corrected 2026-11-06.**
  The [consumed shared-index contract](docs/plan/repo-map-contract.md#consumed-shared-index-contract) now specifies catalog/frontier persistence, bounded `File.ReadDir(n)`, keyset pages, idempotent restart and the prohibitions on resident all-files allowlists/full-directory sorting.
- ✅ **R2 — Coverage example; corrected 2026-11-06.**
  The example accounts for 120 files as 80 indexed, 37 pending and 3 omitted, with omission buckets; directory/boundary metadata is excluded from code-file counts.
- ✅ **R3 — Ordering names; corrected 2026-11-06.**
  The package reference defines the canonical key tuples for `path` and `name` ordering.
- ✅ **R4 — Goal and deferred-ranking wording; corrected 2026-11-06.**
  The Phase 2 Goal now includes multi-root workspace/index scope and the residual ranking reference explicitly names deferred graph work.
- ✅ **R5a — Review evidence; recorded 2026-11-06.**
  The [integration and workspace reviews](docs/plan/evidence/wp2.2-mac-20261106/README.md#integration-and-workspace-review) identify reviewer scope, findings, dispositions, regression evidence and limitations.
  These are cross-component agent reviews, not independent human approval or completed Pi/model acceptance.
- [ ] **R5b — Publication; after the owner publishes the documents.**
  Make the repository contract canonical and replace the full copy in issue #93 with a link and concise summary.
  Commits, pushes and a PR still require separate explicit user authorization; recording this follow-up grants none.

## Compatibility decision

Breaking changes to the current CLI contract are accepted (decided 2026-08-28).
In the MVP, bare `hint` starts an interactive REPL and one-shot moves to `hint -p "question"`.
`hint "question"` (positional args) is kept as a one-shot alias for a soft migration and may be removed later.
Implemented by WP0.9 (2026-09-07); the alias prints a one-line note pointing at `-p`.

## Earlier releases

[Phase 0](docs/plan/phase-0-mvp-cli.md) records the CLI and installer deliveries through v0.3.1.
[Phase 1](docs/plan/phase-1-core-service-tui.md) records the RPC service, terminal clients and the fixes that followed.
The [release notes](https://github.com/mrYush/hint/releases) list changes by tag.
Two follow-ups from those phases retain their original scope:

- The [completion quality and cost evaluation](docs/plan/phase-1-core-service-tui.md#completion-quality-and-cost-evaluation) is still open, and input completion defaults to off.
- Publication in official distribution catalogs remains optional after delivery of the project's own installation channels under [WP0.14](docs/plan/phase-0-mvp-cli.md#wp014--install-indexes-for-debian-and-windows).

## Open questions

| # | Question | Blocking | Resolution path |
|---|---|---|---|
| Q1 | api-bar.ru: exact `base_url`, model list, modality support (embeddings/vision/audio) | Phase 0 CI matrix entry only (config-driven, no code impact) | **Chat resolved by WP0.2**: `base_url` is `https://api-bar.ru/route/openai` (the gateway's public contour is `/route/<provider>/…`; models via `GET /route/openai/models`). Embeddings/vision/audio stay open for Phase 2–3 — other providers use different route shapes |
| Q2 | Product name: keep `hint` or rebrand? | Phase 7 (public catalog) at the latest; binary/config names are cheap to alias earlier | Decide before the first release for a non-CLI audience |
| Q3 | Wails vs. native WinUI 3 for the Windows widget | Phase 4 | Spike at the start of Phase 4 |
| Q4 | llama.cpp bindings vs. MLC LLM as the primary mobile on-device runtime | Phase 5 | Spike on both; the `ChatProvider` interface isolates the choice |
| Q5 | License for the feature-store registry and SDK | Phase 7 | Decide with first external contributors |
| Q6 | Build our own MCP client (WP2.1) vs. validate it first against the public MCP server catalogs | Phase 2 | **Resolved 2026-11-03**: [WP2.1 decision and catalog evidence](docs/plan/phase-2-memory-mcp.md#mcp-sdk-and-catalog-evidence) — pin the official `go-sdk` `v1.8.0`; target spec `2026-07-28` with SDK-negotiated legacy; 48 KiB MCP schema budget; no thin client. The client shipped in v0.4.0 |
| Q7 | Tool schedule: keep the series-parallel tree, or promote to a full `depends_on` DAG if a real turn cannot be expressed as nested groups and chains? | WP0.11 | Recorded as a decision in [WP0.11](docs/plan/phase-0-mvp-cli.md#wp011--tool-schedule-groups-and-chains--done) and implemented as the tree (2026-09-07); revisit only with a concrete counterexample |
| Q8 | Where split instruction files live: `.hint/rules/*.md` (hidden, tool-specific, like `.cursor/rules`) or a visible `hint/` directory; and whether to honour `.cursor/rules` / `.claude/` trees as compatible sources the way `AGENTS.md`/`CLAUDE.md` are | WP0.12 rung 4 | **Decided 2026-09-07**: `.hint/rules/*.md`, with `.cursor/rules` read as a compatible source (`globs:` mapped onto `paths:`); `.claude/` trees are not read. Recorded in [WP0.12](docs/plan/phase-0-mvp-cli.md#wp012--instructions-beyond-the-budget--done) |
| Q10 | A2A: which side first — `hint` as an A2A client that delegates to remote agents, or `hint serve` as an A2A server other agents call — and which Go implementation to build on (the A2A project's Go SDK, or a thin client over the JSON-RPC spec) | Phase 2 (WP2.6) | Spike at the start of WP2.6: read the current spec, run the reference samples against `hint serve`, decide; recorded in [phase-2](docs/plan/phase-2-memory-mcp.md#wp26--a2a-hint-among-other-agents) |
| Q9 | If some models are ever offered **by subscription** rather than paid per token by the user, how is that credential made unusable for ordinary API calls? The client runs on hardware the user administers, its source is public, and it can be rebuilt — so hiding the token is not an option. | Phase 7 (WP7.6); the provider layer must not foreclose it earlier | **Spike written 2026-09-08**: [`docs/plan/subscription-access.md`](docs/plan/subscription-access.md) — do not protect the credential, narrow what it unlocks (gateway holds the provider keys; a task-shaped advisor endpoint instead of an OpenAI-compatible passthrough; short-lived sender-constrained tokens; the user's own key always a complete path). Decide the gateway shape and whether running a gateway is in scope at all (Q9a) only when there are users. Risk R9 in [risks.md](docs/plan/risks.md) |
| Q11 | How should Hint supervise a local worker and review its result? | Phase 2, after v0.5.0 | **Decided 2026-12-15:** [WP2.15](docs/plan/phase-2-memory-mcp.md#wp215--delegate-independent-checks-to-local-hint-workers) implements the local Hint runner and evaluates a second worker. Remote A2A agents and foreign CLI adapters follow the order in the [delegation design](docs/plan/delegation.md#slices). |
| Q12 | How can `hint` make each user feel it is being fine-tuned to them — fewer repeated corrections over time — without training on their data or hiding a profile? | After v0.6, conditional on recurring explicit corrections across sessions | **Resolved 2026-12-06.** The owner accepted local in-context adaptation and deferred implementation. The first candidate is a user-approved local preference with inspection and reset. [Design decision](docs/plan/adaptive-tuning.md#decision) |

## How this plan is maintained

- The rationale for the project's existence lives in [`docs/plan/why-hint.md`](docs/plan/why-hint.md); it carries a falsification table that is re-checked at every phase boundary.
- Files under `docs/plan/` are the **source of truth**; GitHub Issues mirror the near-term work packages from the Phase 2 and 2R review for tracking and discussion.
  See [`docs/plan/README.md`](docs/plan/README.md) for conventions.
- When scope changes, update the phase file and this roadmap table in the same PR as the change (or the decision record).
