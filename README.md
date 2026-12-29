# LedgerLens

Self-hosted household spending tracker. Runs with one Docker Compose file on amd64 or arm64.

- Architecture: [docs/architecture.md](docs/architecture.md)
- Deploy: [deploy/README.md](deploy/README.md) (`compose.yaml`, `.env.example`)
- Guides: [imports](docs/imports.md) (statements, OFX, CSV, OCR, phone upload), [shortcut](docs/shortcut.md) (iPhone upload), [receipts](docs/receipts.md), [insights](docs/insights.md), [recurring](docs/recurring.md), [llm](docs/llm.md), [admin](docs/admin.md), [Claude Desktop and Claude Code](docs/mcp.md)
- Dev: `nix develop` (or direnv), then `make` lists the commands (`make web-install gen check`).
- Image: `nix build .#image` (aarch64-linux on the arm runner). Each push to `main` publishes release `r<N>`: a cosign-signed image at `ghcr.io/a-jay98/ledgerlens` and linux-arm64 / darwin-arm64 binaries on GitHub Releases.
- End-to-end check: `nix develop .#e2e`, then `bash e2e/run.sh` (real server, Postgres, fake OIDC, headless Chromium).
