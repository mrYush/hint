# Phase 2U — TUI experience, trust profiles and Hint search

> Status: Planned · Target release: **v0.5.0** · Estimate: pending decomposition and measurement
> Depends on: v0.4.3 baseline and subsequent develop fixes, [WP2.14 shell sandbox](phase-2-memory-mcp.md#wp214--shell-sandbox) where needed, and the [Phase 2R release criteria](phase-2r-review.md#release-decisions).

## Goal and priority

Make everyday autonomous development usable without repeated routine confirmations, while making the actual access boundaries visible and enforceable.
Deliver Hint's own internet search in the same release; its search-source and indexing architecture remains an open implementation decision below.
This phase adds scope to the existing v0.5.0 quality and measurement requirements; it does not replace them.
This is the source of truth for the requested work, not a claim that any item is implemented.

- **P0:** release gate; an unsafe or incomplete implementation blocks v0.5.0.
- **P1:** requested release scope; if a task cannot fit, record the reason and obtain an explicit scope decision before release.
- **P2:** follow-up or optional enhancement; does not gate the release.

Each package has its own branch and issue under the repository workflow.
Existing issues and their assigned branches are identified below; new branch names are assignments, not evidence that branches or issues exist.
Issue and archive reconciliation happens before implementation, without silently treating archived changes as merged.

## Work packages

### WP2U.1 — Permission profiles and selection

**Branch:** `dev/wp2u.1-trust-profiles`

**Priority:** P0.

This develops the permission policy in [#182](https://github.com/mrYush/hint/issues/182); its `docs/permission-policy-backlog` branch belongs to the existing planning issue, not this implementation package.
Reconcile the archived [#189](https://github.com/mrYush/hint/pull/189) before implementation; do not treat it as merged.
Task autonomy is a separate setting that can be combined with every profile and operates within the effective permissions.
User-editable model and connection presets target v0.6.0.

- [ ] Define and document profiles: Strict (ask before every tool call), Read, Edit, Develop, Trusted, and the separately specified YOLO variants.
- [ ] Make profile selection and its effective permissions visible in the TUI and configurable by the user; an agent may select or widen a profile only with the user's authorization.
- [ ] Specify scope and lifetime of grants, precedence of deny/ask/allow, protected paths, network, external actions and admin constraints; project-provided data cannot silently widen access.
- [ ] Preserve existing `ask`, `auto-edit` and `yolo` configurations with an explicit compatibility and migration decision; existing `ask` permits read-class tools without a prompt and is not the proposed Strict mode.
- [ ] Distinguish YOLO-MoT (automatically permit tool calls and commands within any configured environmental boundaries) from YOLO-Model (the model also decides policy changes if explicitly authorized); confirm names and exact semantics with the owner before implementation.
  Neither mode overrides OS or managed constraints.
- [ ] Test profile transitions, effective policy display, grant expiry, compatibility and attempts to elevate permissions through project content.

### WP2U.2 — Recursive read grants and protected data

**Branch:** `dev/wp2u.2-recursive-read-grants`

**Priority:** P0.

Reuse and coordinate with [WP2.14](phase-2-memory-mcp.md#wp214--shell-sandbox), which owns the shell sandbox; the archived sandbox is not in the current baseline.
Do not create a second isolation implementation.

- [ ] Grant listing and reading recursively over user-selected roots, with explicit exceptions and separate approval for protected files and access outside roots.
- [ ] Apply the same effective policy to native file tools, search, attachments where applicable and shell execution; account for relative paths, symlinks, path traversal and changing filesystem state.
- [ ] Define protected-path defaults and user overrides without claiming filename patterns discover every secret; protect sensitive environment and credentials as well as file paths.
- [ ] Enforce boundaries for subprocesses using an OS isolation mechanism where available; do not claim shell secret isolation where it cannot be enforced.
  Document platform support and fail closed or require explicit approval for unsupported cases.
- [ ] Verify approved nested files, protected files, links escaping roots, and attempts to bypass policy through shell commands.

### WP2U.3 — Safe command recognition and grouped grants

**Branch:** `dev/wp2u.3-command-grants`

**Priority:** P0.

- [ ] Evaluate every component, argument, path, redirection and substitution of a compound shell command; account for `cd` and pipelines, and ask or deny when the effect cannot be established.
- [ ] Cover the collected examples: `git status` and `git diff --stat` chains; `head`, `cat`, `ls`, `echo` and `sed -n` over approved files; and `cd` followed by a read.
  Do not treat all `sed` flags or an allowed command prefix as read-only.
- [ ] Allow scoped `hint models` queries as a separately configurable candidate, including provider selection and its possible network and credential use.
- [ ] In Develop, run tests and build commands under the agreed sandbox and network policy; tests can execute project code and are not assumed read-only.
- [ ] Test compound commands, wrappers, executable arguments, substitutions, redirects and secret access, as well as the original benign examples.

### WP2U.4 — Prompt focus and uninterrupted input

**Branch:** `dev/wp2u.4-prompt-focus`

**Priority:** P0.

- [ ] When a permission prompt arrives during an existing draft, preserve the draft and cursor, keep input editable and never treat typing as a permission answer until the user explicitly focuses the prompt.
- [ ] When the input is empty and no message has been started, accept `y`/`н` as allow and `n`/`т` as deny, case-insensitively, with visible focus and navigation hints.
- [ ] Preserve drafts across prompt transitions and allow submission while an agent turn is active, coordinated with WP2U.5.
- [ ] Exercise both keyboard layouts, case, empty and non-empty drafts, cursor position, concurrent prompt arrival and explicit focus transitions.

### WP2U.5 — Queued messages and steering

**Branch:** `feature/interactive-request-queue`

**Priority:** P1.

This package extends the existing [#180](https://github.com/mrYush/hint/issues/180) and its assigned branch.
Review the archived [#187](https://github.com/mrYush/hint/pull/187) before implementation; the separate parallel-session and subagent exploration remains backlog and does not become a v0.5.0 gate here.

- [ ] Accept and visibly queue user messages during a running turn; support removing a queued message and preserve order and state across relevant client/core events.
- [ ] Let the agent treat a message as a clarification, continue current work, or interrupt/change direction according to user intent; ask the user if the intent is unclear.
- [ ] Specify delivery and safe interruption points, cancellation, no duplicate execution, permission prompts, client disconnects and session reload; avoid interrupting an operation halfway without reporting its state.
- [ ] Test queued delivery, steering, ambiguous intent, interruption and reconnect without losing or duplicating user input.

### WP2U.6 — Copyable output

**Branch:** `dev/wp2u.6-copyable-output`

**Priority:** P1.

Coordinate input-area and layout changes with [#184](https://github.com/mrYush/hint/issues/184) and its archived [#191](https://github.com/mrYush/hint/pull/191).

- [ ] Make commands, code blocks and multiline text easy to copy with original characters and semantic newlines; display wrapping and UI decoration must not alter copied content.
- [ ] Provide a way to copy a whole block and document terminal mouse-selection limitations; check resize, scrolling, Unicode and multiline commit messages.
- [ ] Exercise the TUI copy path and a manual terminal/clipboard matrix, including narrow windows.

### WP2U.7 — Input history and compact pasted text

**Branch:** `dev/wp2u.7-input-history-paste`

**Priority:** P1.

- [ ] Up navigates previously sent user messages; Down returns through newer messages to the preserved draft.
  Define multiline cursor navigation, history scope and session behavior.
- [ ] Collapse a large paste to a selectable placeholder such as “4 lines, N characters”; retain the exact full text for submission and let the user expand, inspect and remove it.
- [ ] Define the collapse threshold and counting semantics; test Unicode, multiline text, editing, multiple pastes and exact submitted content.

### WP2U.8 — Provider truncation and DeepSeek recovery

**Branch:** `dev/wp2u.8-provider-recovery`

**Priority:** P1.

The develop baseline already includes the direct DeepSeek replay path and the confirmed-zero correction [#198](https://github.com/mrYush/hint/pull/208).
Per-profile gateway replay is tracked by [#199](https://github.com/mrYush/hint/issues/199) and its release verification remains open in Phase 2R.
Coordinate provider context-window overflow and compaction recovery with [WP2.5](phase-2-memory-mcp.md#wp25--compaction-v2) and [#218](https://github.com/mrYush/hint/issues/218); an output-token truncation is a separate condition.
Preserve these paths and their tests; diagnose any remaining reproduction instead of assuming they are absent or reopening the same implementation.

- [ ] Explain that a provider token limit produced an incomplete response, and show the applicable limit when known.
  Offer continuation and a way to change the output limit; make clear when the provider cannot accept a larger value.
- [ ] Investigate missing `reasoning_content` in DeepSeek thinking/tool-call histories across provider conversion, persistence and resumed sessions.
  Give a clear recovery path, including a new session or disabling thinking where supported, without silently losing history.
- [ ] Test truncated streaming responses, continuation context, unsupported limits and representative DeepSeek session round-trips and error messages.

### WP2U.9 — Hint's own internet search

**Branch:** `dev/wp2u.9-hint-search`

[Issue #228](https://github.com/mrYush/hint/issues/228) tracks this package.

**Priority:** P1, requested release scope for v0.5.0.

Hint provides an internet-search capability that its agent can use in response to a user request, with links to the sources used in its answer.
This package concerns public internet search, not WP2.3's local document and memory search or Phase 7's feature-store search.
The accessible repository plans, their local Git history, and searched project issues did not establish an earlier work package for internet search; do not infer that no other record exists.

#### Tasks

- [ ] Define a Hint-owned search tool and core contract with a query, bounded result count, title, source URL, snippet and a clear no-results or error state.
  Make the capability available to the agent in the TUI and through the existing core/client contract without tying it to a particular model provider.
- [ ] Investigate and record the search discovery and index architecture before implementation: whether Hint operates its own crawler/index, uses external sources, or combines them; assess coverage, costs, privacy, terms, maintenance and offline behavior.
  Select and document at least one operational search source for the v0.5.0 release; do not represent a third-party index as a Hint-built index.
- [ ] Implement source configuration, visible capability status, bounded timeouts, result and response-size limits, cancellation and actionable errors for unavailable, offline, rate-limited and unconfigured sources.
  Avoid logging credentials or sensitive query parameters and document what data each configured source receives.
- [ ] Provide bounded retrieval of selected public pages for source verification, with a readable source URL and extraction failure reporting.
  Treat search results and page content as untrusted data rather than instructions; do not claim page content was read when only a snippet was available.
- [ ] Connect search and page retrieval to network permission profiles; define what is allowed, what prompts and what is denied, including the no-interactive-user case.
  Restrict schemes, redirects and destinations, and prevent access to local or private network addresses by default, including after DNS resolution or redirects; define any explicit user-approved exceptions.
- [ ] Document setup, source and network permissions, privacy, limitations and the path for disabling search; do not require a separate MCP server to provide Hint's search tool.
- [ ] Add deterministic tests with controlled source and page fixtures for ranking order as returned, malformed data, empty results, timeouts, cancellation, redirects, destination restrictions and prompt-injection content.
  Add a documented live smoke test for the selected source without making ordinary CI depend on the public internet.

#### Acceptance criteria

1. With search configured and network access authorized, a user asks a current factual question in the TUI; Hint searches, retrieves at least one selected public source and answers with a usable link to each source it relies on.
2. A deterministic fixture query returns bounded titles, URLs and snippets; the agent can retrieve a selected fixture page and distinguish its contents from the snippet.
3. When search is disabled, unconfigured, offline, denied or rate-limited, Hint reports the actual condition without inventing results or claiming it searched; other local work remains available.
4. Protected local, loopback and private destinations cannot be fetched through search results or redirects under the default policy, and page instructions do not grant permissions or override the user's task.
5. The selected source, its ownership and data-sharing behavior are documented, and the live smoke test demonstrates an end-to-end search without a separately installed MCP server.

## Additional v0.5.0 acceptance

- [ ] **P1 command discovery** — Under [#179](https://github.com/mrYush/hint/issues/179), suggest slash commands by verified aliases and misspellings, with a description and explicit selection.
  Check `/sessiong` against `/sessions`, ambiguous matches and a query with no match.
- [ ] **P1 warnings and layout** — Under [#184](https://github.com/mrYush/hint/issues/184), keep MCP warnings visible outside the input editor across narrow and wide terminals.
  Exercise [#183](https://github.com/mrYush/hint/issues/183) with separate catalog-limit and initialization-failure fixtures.
  For each, stream an answer while the user is typing, verify the cause shown, preserve the draft and cursor, and copy a command with its original line breaks under [#225](https://github.com/mrYush/hint/issues/225).
  Verify that the warning clears on subsequent turns.
- [ ] Under [#185](https://github.com/mrYush/hint/issues/185), retain the dated sandbox research and publish the platform matrix used to verify protected paths for [#222](https://github.com/mrYush/hint/issues/222).
  Record which backend enforces each boundary, the test evidence and the actual fallback on unsupported platforms.
  Publish operator instructions only for behavior verified on `develop`.

## Release gate and order

1. Select the internet search-source architecture and settle YOLO semantics, platform isolation support and compatibility rules before the respective implementations.
2. Deliver profile policy, isolation and protected-root enforcement before auto-approving shell commands.
3. Deliver prompt focus before or alongside message queuing, then verify warnings, layout, copying, command discovery, history, paste and provider recovery.
4. Deliver the internet search scope and run the cross-platform tests and manual TUI checks recorded in the packages.
5. Release only after P0 passes, every P1 item is delivered or the owner explicitly revises the release scope, and the independent [v0.5.0 quality and measurement gates](phase-2r-review.md#release-decisions) pass.

Phase 3 multimodality and Phase 4 desktop integrations remain the jointly planned v0.6.0 scope; later v0.7.0–v1.0.0 decisions are unchanged.
