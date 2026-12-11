# CompanyLedger-Server

Lightweight self-hosted web app and API for FFXIV Free Company finance, chest audits, and submersible fleet management.

## Ecosystem

- **Web UI & API (`CompanyLedger-Server`)**: Shared treasury dashboard, member loans, audit history, and submersible analytics backed by embedded SQLite.
- **Dalamud Plugin ([CompanyLedger](https://github.com/raydenhui/CompanyLedger))**: Reads live FFXIV Chest Gil, consumables, and Submersible data; syncs to `CompanyLedger-Server` or runs standalone on PC.
- **Discord Bot Cog ([nedyaR-cogs/fcfinance](https://github.com/raydenhui/nedyaR-cogs))**: Optional Red-DiscordBot cog for Discord commands and ledger alerts.

## Status

Project foundation and API design are in progress. Until the server ships, Google Sheets + Apps Script remain the temporary sync backend.

## License

Apache-2.0
