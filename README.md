# LedgerLens

Self-hosted household spending tracker. Runs on a single Docker host with Docker Compose.

- Architecture: [docs/architecture.md](docs/architecture.md)
- Deploy: [deploy/README.md](deploy/README.md) (`deploy/compose.yaml`)
- Dev: `nix develop` (or direnv), then `make` lists the commands (`make web-install gen check`).
- Image: `nix build .#image` (aarch64-linux on the arm runner). Each push to `main` publishes release `r<N>`: a cosign-signed image at `ghcr.io/a-jay98/ledgerlens` and linux-arm64 / darwin-arm64 binaries on GitHub Releases.
