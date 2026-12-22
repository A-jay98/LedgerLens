# LedgerLens

Self-hosted household spending tracker. Runs with one Docker Compose file on amd64 or arm64.

- Architecture: [docs/architecture.md](docs/architecture.md)
- Deploy: [deploy/README.md](deploy/README.md) (`compose.yaml`, `.env.example`)
- Dev: `nix develop` (or direnv), then `make` lists the commands (`make web-install gen check`).
- Image: `nix build .#image` (aarch64-linux on the arm runner). Each push to `main` publishes release `r<N>`: a cosign-signed image at `ghcr.io/a-jay98/ledgerlens` and linux-arm64 / darwin-arm64 binaries on GitHub Releases.
