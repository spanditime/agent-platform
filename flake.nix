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
      packages = forAllSystems (system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          controlPlane = pkgs.callPackage ./nix/packages/control-plane.nix { };
          agentWorker = pkgs.callPackage ./nix/packages/agent-worker.nix { };
        in {
          control-plane = controlPlane;
          agent-worker = agentWorker;
          default = controlPlane;
        });
      nixosModules = {
        control-plane = import ./nix/modules/control-plane.nix;
        agent-worker = import ./nix/modules/agent-worker.nix;
        agent-platform-host = import ./deploy/nixos/agent-platform-host.nix;
      };
      nixosConfigurations.agent-platform-minimal = nixpkgs.lib.nixosSystem {
        system = "x86_64-linux";
        modules = [ ./deploy/nixos/minimal-host.nix ];
      };
      checks = forAllSystems (system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          mkSystem = modules: nixpkgs.lib.nixosSystem { inherit system modules; };
          controlEnabled = mkSystem [ self.nixosModules.control-plane ({ ... }: {
            system.stateVersion = "25.11";
            services.agent-platform.control-plane = {
              enable = true;
              package = pkgs.hello;
              environmentFile = "/run/secrets/control-plane.env";
            };
          }) ];
          controlDisabled = mkSystem [ self.nixosModules.control-plane ({ ... }: { system.stateVersion = "25.11"; }) ];
          workerEnabled = mkSystem [ self.nixosModules.agent-worker ({ ... }: {
            system.stateVersion = "25.11";
            services.agent-platform.agent-worker = {
              enable = true;
              package = pkgs.hello;
              environmentFile = "/run/secrets/worker.env";
            };
          }) ];
          workerDisabled = mkSystem [ self.nixosModules.agent-worker ({ ... }: { system.stateVersion = "25.11"; }) ];
          checkModule = name: condition:
            if condition then pkgs.runCommand name { } "touch $out"
            else throw "${name} module evaluation failed";
        in {
          control-plane = self.packages.${system}.control-plane;
          agent-worker = self.packages.${system}.agent-worker;
          control-plane-module = checkModule "control-plane-module" (
            controlEnabled.config.systemd.services.agent-platform-control-plane.serviceConfig.ExecStart == nixpkgs.lib.getExe pkgs.hello
            && controlEnabled.config.systemd.services.agent-platform-control-plane.serviceConfig.EnvironmentFile == "/run/secrets/control-plane.env"
            && controlEnabled.config.systemd.services.agent-platform-control-plane.serviceConfig.DynamicUser
            && !(builtins.hasAttr "agent-platform-control-plane" controlDisabled.config.systemd.services)
          );
          agent-worker-module = checkModule "agent-worker-module" (
            workerEnabled.config.systemd.services.agent-platform-agent-worker.serviceConfig.ExecStart == nixpkgs.lib.getExe pkgs.hello
            && workerEnabled.config.systemd.services.agent-platform-agent-worker.serviceConfig.EnvironmentFile == "/run/secrets/worker.env"
            && workerEnabled.config.systemd.services.agent-platform-agent-worker.serviceConfig.DynamicUser
            && !(builtins.hasAttr "AP_DATABASE_URL" workerEnabled.config.systemd.services.agent-platform-agent-worker.environment)
            && !(builtins.hasAttr "agent-platform-agent-worker" workerDisabled.config.systemd.services)
          );
        });
      devShells = forAllSystems (system:
        let pkgs = nixpkgs.legacyPackages.${system};
        in {
          default = pkgs.mkShell {
            packages = [
              pkgs.go
              pkgs.git
              pkgs.go-task
              pkgs.nodejs_24
              pkgs.pnpm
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
