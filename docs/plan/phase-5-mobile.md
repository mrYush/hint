# Phase 5 — Mobile: iPhone / iPad / Android

> Status: Planned · Target release: **v0.7** (TestFlight / closed Google Play beta) · Estimate: 10–16 weeks (part-time)
> Mobile embedding uses the Phase 1 core contract.
> Camera and voice workflows depend on the corresponding Phase 3 providers, whose release scope remains under review.
> Can run in parallel with: Phase 6

## Goal

The agent runtime inside a mobile app — no server required.
The Go core is embedded via **gomobile bind** (xcframework for iOS, AAR for Android) with thin native shells.
This is in-process: the phone does not talk gRPC or JSON-RPC to a daemon.
A gRPC adapter is the Phase 4 trigger (a non-Go client of `hint serve`), not this phase.

## Work packages

### WP5.1 — gomobile embedding

**Branch:** `dev/wp5.1-gomobile`

- [ ] `pkg/agentapi` surface adapted to gomobile constraints (exported types must be bind-compatible; wrap channels into callback interfaces)
- [ ] Build pipeline: Go core → xcframework (iOS) and AAR (Android) in CI
- [ ] Revisit [WP2.14](shell-sandbox-redesign.md#platform-boundaries) on the first signed iOS and Android builds.
  The current CI check verifies Go package selection only.
  On each device verify that desktop shell, Docker and host consent are unavailable while offline file tools work.
- [ ] Verify the mobile core builds and runs with the cgo-free parser adapters selected by WP2.2 and the backend selected by the shared-index foundation; desktop cross-builds do not establish gomobile compatibility.
- [ ] Keep unsupported native helpers optional and report unavailable or resource-paused capabilities without breaking file navigation; test module availability and process/runtime restrictions on iOS and Android separately.
- [ ] Adapt storage paths to app sandboxes for sessions, config, memory, root grants, durable navigation notes and rebuildable index caches; keep durable data outside evictable caches and preserve notes on index rebuild.
- [ ] Apply mobile cache/staging quotas and checkpoint indexing on suspension; revalidate OS-granted folder access on resume, and report revoked/unavailable roots without presenting their cached contents as authorized.

### WP5.2 — iOS/iPadOS shell (SwiftUI)

**Branch:** `dev/wp5.2-ios-shell`

- [ ] One target for iPhone/iPad; iPad gets split-view chat + artifacts
- [ ] Chat UI over the event stream (delta/tool_call/permission_request)
- [ ] Camera/mic capture in the native layer, frames/audio handed to the core → VLM/STT
- [ ] Background execution rules respected (turns finish or checkpoint on suspension)
- [ ] Test document picker grants, revocation and concurrent edits through [security-scoped URLs](https://developer.apple.com/documentation/uikit/providing-access-to-directories).
  Recheck [App Review guideline 2.5.2](https://developer.apple.com/app-store/review/guidelines/) before adding any interpreter.

### WP5.3 — Android shell (Kotlin/Compose)

**Branch:** `dev/wp5.3-android-shell`

- [ ] Same feature set as WP5.2
- [ ] Foreground-service strategy for long turns
- [ ] Test [Storage Access Framework](https://developer.android.com/training/data-storage/shared/documents-files) grants and revocation.
  Evaluate an unexported [isolated service](https://developer.android.com/guide/topics/manifest/service-element) for bundled tools with narrow requests and cancellation.

### WP5.4 — On-device models

**Branch:** `dev/wp5.4-on-device-models`

The same `ChatProvider` interface — the core never knows the model is local.

- [ ] Spike A (fast path): llama.cpp via existing bindings, 1–4B models (Qwen, Gemma, Phi)
- [ ] Spike B: MLC LLM (GPU acceleration)
- [ ] Decision recorded (PLAN.md Q4); one runtime shipped, the other kept behind an interface
- [ ] Apple: track Foundation Models / MLX integration as it matures
- [ ] Model weights downloaded post-install (never bundled) with resumable downloads and integrity checks

### WP5.5 — Store compliance

**Branch:** `dev/wp5.5-store-compliance`

- [ ] Early guideline review: weight downloads, background work, sensor access
- [ ] Mobile tool set: `bash` replaced by a safe set (app files, shortcuts/intents)
- [ ] Privacy manifests / data-safety forms
- [ ] Fallback channel: TestFlight / sideload if review stalls

## Acceptance criteria

1. Airplane mode: a full multi-turn dialogue with tool use works on-device.
2. Point the camera at an object, ask about it, get a VLM answer.
3. The same session file semantics as desktop (export/inspect a session).
4. TestFlight build and Google Play internal-testing build pass review.
