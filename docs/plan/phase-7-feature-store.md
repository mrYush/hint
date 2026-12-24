# Phase 7 — Feature store (third-party catalog)

> Status: Planned · Target release: **v0.9.0 preview and v1.0.0 stable** · Estimate: 10–14 weeks (part-time)
> Depends on: Phase 2 (MCP), Phase 1 (stable agentapi)

## Release boundaries

- **v0.8.0** reviews contract compatibility, extension lifecycle, isolation and resource budgets before external distribution.
- **v0.9.0** delivers a preview SDK, extension API, templates and Feature Store with installation, update and trust checks.
- **v1.0.0** requires the acceptance criteria below, documented compatibility guarantees and an upgrade test using a third-party preview extension.

## Goal

The public tool/skill library from the original product vision: third-party
developers package, publish, and distribute extensions; users discover and
install them safely.

## Work packages

### WP7.1 — Package formats

**Branch:** `dev/wp7.1-package-formats`

- [ ] **MCP server** (any language) — primary format
- [ ] **Declarative skill**: folder with manifest + prompt + resources (the common skills layout)
- [ ] **Go plugin** compiled to a separate binary (spawned, not `plugin.so`)
- [ ] Manifest schema: name, version, entry point, declared permission classes, platforms

### WP7.2 — Installation and updates

**Branch:** `dev/wp7.2-install-updates`

Reference — Pi packages.

- [ ] `hint install npm:<pkg> | git:<repo>@<tag> | https://…`
- [ ] Versions pinned in a lockfile; `hint update` upgrades explicitly
- [ ] `hint list` / `hint uninstall`
- [ ] Project-local vs. global installs

### WP7.3 — Trust model

**Branch:** `dev/wp7.3-trust-model`

Reference — Pi trust.json.

- [ ] Project-scoped packages require explicit directory trust
- [ ] Release signatures verified on install
- [ ] Manifest-declared permission classes shown to the user **before** install
- [ ] Sandbox by default for installed tools; MCP output remains untrusted input
- [ ] Revocation path: a package can be flagged and disabled remotely (opt-in check)

### WP7.4 — Catalog

**Branch:** `dev/wp7.4-catalog`

- [ ] Stage 1: static registry — a git repository with an index (early-Homebrew model)
- [ ] CI validation of submitted manifests (schema, signature, permission sanity)
- [ ] Stage 2: website with search and ratings
- [ ] Moderation/review policy documented

### WP7.5 — SDK and templates

**Branch:** `dev/wp7.5-sdk-templates`

- [ ] Publish `pkg/agentapi` as a stable, semver-ed module
- [ ] `hint-tool-template` repositories (Go and TypeScript)
- [ ] Developer docs: how to build, test, and publish an extension

### WP7.6 — Subscription-gated model access (design spike first)

**Branch:** `dev/wp7.6-subscription-access`

Design and rejected alternatives: [`subscription-access.md`](subscription-access.md).
Open question Q9 in [`../../PLAN.md`](../../PLAN.md); risk R9 in [`risks.md`](risks.md).

- [ ] **Spike before code**: written decision on the gateway shape
      (passthrough vs. task-shaped), a threat model, and a note on upstream
      provider terms — see the spike's acceptance list
- [ ] Explicit credential/token-source option on the provider clients, so a
      rotating token stops depending on a `RoundTripper` overwriting
      `Authorization`
- [ ] `kind: hint-gateway` profile type (no config-schema break)
- [ ] Device Authorization Grant (RFC 8628) issuance, keychain storage with a
      documented file fallback, sender-constrained tokens (DPoP/mTLS)
- [ ] `hint auth login | devices | revoke`
- [ ] Quotas, per-device rate limits, server-side revocation
- [ ] Every feature verified to work end-to-end with a user-supplied key only

## Acceptance criteria

1. A third-party developer goes from template to installed, working tool in
   under 30 minutes using only public docs.
2. Installing a package shows its requested permissions; the agent cannot use
   an undeclared class.
3. A tampered package (bad signature) refuses to install.
4. The registry index is browsable and searchable (`hint search <term>`).
5. No feature requires the subscription gateway: a user with only their own
   provider key, or only a local model, reaches every capability.
