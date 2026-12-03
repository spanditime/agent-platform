# Managed-project flake template

This template puts OpenCode in the managed repository's pinned development shell. The worker must enter that shell under an approved isolation profile, then verify the resolved executable and supported interface. The Agent Platform development flake does not supply the managed project's agent.

Copy `flake.nix` and its `flake.lock` into a new managed repository, then review and update its dependencies. The lock pins the tested nixpkgs revision; do not omit it. Run `nix develop --command opencode --version` in a disposable repository to check the capability. No agent process should be launched by the platform until workspace isolation has been approved.
