# Example NixOS host module: PostgreSQL, Forgejo, Actions runner, Agent Platform
# control plane and agent worker. Import this module into a host configuration,
# then provision runtime secret files under /run/secrets and the worker token
# file as documented in docs/knowledge/nixos-deployment-runbook.md.
#
# Secrets are deliberately not placed in Nix options or the Nix store. The
# service user `agent-platform` reads /run/secrets files (0640 root:agent-platform)
# and persists sbx sign-in state under /var/lib/agent-platform.
{ config, lib, pkgs, ... }:

let
  cfg = config.services.agent-platform-host;
  migrations = pkgs.runCommand "agent-platform-migrations" { } ''
    mkdir -p $out/share/agent-platform/migrations
    cp ${../../migrations}/*.up.sql $out/share/agent-platform/migrations/
  '';
  migrateScript = pkgs.writeShellScript "agent-platform-migrate" ''
    set -eu
    export PGHOST=127.0.0.1
    export PGUSER=agent-platform
    export PGDATABASE=agent-platform
    psql -v ON_ERROR_STOP=1 -c 'CREATE TABLE IF NOT EXISTS schema_migrations(name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())' >/dev/null
    for migration in ${migrations}/share/agent-platform/migrations/*.up.sql; do
      name="$(basename "$migration")"
      if [ "$(psql -Atc "SELECT 1 FROM schema_migrations WHERE name='$name'")" != "1" ]; then
        psql -v ON_ERROR_STOP=1 -f "$migration" >/dev/null
        psql -v ON_ERROR_STOP=1 -c "INSERT INTO schema_migrations(name) VALUES ('$name')" >/dev/null
      fi
    done
  '';
in
{
  imports = [
    ../../nix/modules/control-plane.nix
    ../../nix/modules/agent-worker.nix
  ];

  options.services.agent-platform-host = {
    enable = lib.mkEnableOption "the example Agent Platform host stack (PostgreSQL, Forgejo, Actions runner, control plane, worker)";
    forgejoUrl = lib.mkOption {
      type = lib.types.str;
      default = "http://127.0.0.1:3000";
      description = "Forgejo root URL used by the control plane and runner.";
    };
    runnerLabel = lib.mkOption {
      type = lib.types.str;
      default = "agent-platform";
      description = "Host runner label matching repository workflows (runs-on: <label>).";
    };
    controlPlaneEnvironmentFile = lib.mkOption {
      type = lib.types.str;
      default = "/run/secrets/agent-platform-control-plane.env";
      description = "Operator-provided runtime env file for the control plane.";
    };
    workerEnvironmentFile = lib.mkOption {
      type = lib.types.str;
      default = "/run/secrets/agent-platform-agent-worker.env";
      description = "Operator-provided runtime env file containing AP_WORKER_ID.";
    };
  };

  config = lib.mkIf cfg.enable {
    users.groups.agent-platform = { };
    users.users.agent-platform = {
      isSystemUser = true;
      group = "agent-platform";
      home = "/var/lib/agent-platform";
      createHome = true;
    };

    services.postgresql = {
      enable = true;
      package = pkgs.postgresql_17;
      ensureDatabases = [ "agent-platform" ];
      ensureUsers = [
        {
          name = "agent-platform";
          ensureDBOwnership = true;
        }
      ];
    };

    services.forgejo = {
      enable = true;
      settings = {
        server = {
          DOMAIN = "127.0.0.1";
          HTTP_PORT = 3000;
          ROOT_URL = "${cfg.forgejoUrl}/";
          DISABLE_SSH = true;
        };
        service = {
          DISABLE_REGISTRATION = true;
        };
        actions = {
          ENABLED = true;
        };
      };
    };

    services.gitea-actions-runner.instances.forgejo = {
      enable = true;
      name = "agent-platform-runner";
      url = "${cfg.forgejoUrl}/";
      tokenFile = "/run/secrets/forgejo-runner-token.env";
      labels = [ "${cfg.runnerLabel}:host" ];
      settings = {
        runner = {
          capacity = 1;
        };
        host = {
          workdir_parent = "/var/lib/agent-platform-runner/jobs";
        };
      };
    };

    systemd.services.agent-platform-migrate = {
      description = "Apply Agent Platform PostgreSQL migrations";
      wantedBy = [ "multi-user.target" ];
      after = [ "postgresql.service" ];
      wants = [ "postgresql.service" ];
      path = [ pkgs.postgresql_17 ];
      serviceConfig = {
        Type = "oneshot";
        RemainAfterExit = true;
        User = "agent-platform";
        ExecStart = migrateScript;
      };
    };

    services.agent-platform.control-plane = {
      enable = true;
      listenAddress = "127.0.0.1:8080";
      environmentFile = cfg.controlPlaneEnvironmentFile;
      user = "agent-platform";
    };
    systemd.services.agent-platform-control-plane = {
      after = [ "agent-platform-migrate.service" "forgejo.service" ];
      wants = [ "agent-platform-migrate.service" "forgejo.service" ];
    };

    services.agent-platform.agent-worker = {
      enable = true;
      controlPlaneURL = "http://127.0.0.1:8080";
      executionProfile = "docker-sandbox";
      environmentFile = cfg.workerEnvironmentFile;
      user = "agent-platform";
      protectHome = true;
      extraEnvironment = {
        HOME = "/var/lib/agent-platform";
      };
    };
    systemd.services.agent-platform-agent-worker = {
      after = [ "agent-platform-control-plane.service" ];
      wants = [ "agent-platform-control-plane.service" ];
      # The token is provisioned by the operator after creating the worker.
      unitConfig.ConditionPathExists = "/var/lib/agent-platform-agent-worker/worker-token";
    };
  };
}
