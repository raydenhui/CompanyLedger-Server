# Testing Workflow

`CompanyLedger-Server` uses a three-tier testing workflow to keep accounting math exact, API
contracts compatible with `CompanyLedger` and `nedyaR-cogs/fcfinance`, and resource usage low.

## Tier 1: Unit Tests (Offline)

Test pure domain logic without starting HTTP listeners or touching disk databases:

- Ledger balance and treasury reconciliation (`deposits + net_operating == chest_balance + loans`)
- Loan overdue compound-interest calculations and repayment allocations
- Gil parsing/formatting, category normalization, and Pass-Through scope handling
- API key hashing and constant-time comparison
- Google Sheet `FormRecord(Current)` CSV importer and UTF-8 CSV exporter
- Submarine voyage loot deduplication and MRM burn-rate math

Each test checks one behavior with explicit assertions on exact values.

## Tier 2: HTTP, SQLite & Cross-Client Contract Tests

Run full HTTP integration tests against an ephemeral SQLite database (`:memory:` or temporary file):

- **Auth & fail-closed checks:** Unauthenticated writes return `401`; read-only API keys cannot
  POST audits or transactions (`403`); revoked keys are rejected immediately.
- **End-to-end financial invariants:** Posting a sequence of deposits, loans, repayments, expenses,
  and chest audits produces exact expected balances and variances.
- **Idempotency & concurrency:** Replaying identical `voyages` sync payloads or concurrent Chest
  audit posts never corrupts SQLite WAL state or duplicates loot rows.
- **Contract compatibility:** Fixtures match the exact JSON payloads produced by
  `CompanyLedger.Core` and consumed by `nedyaR-cogs/fcfinance`.

## Tier 3: Container Smoke & Memory Footprint Checklist

Before tagging a release or changing container/runtime dependencies, verify single-container
behavior locally:

1. Start the container with a fresh volume (`docker compose up -d --build`).
2. Check `/api/v1/health` returns `200` within 5 seconds.
3. Inspect container memory usage (`docker stats --no-stream`) and confirm idle RSS stays within the
   lightweight target budget (`<= 30 MB` for Go or `<= 80 MB` for Python/.NET).
4. Verify Web UI login, API key creation, a Chest audit round-trip from `CompanyLedger`, and a
   query/log round-trip from `nedyaR-cogs/fcfinance`.
5. Restart the container and confirm SQLite WAL persistence across restarts.
