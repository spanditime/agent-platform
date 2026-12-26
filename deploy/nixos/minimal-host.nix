# Minimal deployable NixOS configuration for validation and as a host starting
# point. Import deploy/nixos/agent-platform-host.nix into your real host config
# and provide operator secret files; this file wires the example stack with
# minimal bootloader/network settings.
{ config, lib, pkgs, ... }:

{
  imports = [ ./agent-platform-host.nix ];

  system.stateVersion = "25.11";
  networking.hostName = "agent-platform-minimal";

  # Real hosts keep their hardware/boot configuration; disabled here so the
  # system closure can be built and inspected without hardware assumptions.
  boot.loader.grub.enable = false;
  fileSystems."/" = {
    device = "/dev/disk/by-label/nixos";
    fsType = "ext4";
  };

  services.agent-platform-host.enable = true;
  services.agent-platform-host.forgejoUrl = "http://127.0.0.1:3000";

  systemd.tmpfiles.rules = [
    "d /run/secrets 0750 root agent-platform -"
    "d /var/lib/agent-platform-runner 0750 gitea-runner gitea-runner -"
  ];
}
