{
  description = "pedropb's cross-platform dotfiles";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.05";
    home-manager = {
      url = "github:nix-community/home-manager/release-26.05";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    # x86_64-darwin is deprecated upstream; pin it separately so it doesn't
    # hold back nixpkgs/home-manager for every other system.
    nixpkgsIntelDarwin.url = "github:NixOS/nixpkgs/nixpkgs-26.05-darwin";
    home-managerIntelDarwin = {
      url = "github:nix-community/home-manager/release-26.05";
      inputs.nixpkgs.follows = "nixpkgsIntelDarwin";
    };

    # Machine-specific and private configuration, as data. The tracked stub
    # keeps a fresh clone evaluable (and `nix flake check` meaningful); real
    # machines point this at ~/.config/dotfiles with --override-input, which
    # `just switch` does for you. See home/local-config.md.
    local = {
      url = "path:./home/local-stub";
      flake = false;
    };
  };

  outputs = { nixpkgs, home-manager, nixpkgsIntelDarwin, home-managerIntelDarwin, local, ... }:
    let
      inherit (nixpkgs) lib;

      systems = [ "x86_64-darwin" "aarch64-darwin" "x86_64-linux" "aarch64-linux" ];

      isIntelDarwin = system: system == "x86_64-darwin";
      homeManagerFor = system: if isIntelDarwin system then home-managerIntelDarwin else home-manager;

      pkgsFor = system:
        if isIntelDarwin system
        then import nixpkgsIntelDarwin { inherit system; config.allowDeprecatedx86_64Darwin = true; }
        else nixpkgs.legacyPackages.${system};

      forAllSystems = f: lib.genAttrs systems (system: f (pkgsFor system));

      localConfig = builtins.fromTOML (builtins.readFile "${local}/local.toml");
    in
    {
      # The profile's system, user, and home directory come from local.toml,
      # so nothing here reads the ambient environment: evaluation is pure.
      homeConfigurations.default = (homeManagerFor localConfig.machine.system).lib.homeManagerConfiguration {
        pkgs = pkgsFor localConfig.machine.system;
        extraSpecialArgs = {
          inherit localConfig;
          ultimateGatewayConfig =
            if builtins.pathExists "${local}/ultimate-gateway.json"
            then "${local}/ultimate-gateway.json" else null;
        };
        modules = [ ./home/default.nix ];
      };

      # The dependency inventory this repo declares, evaluated against the same
      # pkgs the profile is built from. `packages` can only hold derivations, so
      # it lives here; bin/profile-size.sh reads it to attribute profile size.
      legacyPackages = forAllSystems (pkgs: {
        repoPackages = import ./home/packages.nix { inherit pkgs; };
      });

      packages = forAllSystems (pkgs: {
        inherit (pkgs) home-manager;
        dotfiles-local = pkgs.callPackage ./tools/dotfiles-local/package.nix { };
        cln = pkgs.callPackage ./tools/cln/package.nix { };
      });
    };
}
