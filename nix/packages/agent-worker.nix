{ buildGoModule }:

buildGoModule {
  pname = "agent-platform-agent-worker";
  version = "0.1.0";
  src = ../..;
  subPackages = [ "cmd/agent-worker" ];
  vendorHash = "sha256-9lMQHbaI8xx6FanfHc7NlOEjdshJ58D8d4Xw8f6A8EU=";
  ldflags = [ "-s" "-w" ];
  postInstall = ''
    mv $out/bin/agent-worker $out/bin/agent-platform-agent-worker
  '';
  meta.mainProgram = "agent-platform-agent-worker";
}
