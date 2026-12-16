{
  description = "gsm-tui: Google Secret Manager across environments in one grid";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin" ];
      # Remove this fallback once nixos-unstable includes NixOS/nixpkgs#599489.
      goFor = pkgs:
        if pkgs.lib.versionAtLeast pkgs.go.version "1.27.5" then pkgs.go
        else pkgs.go_1_27.overrideAttrs (final: _: {
          version = "1.27.5";
          src = pkgs.fetchurl {
            url = "https://go.dev/dl/go${final.version}.src.tar.gz";
            hash = "sha256-cri6xmlmaxpycG8HA7q/iTbzFhg6/UzcR5rbKlmzR3k=";
          };
        });
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      packages = forAllSystems (pkgs: {
        default = (pkgs.buildGoModule.override { go = goFor pkgs; }) {
          pname = "gsm-tui";
          meta.mainProgram = "gsm";
          postInstall = ''mv "$out/bin/gsm-tui" "$out/bin/gsm"'';
          version = self.shortRev or "dirty";
          src = self;
          # Update when vendored packages change: set to lib.fakeHash, build, paste the "got:" hash.
          vendorHash = "sha256-+OjIX50yFfhLlqIJAQc07KbLXTIaM18mg+W7oH5q6NU=";
          subPackages = [ "." ];
          ldflags = [ "-s" "-w" ];
        };
      });

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = with pkgs; [
            (goFor pkgs)
            gopls
            gotools # goimports
            golangci-lint
            gofumpt
            govulncheck
            gnumake
            tmux
            lefthook
            actionlint
          ] ++ lib.optionals stdenv.hostPlatform.isLinux [ strace util-linux ];
          shellHook = ''
            if [ -d .git ]; then lefthook install >/dev/null 2>&1 || true; fi
          '';
        };
      });
    };
}
