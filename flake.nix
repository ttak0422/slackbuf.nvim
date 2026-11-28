{
  description = "slackbuf.nvim: Slack DMs, channels, and threads in Neovim";

  inputs = {
    nixpkgs.url = "github:nixos/nixpkgs/nixos-unstable";
    git-hooks = {
      url = "github:cachix/git-hooks.nix";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };

  outputs =
    {
      self,
      nixpkgs,
      git-hooks,
    }:
    let
      inherit (nixpkgs.lib) genAttrs;
      systems = [
        "aarch64-darwin"
        "aarch64-linux"
        "x86_64-linux"
      ];
      # Match the version in go.mod. The editor runtime and Go API use this same source.
      godaSrc = builtins.fetchTarball {
        url = "https://api.github.com/repos/Shougo/goda.vim/tarball/dbaf180e128608146ab0e4176860b5f7ed15a90e";
        sha256 = "sha256-O/DGGOWdCVQSFoZ2KH0WYALdYpQ3AUvuwv+UoRkx4Zw=";
      };
      perSystem = genAttrs systems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          inherit (pkgs.lib) fileset;
          hooks = git-hooks.lib.${system}.run {
            src = self;
            package = pkgs.prek;
            hooks = {
              nixfmt.enable = true;
              stylua.enable = true;
              luacheck.enable = true;
              gofmt.enable = true;
            };
          };
          goda = pkgs.vimUtils.buildVimPlugin {
            pname = "goda.vim";
            version = "0.12.0";
            src = godaSrc;
          };
          slackbuf-cli = pkgs.buildGoModule {
            pname = "slackbuf";
            version = "0.1.0";
            src = fileset.toSource {
              root = ./.;
              fileset = fileset.unions [
                ./go.mod
                ./go.sum
                ./cmd
                ./core
              ];
            };
            postPatch = ''
              printf '\nreplace github.com/Shougo/goda.vim => %s\n' "${godaSrc}" >> go.mod
            '';
            # goda.vim is the only Go dependency and is pinned above.
            vendorHash = null;
            proxyVendor = true;
            subPackages = [ "cmd/slackbuf" ];
            checkPhase = ''
              runHook preCheck
              go test ./...
              go vet ./...
              runHook postCheck
            '';
            env.CGO_ENABLED = "0";
            meta.mainProgram = "slackbuf";
          };
          slackbuf = pkgs.vimUtils.buildVimPlugin {
            pname = "slackbuf.nvim";
            version = "0.1.0";
            src = fileset.toSource {
              root = ./.;
              fileset = fileset.unions [
                ./autoload
                ./lua
                ./plugin
              ];
            };
            dependencies = [ goda ];
            postPatch = ''
              substituteInPlace autoload/slackbuf.vim \
                --replace-fail "let s:bundled_binary = 'slackbuf'" \
                  "let s:bundled_binary = '${slackbuf-cli}/bin/slackbuf'"
            '';
          };
        in
        {
          default = slackbuf;
          inherit slackbuf slackbuf-cli;
          checks = {
            pre-commit = hooks;
            go = slackbuf-cli;
            neovim =
              pkgs.runCommand "slackbuf-neovim-tests"
                {
                  nativeBuildInputs = [
                    pkgs.neovim
                    slackbuf-cli
                  ];
                  GODA_RTP = "${goda}";
                  TELESCOPE_RTP = "${pkgs.vimPlugins.telescope-nvim}:${pkgs.vimPlugins.plenary-nvim}";
                }
                ''
                  export HOME="$TMPDIR/home"
                  mkdir -p "$HOME"
                  cd ${self}
                  for suite in catalog headless picker poll; do
                    nvim --headless -u NONE -n -i NONE -l "tests/$suite.lua"
                  done
                  touch "$out"
                '';
          };
          devShell = pkgs.mkShell {
            inherit (hooks) shellHook;
            packages = hooks.enabledPackages ++ [
              pkgs.go
              pkgs.neovim
            ];
          };
        }
      );
    in
    {
      packages = genAttrs systems (
        system:
        removeAttrs perSystem.${system} [
          "checks"
          "devShell"
        ]
      );
      checks = genAttrs systems (system: perSystem.${system}.checks);
      devShells = genAttrs systems (system: {
        default = perSystem.${system}.devShell;
      });
    };
}
