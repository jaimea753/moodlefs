{
  description = "moodlefs: mount Moodle courses as a read-only filesystem";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" ];
      forAll = f: nixpkgs.lib.genAttrs systems (s: f nixpkgs.legacyPackages.${s});
    in
    {
      packages = forAll (pkgs: rec {
        moodlefs = pkgs.buildGoModule {
          pname = "moodlefs";
          version = "0.1.0";
          src = self;
          vendorHash = "sha256-9G416JnyZmlTG7jC5KBnzu2dKJcVKd9uYgF0Ib9Pj/w=";
          subPackages = [ "cmd/moodlefs" ];
          meta = {
            description = "Mount Moodle courses as a read-only FUSE filesystem";
            mainProgram = "moodlefs";
            platforms = pkgs.lib.platforms.linux;
          };
        };
        default = moodlefs;
      });

      apps = forAll (pkgs: rec {
        moodlefs = {
          type = "app";
          program = "${self.packages.${pkgs.system}.moodlefs}/bin/moodlefs";
        };
        default = moodlefs;
      });

      devShells = forAll (pkgs: {
        default = pkgs.mkShell {
          packages = with pkgs; [ go gopls fuse3 git ];
        };
      });
    };
}
