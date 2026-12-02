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
            vendorHash = "sha256-0ev/E5RwB7WYy7dIBSwTWfLKK4lY4VB867+xnxz+VBg=";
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
          sampleInit = pkgs.writeText "slackbuf-sample.lua" ''
            vim.opt.runtimepath = {
              vim.env.VIMRUNTIME,
              "${pkgs.neovim-unwrapped}/lib/nvim",
              "${slackbuf}",
              "${goda}",
            }
            vim.opt.packpath = { vim.env.VIMRUNTIME }
            ${builtins.readFile ./examples/sample.lua}
          '';
          sample = pkgs.writeShellApplication {
            name = "slackbuf-sample";
            text = ''
              state_home="''${XDG_STATE_HOME:-}"
              if [[ "$state_home" != /* ]]; then
                state_home="$HOME/.local/state"
              fi
              export XDG_STATE_HOME="$state_home/slackbuf-sample"
              export NVIM_APPNAME=slackbuf-sample
              export SLACKBUF_AUTH_MODE="''${SLACKBUF_AUTH_MODE:-oauth}"
              exec ${pkgs.neovim-unwrapped}/bin/nvim -u ${sampleInit} "$@"
            '';
          };
        in
        {
          default = slackbuf;
          inherit slackbuf slackbuf-cli sample;
          checks = {
            pre-commit = hooks;
            go = slackbuf-cli;
            sample = pkgs.runCommand "slackbuf-sample-test" { } ''
              export HOME="$TMPDIR/home"
              export XDG_STATE_HOME="$HOME/test-state"
              export XDG_CONFIG_HOME="$HOME/config"
              mkdir -p "$XDG_CONFIG_HOME/slackbuf-sample"
              echo 'vim.g.loaded_user_sample_init = true' > "$XDG_CONFIG_HOME/slackbuf-sample/init.lua"
              unset SLACKBUF_AUTH_MODE
              export SLACKBUF_TEST_BINARY="${slackbuf-cli}/bin/slackbuf"
              ${sample}/bin/slackbuf-sample --headless -n -i NONE -l "${self}/tests/sample.lua"
              touch "$out"
            '';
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
                  for suite in browser_session catalog dm headless message_pages oauth picker poll thread_read_state windows; do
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
      apps = genAttrs systems (system: {
        sample = {
          type = "app";
          program = "${perSystem.${system}.sample}/bin/slackbuf-sample";
        };
      });
      checks = genAttrs systems (system: perSystem.${system}.checks);
      devShells = genAttrs systems (system: {
        default = perSystem.${system}.devShell;
      });
    };
}
