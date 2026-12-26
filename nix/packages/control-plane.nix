{ buildGoModule, git }:

buildGoModule {
  pname = "agent-platform-control-plane";
  version = "0.1.0";
  src = ../..;
  subPackages = [ "cmd/control-plane" ];
  nativeCheckInputs = [ git ];
  vendorHash = "sha256-TsHxbrFBL7aDR8hazsC9a/c6RLxkNqaRgl8l/5ftH3k=";
  ldflags = [ "-s" "-w" ];
  postInstall = ''
    mv $out/bin/control-plane $out/bin/agent-platform-control-plane
  '';
  meta.mainProgram = "agent-platform-control-plane";
}
