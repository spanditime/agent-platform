{ config, lib, pkgs, ... }:

let
  cfg = config.services.agent-platform.agent-worker;
in {
  options.services.agent-platform.agent-worker = {
    enable = lib.mkEnableOption "Agent Platform agent worker";
    package = lib.mkOption {
      type = lib.types.package;
      default = pkgs.callPackage ../packages/agent-worker.nix { };
      description = "Agent-worker executable package.";
    };
    controlPlaneURL = lib.mkOption {
      type = lib.types.str;
      default = "http://127.0.0.1:8080";
      description = "Control-plane URL. Current disposable fixture execution accepts loopback HTTP only.";
    };
    executionProfile = lib.mkOption {
      type = lib.types.str;
      default = "disposable-fixture";
      description = "Worker execution profile; only disposable-fixture is implemented.";
    };
    sandboxDaemon = lib.mkOption {
      type = lib.types.str;
      default = "";
      description = ''
        Host Docker Sandboxes (sbx) daemon endpoint forwarded to the worker, set as
        SBX_DAEMON. Required only for the docker-sandboxes execution backend on a
        host that can host sandboxes; the host must run the sandboxd daemon and the
        sbx CLI. When empty the worker fails closed (refuses the attempt) rather
        than running unconfined. See docs/knowledge/sbx-interface.md.
      '';
    };
    environmentFile = lib.mkOption {
      type = lib.types.path;
      description = "Runtime environment file containing AP_WORKER_ID; the pre-issued worker token is read from the private 0600 token file in StateDirectory.";
    };
  };

  config = lib.mkIf cfg.enable {
    systemd.services.agent-platform-agent-worker = {
      description = "Agent Platform agent worker";
      wantedBy = [ "multi-user.target" ];
      after = [ "network-online.target" ];
      wants = [ "network-online.target" ];
      path = [ pkgs.git pkgs.nix ];
      environment = {
        AP_CONTROL_PLANE_URL = cfg.controlPlaneURL;
        AP_EXECUTION_PROFILE = cfg.executionProfile;
        AP_WORKER_TOKEN_FILE = "/var/lib/agent-platform-agent-worker/worker-token";
      } // lib.optionalAttrs (cfg.sandboxDaemon != "") {
        SBX_DAEMON = cfg.sandboxDaemon;
      };
      serviceConfig = {
        ExecStart = lib.getExe cfg.package;
        EnvironmentFile = cfg.environmentFile;
        DynamicUser = true;
        StateDirectory = "agent-platform-agent-worker";
        WorkingDirectory = "/var/lib/agent-platform-agent-worker";
        NoNewPrivileges = true;
        ProtectSystem = "strict";
        ProtectHome = true;
        PrivateTmp = true;
        Restart = "always";
        RestartSec = 5;
      };
    };
  };
}
