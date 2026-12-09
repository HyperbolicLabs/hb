{
  description = "HyperbolicLabs/hb - Hyperbolic CLI Go Development Flake";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [
        "aarch64-darwin"
        "aarch64-linux"
        "x86_64-darwin"
        "x86_64-linux"
      ];
    in
    {
      devShells = nixpkgs.lib.genAttrs systems (system:
        let
          pkgs = import nixpkgs { inherit system; };
        in
        {
          default = pkgs.mkShell {
            buildInputs = [
              pkgs.gnumake
              pkgs.go_1_27
              pkgs.golangci-lint
              pkgs.gotools
            ];

            shellHook = ''
              echo "~~~ HyperbolicLabs/hb Go development environment ~~~"
              echo ""
              echo "Go version: $(go --version)"
              echo ""
              echo "Available make targets:"
              make help
            '';
          };
        });
    };
}
