{ pkgs }:
with pkgs;
lib.optional stdenv.isDarwin flameshot
++ [
  just
  bun
  nodejs
  go
  gopls
  cargo
  rustc
  rust-analyzer
  rustfmt
  lua
  clippy
  neovim
  lazygit
  gh
  glab
  google-cloud-sdk
  tmux
  tree
  (pkgs.callPackage ../tools/cln/package.nix { })
  (pkgs.callPackage ../tools/dotfiles-local/package.nix { })
  (pkgs.callPackage ./omp.nix { })
  (writeShellScriptBin "ultimate" ''
    checkout="''${ULTIMATE_CHECKOUT:-$HOME/src/github.com/pedropb/ultimate}"
    exec nix develop "$checkout" --command node "$checkout/bin/ultimate.ts" "$@"
  '')
]
