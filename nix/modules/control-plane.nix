{ config, lib, pkgs, ... }:

let
  cfg = config.services.agent-platform.control-plane;
in {
  options.services.agent-platform.control-plane = {
    enable = lib.mkEnableOption "Agent Platform control plane";
    package = lib.mkOption {
      type = lib.types.package;
      default = pkgs.callPackage ../packages/control-plane.nix { };
      description = "Control-plane executable package.";
    };
    listenAddress = lib.mkOption {
      type = lib.types.str;
      default = "127.0.0.1:8080";
      description = "HTTP listen address.";
    };
    environmentFile = lib.mkOption {
      type = lib.types.path;
      description = "Runtime environment file containing AP_DATABASE_URL and optional first-boot settings (AP_ADMIN_USER, AP_ADMIN_PASSWORD, AP_BOOTSTRAP_SECRET_FILE). AP_ADMIN_TOKEN is an optional legacy fixture path. The credential key is configured through the console.";
    };
  };

  config = lib.mkIf cfg.enable {
    systemd.services.agent-platform-control-plane = {
      description = "Agent Platform control plane";
      wantedBy = [ "multi-user.target" ];
      after = [ "network-online.target" ];
      wants = [ "network-online.target" ];
      environment.AP_LISTEN_ADDR = cfg.listenAddress;
      serviceConfig = {
        ExecStart = lib.getExe cfg.package;
        EnvironmentFile = cfg.environmentFile;
        DynamicUser = true;
        StateDirectory = "agent-platform-control-plane";
        StateDirectoryMode = "0700";
        NoNewPrivileges = true;
        ProtectSystem = "strict";
        ProtectHome = true;
        PrivateTmp = true;
        Restart = "on-failure";
      };
    };
  };
}
