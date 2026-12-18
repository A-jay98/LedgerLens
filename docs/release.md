# Releases

Every push to `main` runs CI, then `.github/workflows/release.yml`, which publishes release `r<run number>`:

- Image `ghcr.io/a-jay98/ledgerlens:r<N>`, built by `nix build .#image` (aarch64, non-root uid 10001, poppler + tesseract-eng + CA certs). The tag is only a label: deploy by digest.
- Keyless cosign signature on the image digest and on `SHA256SUMS`.
- Release assets: `ledgerlens-linux-arm64`, `ledgerlens-darwin-arm64`, `SHA256SUMS(.bundle)`, and `release.json` (`tag`, `commit`, `image`, `digest`) for the host updater.

Verify:

```sh
cosign verify ghcr.io/a-jay98/ledgerlens@sha256:<digest> \
  --certificate-identity https://github.com/A-jay98/LedgerLens/.github/workflows/release.yml@refs/heads/main \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## Nix hashes

`flake.nix` pins two fixed-output hashes (`pnpmDeps.hash`, `vendorHash`). After changing `web/pnpm-lock.yaml` or `go.mod`/`go.sum`, set the changed one to `lib.fakeHash`, run `nix build .#image`, and paste the `got:` hash.
