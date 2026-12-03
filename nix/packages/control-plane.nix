{ buildGoModule }:

buildGoModule {
  pname = "agent-platform-control-plane";
  version = "0.1.0";
  src = ../..;
  subPackages = [ "cmd/control-plane" ];
  vendorHash = "sha256-9lMQHbaI8xx6FanfHc7NlOEjdshJ58D8d4Xw8f6A8EU=";
  ldflags = [ "-s" "-w" ];
  postInstall = ''
    mv $out/bin/control-plane $out/bin/agent-platform-control-plane
  '';
  meta.mainProgram = "agent-platform-control-plane";
}
