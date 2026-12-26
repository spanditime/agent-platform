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
      type = lib.types.str;
      description = "Runtime environment file containing AP_DATABASE_URL and optional first-boot settings (AP_ADMIN_USER, AP_ADMIN_PASSWORD, AP_BOOTSTRAP_SECRET_FILE). AP_ADMIN_TOKEN is an optional legacy fixture path. The credential key is configured through the console. Must be an absolute path readable by the service user.";
    };
    user = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      description = "Optional system user to run the control plane as. When null (default) systemd DynamicUser is used. Set a dedicated user when runtime secret files or a persistent sbx login state must be accessible.";
    };
    protectHome = lib.mkOption {
      type = lib.types.bool;
      default = true;
      description = "Apply systemd ProtectHome. Disable only when a configured non-dynamic user must read credentials from its home directory.";
    };
    extraEnvironment = lib.mkOption {
      type = lib.types.attrsOf lib.types.str;
      default = { };
      description = "Additional environment variables for the control-plane service (do not put secret values in Nix).";
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [
      {
        assertion = lib.hasPrefix "/" cfg.environmentFile;
        message = "services.agent-platform.control-plane.environmentFile must be an absolute path";
      }
    ];

    systemd.services.agent-platform-control-plane = {
      description = "Agent Platform control plane";
      wantedBy = [ "multi-user.target" ];
      after = [ "network-online.target" ];
      wants = [ "network-online.target" ];
      environment = {
        AP_LISTEN_ADDR = cfg.listenAddress;
      } // cfg.extraEnvironment;
      serviceConfig = {
        ExecStart = lib.getExe cfg.package;
        EnvironmentFile = cfg.environmentFile;
        DynamicUser = cfg.user == null;
        User = lib.mkIf (cfg.user != null) cfg.user;
        StateDirectory = "agent-platform-control-plane";
        StateDirectoryMode = "0700";
        NoNewPrivileges = true;
        ProtectSystem = "strict";
        ProtectHome = cfg.protectHome;
        PrivateTmp = true;
        Restart = "on-failure";
      };
    };
  };
}
