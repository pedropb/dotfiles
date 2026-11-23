{ config, lib, pkgs, ultimateGatewayConfig, ... }:
let
  home = config.home.homeDirectory;
  dir = "${config.xdg.configHome}/ultimate";
  gateway = pkgs.runCommand "ultimate-tailnet-gateway" { nativeBuildInputs = [ pkgs.go ]; } ''
    export HOME=$TMPDIR GO111MODULE=off CGO_ENABLED=0
    mkdir -p $out/bin
    go build -trimpath -o $out/bin/ultimate-gateway ${../config/ultimate/gateway.go}
  '';
  path = "${lib.makeBinPath [ pkgs.lego pkgs.jq ]}:/usr/local/bin:/usr/bin:/bin";
  agent = program: {
    ProgramArguments = program;
    EnvironmentVariables.PATH = path;
    RunAtLoad = true;
  };
in lib.mkIf (pkgs.stdenv.isDarwin && ultimateGatewayConfig != null) {
  xdg.configFile."ultimate/gateway.json".source = ultimateGatewayConfig;
  xdg.configFile."ultimate/private-gateway".source = ../config/ultimate/private-gateway;
  home.file.".ultimate/extensions/private-gateway".source = config.lib.file.mkOutOfStoreSymlink "${dir}/private-gateway";
  home.packages = [ (pkgs.writeShellScriptBin "ultimate-gateway-dns" ''
    export PATH=${path}
    exec ${pkgs.python3}/bin/python3 ${../config/ultimate/dns.py}
  '') ];
  launchd.agents.ultimate-gateway = {
    enable = true;
    config = agent [ "${gateway}/bin/ultimate-gateway" ultimateGatewayConfig ] // {
      KeepAlive = true;
      ThrottleInterval = 15;
      StandardErrorPath = "${home}/Library/Logs/ultimate-gateway.log";
    };
  };
  launchd.agents.ultimate-certificate = {
    enable = true;
    config = agent [ "/bin/sh" "${../config/ultimate/certificates.sh}" ] // {
      StartInterval = 86400;
      StandardErrorPath = "${home}/Library/Logs/ultimate-certificate.log";
    };
  };
}
