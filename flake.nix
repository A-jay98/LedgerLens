{
  description = "LedgerLens: self-hosted household spending tracker";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";
    treefmt-nix = {
      url = "github:numtide/treefmt-nix";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };

  outputs =
    {
      self,
      nixpkgs,
      treefmt-nix,
      ...
    }:
    let
      systems = [
        "aarch64-darwin"
        "x86_64-darwin"
        "aarch64-linux"
        "x86_64-linux"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
      treefmt = forAllSystems (
        pkgs:
        treefmt-nix.lib.evalModule pkgs {
          projectRootFile = "flake.nix";
          programs = {
            nixfmt.enable = true;
            gofumpt.enable = true;
            # web/ is formatted by its own pinned Biome (`make web-fmt`).
          };
          settings.global.excludes = [
            "web/**"
            "*.gen.go"
            "internal/db/dbq/**"
          ];
        }
      );

      # Container image: aarch64-linux only (the Docker host). Built natively on an arm runner.
      imageFor =
        pkgs:
        let
          bin = self.packages.${pkgs.stdenv.hostPlatform.system}.ledgerlens;
        in
        pkgs.dockerTools.buildLayeredImage {
          name = "ghcr.io/a-jay98/ledgerlens";
          tag = "dev";
          contents = [
            bin
            pkgs.cacert
            pkgs.poppler-utils
            (pkgs.tesseract.override { enableLanguages = [ "eng" ]; })
            pkgs.tzdata
            (pkgs.runCommand "ledgerlens-fs" { } ''
              mkdir -p $out/data $out/control $out/tmp
            '')
          ];
          # Non-root; /data and /control are mounted volumes owned by this uid.
          fakeRootCommands = ''
            chown 10001:10001 data control
            chmod 1777 tmp
          '';
          enableFakechroot = false;
          config = {
            Entrypoint = [ "${bin}/bin/ledgerlens" ];
            Cmd = [ "serve" ];
            User = "10001:10001";
            WorkingDir = "/data";
            ExposedPorts."8087/tcp" = { };
            Env = [
              "SSL_CERT_FILE=${pkgs.cacert}/etc/ssl/certs/ca-bundle.crt"
              "TZDIR=${pkgs.tzdata}/share/zoneinfo"
              "PATH=/bin"
              "TESSDATA_PREFIX=/share/tessdata"
              "LEDGERLENS_LISTEN=:8087"
            ];
            Labels = {
              "org.opencontainers.image.source" = "https://github.com/A-jay98/LedgerLens";
              "org.opencontainers.image.title" = "ledgerlens";
            };
          };
        };
    in
    {
      packages = forAllSystems (
        pkgs:
        rec {
          default = ledgerlens;
          # The built SPA, embedded into the Go binary.
          web = pkgs.stdenvNoCC.mkDerivation (finalAttrs: {
            pname = "ledgerlens-web";
            version = "0";
            src = ./web;
            nativeBuildInputs = [
              pkgs.nodejs_24
              pkgs.pnpmConfigHook
              pkgs.pnpm
            ];
            pnpmDeps = pkgs.fetchPnpmDeps {
              inherit (finalAttrs) pname version src;
              fetcherVersion = 5;
              hash = pkgs.lib.fakeHash; # replace with the "got:" hash printed by the first build
            };
            buildPhase = "pnpm build";
            installPhase = "cp -r dist $out";
          });
          ledgerlens = pkgs.buildGoModule {
            pname = "ledgerlens";
            version = self.shortRev or self.dirtyShortRev or "dev";
            src = pkgs.lib.cleanSource self;
            vendorHash = pkgs.lib.fakeHash; # replace with the "got:" hash printed by the first build
            subPackages = [ "cmd/ledgerlens" ];
            env.CGO_ENABLED = "0";
            preBuild = ''
              rm -rf internal/web/dist && cp -r ${web} internal/web/dist
            '';
            ldflags = [
              "-s"
              "-X github.com/a-jay98/ledgerlens/internal/buildinfo.Version=${self.shortRev or "dev"}"
              "-X github.com/a-jay98/ledgerlens/internal/buildinfo.Commit=${self.rev or "dirty"}"
            ];
          };
        }
        // pkgs.lib.optionalAttrs pkgs.stdenv.hostPlatform.isLinux { image = imageFor pkgs; }
      );

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = [
            pkgs.go_1_26
            pkgs.gopls
            pkgs.golangci-lint
            pkgs.goose
            pkgs.sqlc
            pkgs.oapi-codegen
            pkgs.postgresql_17
            pkgs.nodejs_24
            pkgs.pnpm
            pkgs.biome
            pkgs.poppler-utils
            pkgs.tesseract
            pkgs.cosign
            pkgs.skopeo # release workflow: push the image archive to GHCR
            pkgs.gnumake # macOS ships make 3.81, which lacks .ONESHELL
            treefmt.${pkgs.stdenv.hostPlatform.system}.config.build.wrapper
          ];
        };
      });

      formatter = forAllSystems (pkgs: treefmt.${pkgs.stdenv.hostPlatform.system}.config.build.wrapper);

      checks = forAllSystems (pkgs: {
        formatting = treefmt.${pkgs.stdenv.hostPlatform.system}.config.build.check self;
        devShell = self.devShells.${pkgs.stdenv.hostPlatform.system}.default;
      });
    };
}
