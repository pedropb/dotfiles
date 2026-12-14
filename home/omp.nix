{ lib, stdenvNoCC, fetchurl }:
let
  version = "19.6.0";
  sources = {
    aarch64-darwin = {
      asset = "omp-darwin-arm64";
      hash = "sha256-d2Y1e4r8OPOVQ3G0+HOq1Mqwm4XEQXE7raA1w6035FM=";
    };
    x86_64-darwin = {
      asset = "omp-darwin-x64";
      hash = "sha256-AmUavKjKPTJPSGiJlIlYdD8oiQPjtFg7IJfGV2TW1dg=";
    };
    aarch64-linux = {
      asset = "omp-linux-arm64";
      hash = "sha256-27JrRNpKesh84k/YPfRtpLc1pDqchzeCwv2psp+zMXI=";
    };
    x86_64-linux = {
      asset = "omp-linux-x64";
      hash = "sha256-fipc6Df5kkt/fz+9X3RXf9zPCPl+QodtRIFHLifCbXw=";
    };
  };
  source = sources.${stdenvNoCC.hostPlatform.system}
    or (throw "Unsupported system for omp: ${stdenvNoCC.hostPlatform.system}");
in
stdenvNoCC.mkDerivation {
  pname = "omp";
  inherit version;

  src = fetchurl {
    url = "https://github.com/can1357/oh-my-pi/releases/download/v${version}/${source.asset}";
    inherit (source) hash;
  };

  dontUnpack = true;

  installPhase = ''
    mkdir -p "$out/bin"
    cp "$src" "$out/bin/omp"
    chmod +x "$out/bin/omp"
  '';

  meta = {
    description = "AI coding agent for the terminal";
    homepage = "https://github.com/can1357/oh-my-pi";
    license = lib.licenses.mit;
    mainProgram = "omp";
    platforms = builtins.attrNames sources;
  };
}
