{
  description = "ServerSnag: Hetzner Cloud availability alerts";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs =
    { nixpkgs, ... }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin" ];
      forAllSystems = fn: nixpkgs.lib.genAttrs systems (system: fn (import nixpkgs { inherit system; }));
    in
    {
      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = with pkgs; [
            go_1_27
            golangci-lint
            gotools
            govulncheck
            goreleaser
            bun
            nodejs
            just
            sqlite
            prek
            actionlint
            gitleaks
            zizmor
            librsvg
            mailpit
          ];
        };
      });
    };
}
