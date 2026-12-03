# Application packaging

The root flake packages the implemented control plane and agent worker for `x86_64-linux` and `aarch64-linux`. The default package is the control plane. The environment worker is still a placeholder and has no package or service module.

Build with `nix build .#control-plane` or `nix build .#agent-worker`. Run `task validate:packaging` to build packages and evaluate both NixOS modules. `nix flake check --all-systems` additionally builds on every declared system when a compatible builder is available. These checks do not start a service or prove deployment safety.

Import `nixosModules.control-plane` and set `services.agent-platform.control-plane.enable = true`. Supply `environmentFile` as an absolute runtime path such as `/run/secrets/control-plane.env`, containing `AP_DATABASE_URL`, `AP_ADMIN_TOKEN`, and `AP_WORKER_TOKEN`; optional integration credentials also belong there. Set `listenAddress` for the HTTP bind address. Provision PostgreSQL and apply migrations separately before starting the service. The module does not manage the database or create credentials.

Import `nixosModules.agent-worker` independently and set `services.agent-platform.agent-worker.enable = true`. Its `environmentFile` must provide `AP_WORKER_ID`, `AP_WORKER_TOKEN`, and `AP_WORKER_MODEL`. `controlPlaneURL` defaults to loopback HTTP. Only the `disposable-fixture` execution profile is implemented; it requires loopback services and fixture repositories. This module does not grant database access. It supplies Git and Nix to the service, but the operator must separately provide Nix daemon permissions, a pinned managed-project flake with the agent executable, local fixture services, and any needed model credential. Do not treat the worker package as a production execution profile.

The worker command handles one claim per invocation. Its service restarts after a clean exit so it can check for another claim; the current fixed restart delay is five seconds.

Both services use dynamic service identities and systemd environment files. Secret values must remain in files outside the Nix store. A file path alone is placed in the generated unit; do not put credential values in Nix options or the flake. Package overrides are available through each module's `package` option. The modules do not configure host network isolation, credentials, or deployment rollout.
