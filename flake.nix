{
  description = "fluxergo: Go library for Fluxer";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      system = "x86_64-linux";
      pkgs = nixpkgs.legacyPackages.${system};
    in {
      devShells.${system}.default = pkgs.mkShell {
        packages = with pkgs; [
          go
          gopls
          delve
          gotools
          golangci-lint
          zed-editor         # start with: zeditor .
          jq
          curl
          websocat   # try the WebSocket gateway by hand
          ffmpeg-headless # audio and video for the voice tests
          git
        ];
        shellHook = ''
          echo "fluxergo dev shell ready: $(go version)"
        '';
      };
    };
}
