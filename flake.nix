{
  description = "ggpdf: PDF documents for ggui, read with PDFium or Folio, without cgo";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs =
    { self, nixpkgs }:
    let
      inherit (nixpkgs) lib;

      forAllSystems =
        f:
        lib.genAttrs [
          "x86_64-linux"
          "aarch64-linux"
          "aarch64-darwin"
        ] (system: f nixpkgs.legacyPackages.${system});

      # What a ggui window opens at run time through purego, by name. Nix
      # has no global library path for those names to resolve in, so the
      # Linux ones are listed here, as ggui's flake lists them.
      runtimeLibraries =
        pkgs:
        lib.optionals pkgs.stdenv.hostPlatform.isLinux (
          with pkgs;
          [
            libGL
            vulkan-loader
            wayland
            libxkbcommon
            libx11
            libxcursor
            libxext
            libxi
            libxinerama
            libxrandr
            libxrender
          ]
        );

      # A native PDFium library, for pdfium.Options.Library.
      pdfiumLibrary =
        pkgs: "${pkgs.pdfium}/lib/libpdfium${pkgs.stdenv.hostPlatform.extensions.sharedLibrary}";

      # The module, built and tested whole.
      ggpdf =
        pkgs:
        # The Go that go.mod names.
        pkgs.buildGo127Module {
          pname = "ggpdf";
          version = "0-unstable-${
            lib.concatStringsSep "-" [
              (lib.substring 0 4 self.lastModifiedDate)
              (lib.substring 4 2 self.lastModifiedDate)
              (lib.substring 6 2 self.lastModifiedDate)
            ]
          }";

          src = lib.fileset.toSource {
            root = ./.;
            fileset = lib.fileset.unions [
              ./go.mod
              ./go.sum
              (lib.fileset.fileFilter (file: file.hasExt "go") ./.)
              ./internal/testdata
            ];
          };

          vendorHash = "sha256-Ya+yPRMzIzkGJNgz7r+kHvgR/Eqv9kLqFd3NEBEMMCc=";

          # Every package, with the viewer example, which buildGoModule leaves
          # out of its own list.
          subPackages = [
            "."
            "folio"
            "internal/conformance"
            "pdfium"
            "pdfium/internal/native"
            "pdfview"
            "examples/viewer"
          ];

          env.CGO_ENABLED = 0;

          nativeBuildInputs = lib.optionals pkgs.stdenv.hostPlatform.isLinux [ pkgs.makeWrapper ];

          # The library itself has no program: what it installs is the
          # viewer example, which a window needs the libraries above for.
          postInstall = lib.optionalString pkgs.stdenv.hostPlatform.isLinux ''
            wrapProgram $out/bin/viewer \
              --prefix LD_LIBRARY_PATH : ${lib.makeLibraryPath (runtimeLibraries pkgs)}
          '';

          meta = {
            description = "Read PDF documents in ggui apps";
            homepage = "https://github.com/abiriadev/ggpdf";
            license = lib.licenses.mit;
            mainProgram = "viewer";
            platforms = lib.platforms.linux ++ lib.platforms.darwin;
          };
        };
    in
    {
      packages = forAllSystems (pkgs: {
        default = ggpdf pkgs;
      });

      # `nix flake check` builds the module and runs its tests, on
      # WebAssembly PDFium and again on a native PDFium library.
      checks = forAllSystems (pkgs: {
        default = ggpdf pkgs;
        native = (ggpdf pkgs).overrideAttrs {
          GGPDF_PDFIUM_LIBRARY = pdfiumLibrary pkgs;
        };
      });

      devShells = forAllSystems (
        pkgs:
        let
          shell =
            env:
            pkgs.mkShell (
              {
                packages = with pkgs; [
                  # The version go.mod names.
                  go_1_27
                  gopls
                  # staticcheck.
                  go-tools
                ];

                # What the viewer example draws with: the binaries go
                # builds have no run path, so the shell lends them the
                # libraries.
                LD_LIBRARY_PATH = lib.makeLibraryPath (runtimeLibraries pkgs);
              }
              // env
            );
        in
        {
          default = shell { };
          # `nix develop .#native`: the tests run on a native PDFium library.
          native = shell { GGPDF_PDFIUM_LIBRARY = pdfiumLibrary pkgs; };
        }
      );

      formatter = forAllSystems (pkgs: pkgs.nixfmt);
    };
}
