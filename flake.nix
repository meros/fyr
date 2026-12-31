{
  description = "Fyr: a calm control room for Claude coding agents";

  inputs.nixpkgs.url = "github:nixos/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" ];
      forAll = f: nixpkgs.lib.genAttrs systems (s: f nixpkgs.legacyPackages.${s});
      rev = self.shortRev or self.dirtyShortRev or "dirty";
    in
    {
      packages = forAll (pkgs: rec {
        # The web client (web/), built once and embedded into fyrd.
        # Fixed version ("0") keeps the npm-deps FOD name stable across commits so Nix caches it until npmDepsHash
        # changes; fileset excludes web/test so Go-only and test-only commits reuse the built dist from the store.
        fyr-web = pkgs.buildNpmPackage {
          pname = "fyr-web";
          version = "0";
          src = pkgs.lib.fileset.toSource {
            root = ./web;
            fileset = pkgs.lib.fileset.unions [
              ./web/package.json
              ./web/package-lock.json
              ./web/scripts
              ./web/src
              ./web/assets
              ./web/viewbridge
            ];
          };
          npmDepsHash = "sha256-5qiAnBcN/hWzDoef7IEP8WrWhWpGOVJBMsnXh4jkk7c=";
          npmFlags = [ "--legacy-peer-deps" ];
          installPhase = ''
            mkdir -p $out
            cp -r dist $out/dist
          '';
        };

        # fyrd (the daemon) and fyr (the launcher). The NixOS module runs the
        # launcher and passes this fyrd as the seed (decision 0007).
        fyr = pkgs.buildGoModule {
          pname = "fyr";
          version = "0-${rev}";
          src = ./.;
          vendorHash = "sha256-VCPENvAi0ZhDtfwEjqKUV0Tv3sqcnsw4loG8Sdrkf1I=";
          subPackages = [ "cmd/fyrd" "cmd/fyr" ];
          env.CGO_ENABLED = 0;
          ldflags = [ "-s" "-w" "-X main.buildID=nix-${rev}" ];
          preBuild = ''
            cp -r ${fyr-web}/dist/. web/dist/
          '';
          # Fixed FOD name keeps go-modules cached in the Nix store across commits (shared with fyr-desktop) until
          # vendorHash changes, and fetching modules does not need the web build.
          overrideModAttrs = _: { name = "fyr-go-modules"; preBuild = ""; };
          # The tests start child processes (a fake claude, fake daemons)
          # and pass in the sandbox; they also run in `make test`.
          doCheck = true;
          # Some tests make throwaway git repos (workspaces, the contract fixture).
          nativeCheckInputs = [ pkgs.git ];
          checkPhase = ''
            runHook preCheck
            export HOME=$TMPDIR GIT_AUTHOR_NAME=fyr GIT_AUTHOR_EMAIL=fyr@localhost GIT_COMMITTER_NAME=fyr GIT_COMMITTER_EMAIL=fyr@localhost
            go test ./internal/...
            runHook postCheck
          '';
          meta.mainProgram = "fyr";
        };

        # fyr-root (decision 0051, V0.root-helper): the root-owned helper.
        # Only the NixOS module installs it, from the store, owned by root;
        # Fyr's updater never touches it. Its tests run with fyr's.
        fyr-root = pkgs.buildGoModule {
          pname = "fyr-root";
          version = "0-${rev}";
          src = ./.;
          inherit (fyr) vendorHash;
          overrideModAttrs = _: { name = "fyr-go-modules"; };
          subPackages = [ "cmd/fyr-root" ];
          env.CGO_ENABLED = 0;
          ldflags = [ "-s" "-w" "-X main.version=nix-${rev}" ];
          doCheck = false;
          meta.mainProgram = "fyr-root";
          meta.platforms = pkgs.lib.platforms.linux;
        };

        # Build-only variant of fyr for the gates on a host (scripts/ci-local.sh, scripts/merge-queue.sh),
        # where `make test-ci` already ran `go test ./...` right before `nix build`. It still verifies
        # the Nix sandbox build, fyr-web (npmDepsHash), and goModules (vendorHash). `fyr` keeps
        # `doCheck = true` for pr.yml, test.yml and NixOS builds.
        fyr-nocheck = fyr.overrideAttrs (_: { doCheck = false; });

        # The Linux app (decision 0038): Fyr's window, tray item and
        # notifications. cgo with GTK and Ayatana AppIndicator for the tray;
        # the window is the bundled Chromium (V0.desktop-chromium). It talks
        # to the fyrd the module (services.fyr.desktop) or
        # scripts/install-linux.sh runs, through the owner socket.
        fyr-desktop = pkgs.buildGoModule {
          pname = "fyr-desktop";
          version = "0";
          src = pkgs.lib.fileset.toSource {
            root = ./.;
            fileset = pkgs.lib.fileset.unions [
              ./go.mod
              ./go.sum
              ./cmd/fyr-desktop
              ./internal/desktop
              ./internal/cdp
              ./internal/core
              ./internal/fsutil
              ./internal/kvstore
              ./internal/logind # the lock (V0.linux-offers)
              ./internal/session
              ./internal/toolname # core's texts name tools by constant (V0.typed-tools)
              ./internal/webauthn # the session store checks passkeys (V0.passkey-unlock)
              ./design/logo/lighthouse-512.png
            ];
          };
          inherit (fyr) vendorHash;
          # Share the exact same go-modules FOD with fyr (fixed name + full source for vendorHash stability).
          overrideModAttrs = _: { name = "fyr-go-modules"; src = ./.; };
          subPackages = [ "cmd/fyr-desktop" ];
          env.CGO_ENABLED = 1;
          ldflags = [ "-s" "-w" "-X main.chromium=${pkgs.chromium}/bin/chromium" ];
          nativeBuildInputs = with pkgs; [ pkg-config wrapGAppsHook3 imagemagick desktop-file-utils ];
          buildInputs = with pkgs; [ gtk3 gtk-layer-shell libayatana-appindicator ];
          # Its logic is tested with the rest (internal/desktop, go test ./internal/...).
          doCheck = false;
          postInstall = ''
            install -Dm644 -t $out/share/applications cmd/fyr-desktop/*.desktop
            icons=$out/share/icons/hicolor
            install -Dm644 design/logo/lighthouse-512.png $icons/512x512/apps/io.github.meros.Fyr.png
            for s in 16 22 24 32 48 64 128 256; do
              mkdir -p $icons/''${s}x$s/apps
              magick design/logo/lighthouse-512.png -filter Lanczos -resize ''${s}x$s -strip \
                -define png:exclude-chunks=date,time PNG32:$icons/''${s}x$s/apps/io.github.meros.Fyr.png
            done
            # Some task switchers read no entry and look for an icon named after
            # the app id.
            id=$(basename $out/share/applications/*.desktop .desktop)
            for d in $icons/*/apps; do ln -s io.github.meros.Fyr.png "$d/$id.png"; done
          '';
          # V0.desktop-app-id: the installed entry is named after the window's
          # app id (internal/desktop AppID, which its test ties to the window),
          # and its icon is there in every size.
          doInstallCheck = true;
          installCheckPhase = ''
            runHook preInstallCheck
            entry=$(echo $out/share/applications/*.desktop)
            desktop-file-validate "$entry"
            grep -qx "StartupWMClass=$(basename "$entry" .desktop)" "$entry"
            icon=$(sed -n 's/^Icon=//p' "$entry")
            for s in 16 22 24 32 48 64 128 256 512; do
              for i in "$icon" "$(basename "$entry" .desktop)"; do
                test "$(magick identify -format %wx%h "$out/share/icons/hicolor/''${s}x$s/apps/$i.png")" = "''${s}x$s"
              done
            done
            runHook postInstallCheck
          '';
          meta.mainProgram = "fyr-desktop";
          meta.platforms = pkgs.lib.platforms.linux;
        };

        default = fyr;
      });

      devShells = forAll (pkgs: {
        default = pkgs.mkShell {
          # nodejs is nixpkgs' current LTS (the Makefile refuses any other).
          # dbus: internal/logind's tests run a private dbus-daemon.
          packages = with pkgs; [ go nodejs gnumake git gh sqlite ] ++ lib.optional stdenv.hostPlatform.isLinux dbus;
          CGO_ENABLED = "0";
        };
        # `nix develop .#desktop`: build and run cmd/fyr-desktop with
        # CGO_ENABLED=1 go build ./cmd/fyr-desktop.
        desktop = pkgs.mkShell {
          packages = with pkgs; [ go gnumake git pkg-config gtk3 gtk-layer-shell libayatana-appindicator chromium ];
          CGO_ENABLED = "1";
        };
      });

      # Evaluates the module in a minimal system and checks the units it
      # writes (run with `nix flake check`).
      checks.x86_64-linux.module =
        let
          mkSys = fyr: nixpkgs.lib.nixosSystem {
            system = "x86_64-linux";
            modules = [
              self.nixosModules.fyr
              {
                boot.isContainer = true;
                system.stateVersion = "25.11";
                users.users.u = { isNormalUser = true; home = "/home/u"; group = "users"; };
                services.tailscale.enable = true;
                services.fyr = { enable = true; user = "u"; } // fyr;
              }
            ];
          };
          sys = mkSys {
            tailnet.enable = true; scanRoots = [ "~/git" ];
            desktop.enable = true;
          };
          # V0.profiles-gone: the old agent settings still evaluate, are not
          # written, and warn once.
          legacy = mkSys {
            profiles = [ { id = "claudeAlt"; name = "Claude"; binary = "claude"; } ];
            quota.claudeDeepseek = { kind = "deepseek"; keyFile = "/run/secrets/deepseek"; };
          };
          legacyConf = builtins.fromJSON (builtins.unsafeDiscardStringContext legacy.config.environment.etc."fyr/config.json".text);
          # V0.observe-gone: an older host config (a tailnet host port and a
          # static host) still evaluates; both are ignored with a warning.
          server = mkSys {
            tailnet.enable = true; hostPort = 7778;
            hosts = [ { name = "host-a"; url = "http://host-a:7778"; } ];
          };
          unit = mkSys { cgroups.agentsUnit = false; };
          # V0.root-helper: the root helper, with one key in the configuration.
          rooted = mkSys { rootHelper.enable = true; rootHelper.keys = [ { id = "AAAA"; name = "phone"; publicKey = "pQ"; rpId = "host-a.example.ts.net"; origins = [ "https://host-a.example.ts.net" ]; } ]; };
          rootSock = rooted.config.systemd.sockets.fyr-root.socketConfig;
          rootSvc = rooted.config.systemd.services."fyr-root@".serviceConfig;
          # V0.agents-budget-share: a host that sets a CPU cap gets it on both layouts.
          capped = mkSys { cgroups.agentsCpuCores = 4; };
          cappedConf = builtins.fromJSON (builtins.unsafeDiscardStringContext capped.config.environment.etc."fyr/config.json".text);
          # V0.nixos-update-channel: the update options, as written and as refused.
          confText = s: s.config.environment.etc."fyr/config.json".text;
          updateConf = o: let c = builtins.fromJSON (builtins.unsafeDiscardStringContext (confText (mkSys o))); in
            nixpkgs.lib.filterAttrs (n: _: builtins.elem n [ "updateChannel" "updateRepo" "updateKey" ]) c;
          refused = o: !(builtins.tryEval (builtins.deepSeq (updateConf o) true)).success;
          forkKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=";
          stable = mkSys { updateChannel = "stable"; };
          unitFyr = unit.config.systemd.services.fyr.serviceConfig;
          unitConf = builtins.fromJSON (builtins.unsafeDiscardStringContext unit.config.environment.etc."fyr/config.json".text);
          slice = sys.config.systemd.slices.fyr-agents.sliceConfig;
          sconf = builtins.fromJSON (builtins.unsafeDiscardStringContext server.config.environment.etc."fyr/config.json".text);
          fyr = sys.config.systemd.services.fyr.serviceConfig;
          tn = sys.config.systemd.services.fyr-tailnet.serviceConfig;
          conf = builtins.fromJSON (builtins.unsafeDiscardStringContext sys.config.environment.etc."fyr/config.json".text);
          psiChown = builtins.readFile (nixpkgs.lib.removePrefix "+" fyr.ExecStartPre);
        in
        assert nixpkgs.lib.hasInfix "-seed " fyr.ExecStart;
        assert nixpkgs.lib.hasInfix "-- -config /etc/fyr/config.json" fyr.ExecStart;
        assert sys.config.systemd.services.fyr.restartIfChanged == false;
        # V0.180: a changed config reloads (SIGHUP to the launcher, the agents stay).
        assert sys.config.systemd.services.fyr.reloadTriggers == [ sys.config.environment.etc."fyr/config.json".text ];
        assert nixpkgs.lib.hasSuffix "/bin/kill -HUP $MAINPID" fyr.ExecReload;
        assert conf.scanRoots == [ "~/git" ];
        assert !(legacyConf ? quota) && !(legacyConf ? profiles) && !(conf ? quota) && !(conf ? profiles);
        assert builtins.length (builtins.filter (w: nixpkgs.lib.hasInfix "V0.profiles-gone" w) legacy.config.warnings) == 1;
        assert builtins.length (builtins.filter (w: nixpkgs.lib.hasInfix "V0.profiles-gone" w) sys.config.warnings) == 0;
        assert nixpkgs.lib.hasInfix "--https=7443 unix:/home/" (builtins.head tn.ExecStart) && nixpkgs.lib.hasSuffix "/.local/share/fyr/serve.sock" (builtins.head tn.ExecStart);
        # A switch that restarts tailscaled must not leave Serve unpublished.
        assert tn.Restart == "on-failure";
        # V0.51: the default role (both) writes no role, hosts or hostListen.
        assert !(conf ? role) && !(conf ? hosts) && !(conf ? hostListen);
        assert !(sconf ? hostListen) && !(sconf ? hosts) && !(sconf ? role);
        assert builtins.length (builtins.filter (w: nixpkgs.lib.hasInfix "V0.observe-gone" w) server.config.warnings) == 2;
        assert !(builtins.elem 7778 server.config.networking.firewall.interfaces.tailscale0.allowedTCPPorts or [ ]);
        assert !(builtins.elem "tailscaled.service" server.config.systemd.services.fyr.after);
        assert !(builtins.elem "tailscaled.service" sys.config.systemd.services.fyr.after);
        # V0.agents-unit: fyrd's unit is not delegated and oomd omits it; the
        # budget and the oomd rule sit on fyr-agents.slice; polkit lets the
        # user start Fyr's scopes only.
        assert !(fyr ? Delegate) && fyr.MemoryLow == "1G" && fyr.ManagedOOMPreference == "omit" && fyr.OOMScoreAdjust < 0;
        assert !(fyr ? MemoryMax) && !(fyr ? MemoryHigh);
        # V0.agents-budget-share (#198): the defaults are shares of the machine, and no CPU cap.
        assert !(slice ? CPUQuota) && slice.MemoryHigh == "40%" && slice.MemoryMax == "46%" && slice.MemorySwapMax == "30%";
        assert capped.config.systemd.slices.fyr-agents.sliceConfig.CPUQuota == "400%" && cappedConf.cgroups.agentsCpuMax == "400000 100000";
        assert slice.ManagedOOMMemoryPressure == "kill" && slice.ManagedOOMMemoryPressureLimit == "80%";
        assert nixpkgs.lib.hasInfix "fyr-(agent|deploy)-" sys.config.security.polkit.extraConfig;
        assert nixpkgs.lib.hasInfix ''subject.user == "u"'' sys.config.security.polkit.extraConfig;
        assert conf.cgroups.agentsSlice == "fyr-agents.slice" && nixpkgs.lib.hasSuffix "/bin/systemd-run" conf.cgroups.systemdRun;
        assert removeAttrs conf.cgroups [ "agentsSlice" "systemdRun" "systemctl" ] == { enable = true; serverMemoryLow = "1G";
          agentsMemoryHigh = "40%"; agentsMemoryMax = "46%"; agentsMemorySwapMax = "30%"; };
        # V0.psi-trigger-slice: before fyrd starts, root hands the slice's
        # memory.pressure to the user (fyrd's PSI trigger, V0.guard-wake); the
        # slice is started first so its cgroup exists.
        assert nixpkgs.lib.hasPrefix "+/nix/store/" fyr.ExecStartPre;
        assert nixpkgs.lib.hasInfix "show -P ControlGroup fyr-agents.slice" psiChown && nixpkgs.lib.hasInfix "/bin/chown u " psiChown;
        assert nixpkgs.lib.hasInfix "/memory.pressure" psiChown;
        assert builtins.elem "fyr-agents.slice" sys.config.systemd.services.fyr.wants && builtins.elem "fyr-agents.slice" sys.config.systemd.services.fyr.after;
        assert !(unitFyr ? ExecStartPre) && !(builtins.elem "fyr-agents.slice" unit.config.systemd.services.fyr.after);
        # V0.80 with agentsUnit off: the unit delegates cpu and memory; the budget is fyrd's to write on agents/.
        assert unitFyr.Delegate == "cpu memory" && unitFyr.MemoryLow == "1G" && !(unitFyr ? ManagedOOMPreference);
        assert !(unitConf.cgroups ? agentsSlice) && !(unit.config.systemd.slices ? fyr-agents);
        # Decision 0038: the app, its autostart in the tray, and polkit for Pause and Resume only.
        assert builtins.any (p: (p.pname or "") == "fyr-desktop") sys.config.environment.systemPackages;
        assert nixpkgs.lib.hasInfix "fyr-desktop -background" sys.config.environment.etc."xdg/autostart/io.github.meros.Fyr.desktop".text;
        assert nixpkgs.lib.hasInfix ''unit == "fyr.service" && (verb == "start" || verb == "stop" || verb == "restart")'' sys.config.security.polkit.extraConfig;
        assert !(nixpkgs.lib.hasInfix "fyr.service" unit.config.security.polkit.extraConfig);
        assert !(unit.config.environment.etc ? "xdg/autostart/io.github.meros.Fyr.desktop");
        # V0.root-helper: off by default; on, a socket only the user reaches,
        # one root process per connection, output to the journal, root's state.
        assert !(sys.config.systemd.sockets ? fyr-root) && !(sys.config.environment.etc ? "fyr-root/keys.json");
        assert rootSock.Accept && rootSock.SocketUser == "u" && rootSock.SocketMode == "0600" && rootSock.ListenStream == "/run/fyr-root.sock";
        assert rootSvc.StandardInput == "socket" && rootSvc.StandardOutput == "journal" && rootSvc.StateDirectoryMode == "0700";
        assert nixpkgs.lib.hasInfix "/bin/fyr-root serve --owner u --path " rootSvc.ExecStart && nixpkgs.lib.hasPrefix "/nix/store/" rootSvc.ExecStart;
        assert (builtins.fromJSON rooted.config.environment.etc."fyr-root/keys.json".text).keys == [ { id = "AAAA"; name = "phone"; publicKey = "pQ"; rpId = "host-a.example.ts.net"; origins = [ "https://host-a.example.ts.net" ]; synced = false; } ];
        assert builtins.any (p: (p.pname or "") == "fyr-root") rooted.config.environment.systemPackages;
        # V0.root-any-host: the prompt that adds a key says what it does, and always asks.
        assert builtins.any (p: (p.name or "") == "fyr-root-polkit-action" && nixpkgs.lib.hasInfix "auth_admin</allow_active>" p.text) rooted.config.environment.systemPackages;
        # V0.nixos-update-channel: unset writes no key; each value fyrd takes is
        # written as it is; any other fails the evaluation; a change reloads.
        assert updateConf { } == { };
        assert builtins.all (c: updateConf { updateChannel = c; } == { updateChannel = c; }) [ "main" "stable" "v1.2.3" "v1.3.0-rc.1" ];
        assert builtins.all (c: refused { updateChannel = c; }) [ "" "nightly" "1.2.3" "v1.2" "v01.2.3" "v1.2.3-" "stable " ];
        assert updateConf { updateRepo = "acme/fyr"; updateKey = forkKey; } == { updateRepo = "acme/fyr"; updateKey = forkKey; };
        assert builtins.all (r: refused { updateRepo = r; }) [ "" "fyr" "https://github.com/acme/fyr" "acme/fyr/x" ];
        assert builtins.all (k: refused { updateKey = k; }) [ "" "not-a-key" (forkKey + forkKey) ];
        assert stable.config.systemd.services.fyr.reloadTriggers == [ (confText stable) ] && confText stable != confText (mkSys { });
        nixpkgs.legacyPackages.x86_64-linux.runCommand "fyr-module-check" { } "touch $out";

      nixosModules.fyr = import ./nix/module.nix self;
      nixosModules.default = self.nixosModules.fyr;
    };
}
