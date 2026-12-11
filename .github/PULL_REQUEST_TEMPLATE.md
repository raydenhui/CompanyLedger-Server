## Summary

<!-- What changed and why. Link related issues (e.g. Closes #123 or Refs #123). -->

## Verification

- [ ] Foundation / CI checks pass
- [ ] Unit and HTTP + SQLite integration tests added and passing (when code changes)
- [ ] Container smoke & memory check completed (when runtime/Docker changes; see `docs/testing.md`)

## Checklist (check what applies)

- [ ] Updated `docs/architecture.md`, `docs/api-contract.md`, `docs/testing.md`, and/or `README.md`
- [ ] Verified API changes stay compatible with `CompanyLedger` and `nedyaR-cogs/fcfinance`
- [ ] Verified no `.env`, SQLite `.db`, API keys, or OAuth secrets are committed
