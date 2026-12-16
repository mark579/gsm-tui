{
  description = "gsm-tui: Google Secret Manager across environments in one grid";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin" ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      packages = forAllSystems (pkgs: {
        default = pkgs.buildGoModule {
          pname = "gsm-tui";
          version = self.shortRev or "dirty";
          src = self;
          # Update when go.sum changes: set to lib.fakeHash, build, paste the "got:" hash.
          vendorHash = "sha256-Ys0amN+cPCc2KiJO8zOZcgb6/5oUZZ5ywb9Ua16C0Z0=";
          subPackages = [ "." ];
          ldflags = [ "-s" "-w" ];
        };
      });

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = with pkgs; [
            go
            gopls
            gotools # goimports
            golangci-lint
            gofumpt
            govulncheck
            gnumake
            lefthook
            actionlint
          ];
          shellHook = ''
            if [ -d .git ]; then lefthook install >/dev/null 2>&1 || true; fi
          '';
        };
      });
    };
}
