{
  description = "Agent Platform development environment";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    openspec.url = "github:Fission-AI/OpenSpec";
  };

  outputs = { self, nixpkgs, openspec }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f system);
    in {
      devShells = forAllSystems (system:
        let pkgs = nixpkgs.legacyPackages.${system};
        in {
          default = pkgs.mkShell {
            packages = [
              pkgs.go
              pkgs.git
              pkgs.go-task
              pkgs.nodejs_24
              pkgs.yq-go
              pkgs.check-jsonschema
              pkgs.postgresql_17
              pkgs.forgejo
              pkgs.forgejo-runner
              pkgs.curl
              openspec.packages.${system}.default
            ];
          };
        });
    };
}
