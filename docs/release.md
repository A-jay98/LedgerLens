# Releases

Every push to `main` runs CI, then `.github/workflows/release.yml`, which publishes release `r<run number>`:

- Multi-arch (amd64 + arm64) image `ghcr.io/a-jay98/ledgerlens:r<N>` (also `:latest`), public, built natively per architecture by `nix build .#image` (non-root uid 10001, poppler + tesseract-eng + CA certs). Pin a tag or the digest to control updates.
- Keyless cosign signature on the image digest and on `SHA256SUMS`.
- Release assets: `ledgerlens-linux-arm64`, `ledgerlens-linux-amd64`, `ledgerlens-darwin-arm64` and `SHA256SUMS(.bundle)`. The release notes carry the image digest to pin as `LEDGERLENS_VERSION`/image in `.env`.

Verify:

```sh
cosign verify ghcr.io/a-jay98/ledgerlens@sha256:<digest> \
  --certificate-identity https://github.com/A-jay98/LedgerLens/.github/workflows/release.yml@refs/heads/main \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## Nix hashes

`flake.nix` pins two fixed-output hashes (`pnpmDeps.hash`, `vendorHash`). After changing `web/pnpm-lock.yaml` or `go.mod`/`go.sum`, set the changed one to `lib.fakeHash`, run `nix build .#image`, and paste the `got:` hash.
