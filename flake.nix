{
  description = "Lorekit non-GUI mail tools in Go";

  inputs.nixpkgs.url = "github:nixos/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAllSystems =
        fn:
        nixpkgs.lib.genAttrs systems (
          system:
          fn {
            pkgs = import nixpkgs { inherit system; };
          }
        );
    in
    {
      packages = forAllSystems (
        { pkgs }:
        {
          default = pkgs.buildGoModule {
            pname = "lorekit";
            version = "0.1.0";
            src = ./.;
            vendorHash = "sha256-qWDAqPWVwES2plgbHfxhQ7JbUIUE1ENRfvxPhU0+nvE=";
            subPackages = [
              "cmds/lorekit"
              "cmds/lorekit-mail"
              "cmds/neolore"
            ];
            env.CGO_ENABLED = "0";
            meta.mainProgram = "lorekit";
          };
        }
      );

      devShells = forAllSystems (
        { pkgs }:
        {
          default = pkgs.mkShell {
            packages = with pkgs; [
              go
              gopls
              gotools
            ];
            shellHook = "echo \"Go: $(go version)\"";
          };
        }
      );

      checks = forAllSystems (
        { pkgs }:
        {
          default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
        }
      );

      formatter = forAllSystems ({ pkgs }: pkgs.nixfmt);
    };
}
