{ buildGoModule, git }:

buildGoModule {
  pname = "agent-platform-agent-worker";
  version = "0.1.0";
  src = ../..;
  subPackages = [ "cmd/agent-worker" ];
  nativeCheckInputs = [ git ];
  vendorHash = "sha256-TsHxbrFBL7aDR8hazsC9a/c6RLxkNqaRgl8l/5ftH3k=";
  ldflags = [ "-s" "-w" ];
  postInstall = ''
    mv $out/bin/agent-worker $out/bin/agent-platform-agent-worker
  '';
  meta.mainProgram = "agent-platform-agent-worker";
}
