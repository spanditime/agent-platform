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
      default = "docker-sandbox";
      description = "Worker execution profile. Attempts always resolve execution.sandbox from project.yaml at the attempt revision and launch a Docker Sandbox; this value is reported in worker capabilities. Supported values are docker-sandbox and disposable-fixture.";
    };
    sandboxPackage = lib.mkOption {
      type = lib.types.nullOr lib.types.package;
      default = null;
      description = "Optional Docker Sandboxes (sbx) CLI package placed on the worker PATH. The host must run a reachable sandboxd daemon and provide sbx by default; docker-sbx is unfree in nixpkgs, so operators may set sandboxPackage explicitly.";
    };
    sandboxDaemon = lib.mkOption {
      type = lib.types.str;
      default = "";
      description = ''
        Host Docker Sandboxes (sbx) daemon endpoint forwarded to the worker, set as
        SBX_DAEMON. The host must provide the sbx CLI and run the sandboxd daemon
        when the worker runs inside a dev sandbox, so attempts launch sibling
        microVMs at the host level. When no host daemon is reachable the worker fails
        closed (refuses the attempt) rather than running unconfined. See
        docs/knowledge/sbx-interface.md and docs/architecture/deployment-packaging.md.
      '';
    };
    environmentFile = lib.mkOption {
      type = lib.types.str;
      description = "Runtime environment file containing AP_WORKER_ID (absolute path readable by the service user); the pre-issued worker token is read from the private 0600 token file in StateDirectory.";
    };
    user = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      description = "Optional system user to run the worker as. When null (default) systemd DynamicUser is used. Set a dedicated user with persistent home/state when sbx sign-in state (for example ~/.docker/.token_seed) must survive restarts.";
    };
    protectHome = lib.mkOption {
      type = lib.types.bool;
      default = true;
      description = "Apply systemd ProtectHome. Disable only when a configured non-dynamic user must read its sbx/Docker config from its home directory.";
    };
    extraEnvironment = lib.mkOption {
      type = lib.types.attrsOf lib.types.str;
      default = { };
      description = "Additional environment variables for the worker service (do not put secret values in Nix).";
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [
      {
        assertion = lib.hasPrefix "/" cfg.environmentFile;
        message = "services.agent-platform.agent-worker.environmentFile must be an absolute path";
      }
    ];

    systemd.services.agent-platform-agent-worker = {
      description = "Agent Platform agent worker";
      wantedBy = [ "multi-user.target" ];
      after = [ "network-online.target" ];
      wants = [ "network-online.target" ];
      # The host must make the sbx CLI and sandboxd available on PATH; the worker
      # fails closed if they are missing. No rootful Docker socket is exposed.
      path = [ pkgs.git pkgs.nix ] ++ lib.optional (cfg.sandboxPackage != null) cfg.sandboxPackage;
      environment = {
        AP_CONTROL_PLANE_URL = cfg.controlPlaneURL;
        AP_EXECUTION_PROFILE = cfg.executionProfile;
        AP_WORKER_TOKEN_FILE = "/var/lib/agent-platform-agent-worker/worker-token";
      } // lib.optionalAttrs (cfg.sandboxDaemon != "") {
        SBX_DAEMON = cfg.sandboxDaemon;
      } // cfg.extraEnvironment;
      serviceConfig = {
        ExecStart = lib.getExe cfg.package;
        EnvironmentFile = cfg.environmentFile;
        DynamicUser = cfg.user == null;
        User = lib.mkIf (cfg.user != null) cfg.user;
        StateDirectory = "agent-platform-agent-worker";
        StateDirectoryMode = "0700";
        WorkingDirectory = "/var/lib/agent-platform-agent-worker";
        NoNewPrivileges = true;
        ProtectSystem = "strict";
        ProtectHome = cfg.protectHome;
        PrivateTmp = true;
        Restart = "always";
        RestartSec = 5;
      };
    };
  };
}
