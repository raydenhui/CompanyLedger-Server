# AGENTS.md

Guidance for coding agents working on `CompanyLedger-Server`. Read this before changing code.

## Project

`CompanyLedger-Server` is an open-source, lightweight self-hosted web application and REST API for
Final Fantasy XIV Free Company resource and finance management.

It replaces fragile hardcoded Google Sheets cell mappings and branched Google Forms with a single
low-memory backend and embedded web UI that multiple Free Company members and officers can share.

It sits at the center of a three-repo ecosystem with two user choices:

1. **Shared self-hosted mode (this repo + plugin + optional Discord cog).** One officer hosts
   `CompanyLedger-Server` (single container, embedded SQLite database, embedded web UI). Members use
   the web UI to inspect balances, loans, and fleet history. The `CompanyLedger` Dalamud plugin syncs
   live Chest Gil, consumables, and Submersible voyages via API key, and `nedyaR-cogs/fcfinance`
   can optionally connect for Discord commands and alerts.
2. **Standalone PC-local mode (plugin only).** Players who do not want to host a server use only
   the `CompanyLedger` plugin, which stores snapshots and history locally on their own PC.

Until Phase 2 implementation lands, Google Sheets + Forms remain the temporary working backend for
the companion repositories.

## Lightweight Architectural Invariants

Keep these constraints intact as the service is implemented:

- **Single lightweight service by default.** Run the HTTP API, static Web UI assets, and embedded
  SQLite (WAL mode) inside one process and one container with zero required external database,
  cache, or message broker daemon.
- **Low memory budget.** Target tiny idle RAM (`<= 30 MB` in Go or `<= 80 MB` in Python/NET) so
  small VPS nodes and homelabs can host it alongside game tools or Discord bots without bloat.
- **Zero-trust / fail-closed auth.**
  - Web UI sessions use Discord OAuth2 or explicit local admin credentials (never an open default
    write endpoint).
  - Plugin and Discord cog integrations authenticate with scoped Bearer API keys stored as SHA-256
    hashes (never plaintext in the database or logs).
- **Append-only audit and voyage history.** Never overwrite previous Chest audits or Submersible
  voyage loot snapshots like the legacy Google Sheet did. Store every event with timestamps so
  variance timelines, MRM burn rates, and per-route salvage ROI are exact.
- **Open-source neutrality.** Never hardcode private Free Company names, Discord webhooks, or live
  spreadsheet IDs in source code or default fixtures.
- **Versioned API contract.** Keep `/api/v1/` endpoints and payloads aligned with
  [docs/api-contract.md](docs/api-contract.md) so `CompanyLedger` and `nedyaR-cogs/fcfinance` stay
  compatible.

## Architecture Docs

- [docs/architecture.md](docs/architecture.md) — ecosystem diagram, lightweight stack evaluation,
  relational SQLite schema, and Google Sheets import/export design.
- [docs/api-contract.md](docs/api-contract.md) — shared `/api/v1/` HTTP endpoints, auth scopes, and
  JSON schemas.
- [docs/testing.md](docs/testing.md) — three-tier testing workflow, contract tests, and Docker
  memory-footprint checks.

## Scripts

Any repeatable dev, test, or container check belongs in `scripts/` as a POSIX bash script
(`#!/usr/bin/env bash` with `set -euo pipefail`):

- Accept paths, ports, and image names as flags; never hardcode user home paths or secrets.
- Fail early on invalid inputs.
- Keep scripts idempotent and under about 120 lines.
- Support `--what-if` / `--dry-run` on scripts that write or deploy files.

## Git workflow

`main` is the only long-lived branch and must always pass CI.

1. **Branch per feature.** Create a branch from an up-to-date `main` before the first edit (`feat/`,
   `fix/`, `docs/`, `chore/`, `test/`, `refactor/`).
2. **Commit at milestones.** One commit per logical stage, not one huge commit at the end.
3. **Push when a stage is done.** Do not sit on unpushed work across sessions.
4. **Open one pull request when the feature is complete.** The PR body states what changed, why, and
   how it was verified.
5. **Squash merge, then delete the branch.**

Commit messages use Conventional Commits:

```
<type>(<scope>): <short summary>

<optional body: what changed and why>
```

Types in use: `feat`, `fix`, `docs`, `test`, `refactor`, `chore`, `perf`. Scope is the area (`api`,
`db`, `ui`, `auth`, `docker`, `docs`, `ci`, `repo`).

Never force-push to `main`. Never commit directly to `main`.

## Testing

Run the test suite and CI checks before opening a pull request. Read [docs/testing.md](docs/testing.md):

1. **Unit tests** — pure ledger math, loan interest calculations, CSV import/export, token hashing,
   and validation logic.
2. **Integration & contract tests** — real HTTP requests against an ephemeral SQLite database
   verifying `/api/v1/` compatibility with `CompanyLedger` and `nedyaR-cogs/fcfinance`.
3. **Container & memory smoke check** — single-command container startup and RSS memory inspection.

## Writing

Write plain text. Use short sentences and common words.

- Say "use" not "utilize". Say "start" not "initialize". Say "check" not "ascertain".
- One idea per sentence. Comments explain *why*, not *what*.
- Update `README.md`, `docs/architecture.md`, `docs/api-contract.md`, and `docs/testing.md` in the
  same pull request when API routes, schema, or deployment behavior change.

## Boundaries

**Always**

- Run all tests and CI checks before opening a pull request.
- Add unit and HTTP integration tests when adding endpoints or database queries.
- Redact API keys, OAuth secrets, session keys, and webhook URLs in logs and docs.

**Never**

- Commit `.env` files, SQLite `.db` files, OAuth client secrets, or personal FC data.
- Commit directly to `main` or force-push.
- Require an external database container (PostgreSQL/Redis) for the default lightweight setup.
- Log Bearer tokens, password hashes, or Discord webhook URLs.

## Small changes

Make the smallest change that reaches the goal. Do not add abstractions or infrastructure for
problems the project does not have yet.
