self:
{ config, lib, pkgs, ... }:

# Fyr as a NixOS service (SPEC 12.6, decision 0007).
#
# NixOS owns the frame: the unit, its user, PATH, environment, limits and
# the launcher. The launcher owns the fyrd builds: it runs
# ~/.local/share/fyr/current/fyrd (a self-deploy, V0.13) when there is one,
# else this package's fyrd, the seed. Iterating on Fyr never needs a rebuild;
# a rebuild changes the frame or blesses a new seed.
let
  cfg = config.services.fyr;
  home = config.users.users.${cfg.user}.home;
  configJSON = builtins.toJSON ({
    listen = "127.0.0.1:${toString cfg.port}";
    permissionMode = cfg.permissionMode;
    idleStopMinutes = cfg.idleStopMinutes;
    slots = cfg.slots;
    scanRoots = cfg.scanRoots;
  } // lib.optionalAttrs cfg.cgroups.enable {
    # V0.80: fyrd splits the unit's cgroup and writes this budget itself.
    # V0.agents-unit: with agentsUnit the budget sits on fyr-agents.slice
    # instead and each thread starts in a scope there; the values stay for a
    # host where the scopes do not work and fyrd falls back to the split.
    cgroups = {
      enable = true;
      inherit (cfg.cgroups) serverMemoryLow agentsMemoryHigh agentsMemoryMax agentsMemorySwapMax;
    } // lib.optionalAttrs (cfg.cgroups.agentsCpuCores != null) {
      agentsCpuMax = "${toString (cfg.cgroups.agentsCpuCores * 100000)} 100000";
    } // lib.optionalAttrs cfg.cgroups.agentsUnit {
      agentsSlice = agentsSlice;
      systemdRun = "${config.systemd.package}/bin/systemd-run";
      systemctl = "${config.systemd.package}/bin/systemctl";
    };
  } // lib.optionalAttrs (cfg.role != "both") { role = cfg.role; }
    // lib.optionalAttrs (cfg.peerPort != null) { peerListen = "0.0.0.0:${toString cfg.peerPort}"; }
    // lib.optionalAttrs (cfg.ownerLogin != null) { ownerLogin = cfg.ownerLogin; }
    // lib.optionalAttrs (cfg.forwardPorts != [ 7450 7451 7452 7453 ]) { forwardPorts = cfg.forwardPorts; }
    # V0.nixos-update-channel: an unset option writes no key, so fyrd's own default holds.
    // lib.optionalAttrs (cfg.updateChannel != null) { updateChannel = cfg.updateChannel; }
    // lib.optionalAttrs (cfg.updateRepo != null) { updateRepo = cfg.updateRepo; }
    // lib.optionalAttrs (cfg.updateKey != null) { updateKey = cfg.updateKey; });
  # V0.nixos-update-channel: what fyrd takes (deploy.ParseChannel,
  # release.ParseKey), so a bad value fails the build of the system and is not
  # a line in fyrd's log. cmd/fyrd TestNixModuleUpdatePatterns reads these
  # lines and holds them to the Go code. fyrd checks no repo name; the pattern
  # is GitHub's owner/name, so a URL is refused.
  updateChannelPattern = "main|stable|v(0|[1-9][0-9]{0,8})[.](0|[1-9][0-9]{0,8})[.](0|[1-9][0-9]{0,8})(-[0-9A-Za-z-]+([.][0-9A-Za-z-]+)*)?";
  updateRepoPattern = "[A-Za-z0-9_-]+/[A-Za-z0-9._-]+";
  updateKeyPattern = "[A-Za-z0-9+/]{43}=";
  matching = pattern: description: lib.types.nullOr (lib.types.strMatching pattern // { inherit description; });
  # V0.agents-unit (decision 0036 (B), #221): the agents' slice. Its parent
  # is fyr.slice (systemd's dash rule), so it is outside system.slice.
  agentsSlice = "fyr-agents.slice";
  agentsUnit = cfg.cgroups.enable && cfg.cgroups.agentsUnit;
  # V0.psi-trigger-slice: fyrd (the service user) writes its PSI trigger
  # (V0.guard-wake) to the slice's memory.pressure, which systemd makes
  # root:root 0644. This hands that one file to the user, as root, before
  # fyrd starts. The path is the one systemd reports for the slice. Writing
  # a trigger is the only thing the file takes, and the kernel lets an
  # unprivileged writer set only a window that is a multiple of 2 s; the
  # slice's limits (memory.high, cpu.max, ...) stay root's. A failure is
  # logged and does not stop the unit: fyrd then keeps the 10 s tick.
  agentsPressureChown = pkgs.writeShellScript "fyr-agents-pressure-chown" ''
    cg=$(${config.systemd.package}/bin/systemctl show -P ControlGroup ${agentsSlice})
    f=/sys/fs/cgroup$cg/memory.pressure
    if [ -z "$cg" ] || ! ${pkgs.coreutils}/bin/chown ${lib.escapeShellArg cfg.user} "$f"; then
      echo "fyr: could not give ${cfg.user} the PSI trigger on ${agentsSlice} ($f); the guard reads every 10 s" >&2
    fi
  '';
  # V0.root-any-host: what the password prompt says when it adds a key to
  # fyr-root. It names the key's fingerprint (the command line ends with it)
  # and always asks: no kept authorization. scripts/install-linux.sh writes
  # the same file.
  rootPolicy = pkgs.writeTextFile {
    name = "fyr-root-polkit-action";
    destination = "/share/polkit-1/actions/io.github.meros.fyr.root.policy";
    text = ''
        <?xml version="1.0" encoding="UTF-8"?>
        <!DOCTYPE policyconfig PUBLIC "-//freedesktop//DTD PolicyKit Policy Configuration 1.0//EN" "http://www.freedesktop.org/standards/PolicyKit/1/policyconfig.dtd">
        <policyconfig>
          <action id="io.github.meros.fyr.root-key">
            <description>Let another device approve root commands on this computer through Fyr</description>
            <message>Fyr: let another device approve root commands on this computer? Go on only if that device shows the same key as the end of this line: $(command_line)</message>
            <defaults>
              <allow_any>auth_admin</allow_any>
              <allow_inactive>auth_admin</allow_inactive>
              <allow_active>auth_admin</allow_active>
            </defaults>
            <annotate key="org.freedesktop.policykit.exec.path">/run/current-system/sw/bin/fyr-root</annotate>
          </action>
        </policyconfig>
    '';
  };
in
{
  options.services.fyr = {
    enable = lib.mkEnableOption "the Fyr host daemon";
    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.fyr;
      description = "Provides the launcher and the seed fyrd.";
    };
    user = lib.mkOption {
      type = lib.types.str;
      description = "The user Fyr and its agents run as (they use this user's logins and repositories).";
    };
    port = lib.mkOption {
      type = lib.types.port;
      default = 7777;
      description = "Loopback port (v0 serves loopback only, decision 0002).";
    };
    ownerLogin = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      example = "you@example.com";
      description = ''
        The Tailscale login allowed to sign in over the tailnet (V0.14,
        V0.owner-without-tailnet). Required for Tailscale Serve browser sign-in
        and automatic tailnet pairing unless set once in the roster
        (`fyr auth owner <login>`) or learned from a paired install; fyrd never
        falls back to tailscaled's own user automatically. Not needed when
        running without Tailscale.
      '';
    };
    permissionMode = lib.mkOption {
      type = lib.types.str;
      default = "auto";
      description = "claude --permission-mode for every profile that does not set its own.";
    };
    idleStopMinutes = lib.mkOption {
      type = lib.types.int;
      default = 10;
      description = "Stop an agent process after this long without a run (SPEC V0.7).";
    };
    slots = lib.mkOption {
      type = lib.types.ints.unsigned;
      default = 2;
      description = "How many heavy jobs (test suites, builds, e2e runs) the agents run at once across all threads; the rest wait in a queue that survives a restart. 0 turns slots off: no limit, nothing queues, and the deploy's tests take no slot (SPEC V0.86).";
    };
    role = lib.mkOption {
      type = lib.types.enum [ "both" "host" "front" ];
      default = "both";
      description = ''
        What this fyrd does (SPEC 0.5 V0.51, decision 0016): `host` runs
        threads and serves no page; `front` serves the client from the hosts
        it is paired with (`fyr pair`, V0.observe-gone); `both` is a host with
        its own front, which reaches it over a pipe.
      '';
    };
    hosts = lib.mkOption {
      type = lib.types.listOf (lib.types.submodule {
        options = {
          name = lib.mkOption { type = lib.types.str; description = "The host's name, shown in the client."; };
          url = lib.mkOption { type = lib.types.str; example = "http://host-b:7778"; description = "Where the host serves fronts (its `hostListen`) on the tailnet."; };
        };
      });
      default = [ ];
      description = "Ignored, with a warning (V0.observe-gone): a front follows the hosts it is paired with (`fyr pair`, or Settings → Hosts).";
    };
    hostListen = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      example = "100.101.102.103:7778";
      description = "Ignored, with a warning (V0.observe-gone): fronts on other machines reach this host over the pinned peer link (`peerPort`).";
    };
    hostPort = lib.mkOption {
      type = lib.types.nullOr lib.types.port;
      default = null;
      example = 7778;
      description = "Ignored, with a warning (V0.observe-gone): fronts on other machines reach this host over the pinned peer link (`peerPort`).";
    };
    peerPort = lib.mkOption {
      type = lib.types.nullOr lib.types.port;
      default = null;
      example = 7779;
      description = ''
        The peer port (decision 0030 3.6, V0.158): other Fyr installs reach this
        one here, over TLS 1.3 pinned to install keys, on any interface (a LAN
        or an optional tailnet). It serves only installs in this install's
        roster; installs on a LAN find each other by mDNS and pair with
        `fyr pair`, and untagged installs with the same configured `ownerLogin`
        and Tailscale Serve up can also pair automatically. Null: no peer port.
      '';
    };
    openFirewall = lib.mkOption {
      type = lib.types.bool;
      default = false;
      description = "Open `peerPort` in the firewall. The port speaks only mutual TLS with keys from the roster.";
    };
    profiles = lib.mkOption {
      type = lib.types.listOf (lib.types.attrsOf lib.types.anything);
      default = [ ];
      description = "Ignored, with a warning (V0.profiles-gone): agents run on the providers in Settings → Providers.";
    };
    scanRoots = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [ ];
      example = [ "~/git" "~/src" ];
      description = ''
        Extra folders the host folder picker scans for git repositories, two
        levels deep (SPEC V0.42). The projects' folders are always scanned.
        `~` is the user's home folder; only folders inside it are scanned.
      '';
    };
    quota = lib.mkOption {
      type = lib.types.attrsOf lib.types.anything;
      default = { };
      description = "Ignored, with a warning (V0.profiles-gone): each provider in Settings → Providers says where its quota is read.";
    };
    path = lib.mkOption {
      type = lib.types.listOf lib.types.package;
      default = [ ];
      description = "Extra packages on the unit PATH, such as claude wrappers.";
    };
    environment = lib.mkOption {
      type = lib.types.attrsOf lib.types.str;
      default = { };
      description = "Extra environment for the daemon and the agents it starts.";
    };
    tailnet = {
      enable = lib.mkEnableOption "publishing Fyr on the tailnet with Tailscale Serve (SPEC 0.5 V0.14)";
      port = lib.mkOption {
        type = lib.types.port;
        default = 7443;
        description = "HTTPS port on the tailnet. Only the owner's Tailscale login is served.";
      };
    };
    forwardPorts = lib.mkOption {
      type = lib.types.listOf lib.types.port;
      default = [ 7450 7451 7452 7453 ];
      description = ''
        The ports a thread's local server (a dev server on the host's
        loopback) is opened on from another device (V0.forwarded-ports). Each
        is a loopback port of the front, and with `tailnet.enable` an HTTPS
        port on the tailnet; `[ ]` forwards nothing.
      '';
    };
    updateChannel = lib.mkOption {
      type = matching updateChannelPattern ''"main", "stable" or a version such as "v1.2.3" or "v1.3.0-rc.1"'';
      default = null;
      example = "stable";
      description = ''
        Which releases this host's auto-update follows
        (V0.versioned-releases): `main` is every green commit, `stable` the
        newest version that is not a prerelease, and a version such as
        `v1.2.3` keeps the host on that one. Null writes no key: `main`.
        A change applies at the switch: fyrd restarts and the agents keep
        running.
      '';
    };
    updateRepo = lib.mkOption {
      type = matching updateRepoPattern ''GitHub repository as "owner/name"'';
      default = null;
      example = "acme/fyr";
      description = ''
        The GitHub repository releases come from. Null is `meros/fyr`. A fork
        that signs its own releases needs `updateKey` too: without it only
        releases signed with the key built into fyrd are installed, so every
        release of the fork is refused and the host stays on the build it runs.
      '';
    };
    updateKey = lib.mkOption {
      type = matching updateKeyPattern "base64 ed25519 public key (44 characters)";
      default = null;
      example = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=";
      description = ''
        The public key every release must be signed with. Null is the key
        built into fyrd. Set it together with `updateRepo`: releases of
        `meros/fyr` do not verify with another key.

        This is the public key, and it is written to the world-readable Nix
        store. Never put the private key here. `fyrrelease keygen` prints both
        and they look alike (44 characters of base64), so nothing can refuse
        the wrong one for you: take the line that starts with `public:`.
      '';
    };
    # V0.agents-budget-share (#198): every memory default is a share of the
    # machine (systemd and fyrd read "40%" against the RAM, or the swap for
    # a swap limit), never a size that suits one machine.
    memoryHigh = lib.mkOption {
      type = lib.types.str;
      default = "40%";
      description = ''
        MemoryHigh of the whole unit when `cgroups.enable` is off. With
        cgroups the limits sit on agents/ only, so the daemon is never
        throttled for memory its agents use (V0.80).
      '';
    };
    memoryMax = lib.mkOption {
      type = lib.types.str;
      default = "46%";
      description = "MemoryMax of the whole unit when `cgroups.enable` is off.";
    };
    # V0.agents-unit (decision 0036 (B), #221), the default: fyrd runs alone
    # in fyr.service, which is root-owned, not delegated, and omitted by
    # systemd-oomd. Each thread's CLI starts in a scope of its own,
    #   /sys/fs/cgroup/fyr.slice/fyr-agents.slice/fyr-agent-<thread>.scope
    # (Delegate=yes, so fyrd makes job/ and undeclared/ in it, and
    # memory.oom.group=1, so oomd ends a whole thread), a self-deploy's
    # commands in fyr-deploy-<n>.scope. The budget and the oomd rule sit on
    # fyr-agents.slice. A host's own tooling may rewrite the CPU cap at
    #   /sys/fs/cgroup/fyr.slice/fyr-agents.slice/cpu.max
    #
    # With agentsUnit off, SPEC 0.5 V0.80: the unit delegates cpu and memory,
    # fyrd moves itself into server/ and starts every agent CLI in
    # agents/<thread id>/, the deploy's build and tests in agents/self-deploy/,
    # and the budget sits on agents/ (the CPU cap is then
    # /sys/fs/cgroup/system.slice/fyr.service/agents/cpu.max).
    cgroups = {
      enable = lib.mkOption {
        type = lib.types.bool;
        default = true;
        description = "Give each thread a cgroup of its own, under the budget below.";
      };
      agentsUnit = lib.mkOption {
        type = lib.types.bool;
        default = true;
        description = ''
          Run the agents outside fyrd's unit, each thread in a scope of
          fyr-agents.slice, which carries the budget below and the oomd rule
          (V0.agents-unit). fyrd's own unit is then not delegated and is
          omitted by systemd-oomd, so an out-of-memory kill never takes fyrd.
          A polkit rule lets the service user start and adjust these scopes,
          and nothing else. Off: the V0.80 split of fyr.service.
          Turning it on takes effect for new threads at the next reload; the
          unit's own settings apply at its next restart.
        '';
      };
      agentsOomPressureLimit = lib.mkOption {
        type = lib.types.nullOr lib.types.str;
        default = "80%";
        description = ''
          systemd-oomd kills a whole thread of the agents' slice once the
          slice's memory stall stays above this (ManagedOOMMemoryPressureLimit);
          null for no rule. Keep it above what Fyr's own throttling produces:
          the guard acts first (decision 0036 (B)). With agentsUnit only.
        '';
      };
      agentsOomPressureDuration = lib.mkOption {
        type = lib.types.nullOr lib.types.str;
        default = null;
        example = "20s";
        description = "ManagedOOMMemoryPressureDurationSec of the agents' slice; null is systemd-oomd's default (30 s).";
      };
      serverMemoryLow = lib.mkOption {
        type = lib.types.str;
        default = "1G";
        description = ''
          memory.low of fyrd and the launcher, kept out of reclaim: the
          unit's MemoryLow (with agentsUnit off, also server/'s, since a
          cgroup keeps no more protection than its parent has);
          system.slice needs one too.
        '';
      };
      agentsCpuCores = lib.mkOption {
        type = lib.types.nullOr lib.types.ints.positive;
        default = null;
        example = 4;
        description = ''
          CPU cap of the agents (the slice, or agents/), in cores: every thread
          together, the deploy included. null, the default, is no cap: the
          agents' low cpu.weight already gives the desktop and fyrd the CPU
          first, and the machine's core count is not known when the
          configuration is built (V0.agents-budget-share).
        '';
      };
      agentsMemoryHigh = lib.mkOption {
        type = lib.types.str;
        default = "40%";
        description = ''
          memory.high of the agents (the slice, or agents/): the kernel
          throttles the agents past it. A percentage is a share of the RAM;
          a size ("12G") is taken as it is.
        '';
      };
      agentsMemoryMax = lib.mkOption {
        type = lib.types.str;
        default = "46%";
        description = "memory.max of the agents (the slice, or agents/): the kernel OOM-kills past it (a whole thread with agentsUnit). Keep the gap to memoryHigh narrow.";
      };
      # V0.share-shadow: the thread share is gone; the option stays so a
      # host config that sets it still evaluates, and does nothing.
      threadMemoryHighPercent = lib.mkOption {
        type = lib.types.ints.between 0 100;
        default = 0;
        visible = false;
        description = "Removed (V0.share-shadow): ignored. V0.thread-share sets a thread's memory.high from the number of active threads.";
      };
      agentsMemorySwapMax = lib.mkOption {
        type = lib.types.str;
        default = "30%";
        description = ''
          memory.swap.max of the agents (the slice, or agents/). A percentage
          is a share of the swap. Too small a cap leaves the agents stalling
          between memory.high and memory.max; no cap lets their cold pages
          fill the disk swap.
        '';
      };
    };

    # Decision 0051 (V0.root-helper): the root-owned helper that runs a Run
    # as root script after the owner approved it with a passkey.
    rootHelper = {
      enable = lib.mkEnableOption ''
        fyr-root (decision 0051): a small helper that runs as root, started
        by the socket /run/fyr-root.sock, which only the service user may
        reach. It runs one script once after a passkey on the owner's phone
        approved exactly that script, checked against its own list of keys.
        Keys are added at the machine with root's password (fyr root key add)
        or below. Fyr's updater never installs or replaces it: it comes from
        this module only. pkexec keeps working beside it'';
      package = lib.mkOption {
        type = lib.types.package;
        default = self.packages.${pkgs.stdenv.hostPlatform.system}.fyr-root;
        description = "Provides fyr-root.";
      };
      path = lib.mkOption {
        type = lib.types.str;
        default = "/run/wrappers/bin:/nix/var/nix/profiles/default/bin:/run/current-system/sw/bin";
        description = "The PATH an approved script runs with: the system's, never the service user's.";
      };
      keys = lib.mkOption {
        type = lib.types.listOf (lib.types.submodule {
          options = {
            id = lib.mkOption { type = lib.types.str; description = "The credential id, base64url."; };
            name = lib.mkOption { type = lib.types.str; description = "Which phone, for you."; };
            publicKey = lib.mkOption { type = lib.types.str; description = "The COSE public key, base64url."; };
            rpId = lib.mkOption { type = lib.types.str; example = "host-a.example.ts.net"; description = "The host name the phone reaches Fyr by."; };
            origins = lib.mkOption { type = lib.types.listOf lib.types.str; example = [ "https://host-a.example.ts.net" ]; description = "The origins the key is valid for."; };
            synced = lib.mkOption { type = lib.types.bool; default = false; description = "The platform's account syncs this passkey."; };
          };
        });
        default = [ ];
        description = ''
          Keys that may approve Run as root, in the configuration (read only;
          `fyr root key remove` still takes one out of force). `fyr root key
          list` prints the ones added at the machine in this form.
        '';
      };
    };

    # Decision 0038: the Linux app.
    desktop = {
      enable = lib.mkEnableOption ''
        Fyr's Linux app (decision 0038): Fyr in its own window, a tray item
        (Open, Open in Browser, Pause or Resume, Show Log, Quit) and the
        desktop's notifications for what needs you. The service user may
        then stop, start and restart fyr.service without a password, which
        is what Pause and Resume do'';
      package = lib.mkOption {
        type = lib.types.package;
        default = self.packages.${pkgs.stdenv.hostPlatform.system}.fyr-desktop;
        description = "Provides fyr-desktop, its .desktop file and icon.";
      };
      autostart = lib.mkOption {
        type = lib.types.bool;
        default = true;
        description = ''
          Start the app at login in the tray, without its window
          (fyr-desktop -background), so notifications arrive from the start.
        '';
      };
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [
      { assertion = !(cfg.tailnet.enable && cfg.role == "host"); message = "services.fyr: tailnet publishes the front; role host serves no page."; }
    ];
    warnings = lib.optional (cfg.cgroups.threadMemoryHighPercent != 0)
      "services.fyr.cgroups.threadMemoryHighPercent is ignored: a thread's share floats with the active threads (V0.thread-share)."
      ++ lib.optional (cfg.hosts != [ ])
      "services.fyr.hosts is ignored: a front follows the hosts it is paired with. Pair each (fyr pair, or Settings → Hosts) and remove the option (V0.observe-gone)."
      ++ lib.optional (cfg.hostListen != null || cfg.hostPort != null)
      "services.fyr.hostListen and hostPort are ignored: fronts on other machines reach this host over the pinned peer link (peerPort). Remove them (V0.observe-gone)."
      ++ lib.optional (cfg.profiles != [ ] || cfg.quota != { })
      "services.fyr.profiles and quota are ignored: agents run on the providers in Settings → Providers, which also say where quota is read. Remove them (V0.profiles-gone).";
    networking.firewall.allowedTCPPorts = lib.mkIf (cfg.openFirewall && cfg.peerPort != null) [ cfg.peerPort ];
    environment.systemPackages = [ cfg.package ] ++ lib.optional cfg.desktop.enable cfg.desktop.package # 0038: the Linux app
      ++ lib.optionals cfg.rootHelper.enable [
        cfg.rootHelper.package # 0051: fyr root key add finds it here
        rootPolicy
      ];
    environment.etc."fyr/config.json".text = configJSON;

    # Tailscale Serve keeps its config in tailscaled; this unit sets it at boot
    # so the address is declared here, not in a manual command.
    systemd.services.fyr-tailnet = lib.mkIf cfg.tailnet.enable {
      description = "Publish Fyr on the tailnet (Tailscale Serve)";
      after = [ "tailscaled.service" "fyr.service" ];
      wants = [ "tailscaled.service" ];
      wantedBy = [ "multi-user.target" ];
      # tailscaled started is not tailscaled Running: when a switch restarts
      # it, `tailscale serve` can run while the daemon is in NoState, exit 1
      # ("unexpected state: NoState"), and leave the port unpublished until
      # the next boot. Retry instead.
      startLimitIntervalSec = 120;
      startLimitBurst = 10;
      serviceConfig = {
        Type = "oneshot";
        RemainAfterExit = true;
        Restart = "on-failure";
        RestartSec = 5;
        # V0.130 (decision 0028): Serve proxies to fyrd's own socket, the only
        # place fyrd believes the Tailscale-User-Login header; on the loopback
        # port any local process could send it.
        # V0.forwarded-ports: each forward port has its own entry and its own
        # socket (serve-<port>.sock), so its pages have an origin of their own.
        ExecStart = [
          "${config.services.tailscale.package}/bin/tailscale serve --bg --https=${toString cfg.tailnet.port} unix:${home}/.local/share/fyr/serve.sock"
        ] ++ lib.optionals (cfg.role != "host") (map
          (p: "${config.services.tailscale.package}/bin/tailscale serve --bg --https=${toString p} unix:${home}/.local/share/fyr/serve-${toString p}.sock")
          cfg.forwardPorts);
        ExecStop = [
          "${config.services.tailscale.package}/bin/tailscale serve --https=${toString cfg.tailnet.port} off"
        ] ++ lib.optionals (cfg.role != "host") (map
          (p: "${config.services.tailscale.package}/bin/tailscale serve --https=${toString p} off")
          cfg.forwardPorts);
      };
    };

    systemd.services.fyr = {
      description = "Fyr host daemon";
      # A host on the tailnet listens on its tailnet address: tailscaled first.
      # Until the address is up fyrd exits and the unit restarts it.
      # V0.psi-trigger-slice: with agentsUnit, the agents' slice too, so that
      # its cgroup exists before ExecStartPre hands over its memory.pressure
      # (a slice nothing has asked for is not started and has no cgroup).
      after = [ "network-online.target" ] ++ lib.optional agentsUnit agentsSlice;
      wants = [ "network-online.target" ] ++ lib.optional agentsUnit agentsSlice;
      wantedBy = [ "multi-user.target" ];
      # A switch must not restart the unit: that ends every running agent turn.
      # A new package applies at the next manual restart or boot.
      restartIfChanged = false;
      # V0.180 (#264): a changed config.json reloads instead: ExecReload sends
      # SIGHUP to the launcher, which restarts fyrd on the new file while its
      # runner keeps the agents (decision 0023). A config-only change differs in
      # X-Reload-Triggers alone, which switch-to-configuration reloads even with
      # restartIfChanged off. (Not reloadIfChanged: with reloadTriggers NixOS
      # warns, and it would reload on every package change too.)
      reloadTriggers = [ configJSON ];
      # nix: self-deploys build with `nix develop <checkout>` (decision 0007).
      # gawk, util-linux: the merge train's gate script runs under this PATH
      # (flock; awk for repo scripts), V0.train-main-baseline.
      path = cfg.path ++ (with pkgs; [
        claude-code git gh openssh nix gnumake bash coreutils gnugrep gnused gawk findutils util-linux ripgrep
      ]);
      environment = {
        HOME = home;
        TZ = if config.time.timeZone != null then config.time.timeZone else "UTC";
        NIX_PATH = lib.concatStringsSep ":" config.nix.nixPath;
      } // cfg.environment;
      serviceConfig = {
        User = cfg.user;
        Group = config.users.users.${cfg.user}.group;
        WorkingDirectory = home;
        ExecStart = lib.concatStringsSep " " [
          "${cfg.package}/bin/fyr"
          "-seed ${cfg.package}/bin/fyrd"
          "-- -config /etc/fyr/config.json"
        ];
        ExecReload = "${pkgs.coreutils}/bin/kill -HUP $MAINPID";
        Restart = "always";
        RestartSec = 5;
        # Agent turns are child processes; SIGINT to the group ends them cleanly.
        KillSignal = "SIGINT";
        TimeoutStopSec = 30;
        Nice = 10;
        IOWeight = 50;
      } // (if agentsUnit then {
        # V0.agents-unit: the unit holds fyrd and the launcher only. It is
        # not delegated, so its cgroup stays root's and systemd-oomd honours
        # the omit on every rule (/, system.slice, ...), not only one on this
        # unit; the kernel's OOM killer passes it over too. The agents reset
        # their oom_score_adj to 0 as they start.
        MemoryLow = cfg.cgroups.serverMemoryLow;
        ManagedOOMPreference = "omit";
        OOMScoreAdjust = -500;
        # V0.psi-trigger-slice: "+" runs it as root. wants/after below start
        # the slice first, so its cgroup exists. Each start of the unit runs
        # it again, so a slice that was stopped and made anew (its file root's
        # again) is handed over at fyrd's next start.
        ExecStartPre = "+${agentsPressureChown}";
      } else if cfg.cgroups.enable then {
        # V0.80: systemd hands the subtree to the user; fyrd splits it and
        # sets the budget on agents/ (see the cgroups options).
        Delegate = "cpu memory";
        MemoryLow = cfg.cgroups.serverMemoryLow;
      } else {
        MemoryHigh = cfg.memoryHigh;
        MemoryMax = cfg.memoryMax;
      });
    };

    # V0.agents-unit: the agents' budget and the oomd rule. fyrd starts each
    # thread in a scope here with systemd-run (Delegate=yes, OOMPolicy=continue
    # with memory.oom.group on its job/ and undeclared/ (V0.oom-group-job),
    # PartOf=fyr.service, so stopping the unit stops its agents as before).
    systemd.slices.fyr-agents = lib.mkIf agentsUnit {
      description = "Fyr's agents (V0.agents-unit)";
      sliceConfig = lib.optionalAttrs (cfg.cgroups.agentsCpuCores != null) {
        CPUQuota = "${toString (cfg.cgroups.agentsCpuCores * 100)}%";
      } // {
        MemoryHigh = cfg.cgroups.agentsMemoryHigh;
        MemoryMax = cfg.cgroups.agentsMemoryMax;
        MemorySwapMax = cfg.cgroups.agentsMemorySwapMax;
      } // lib.optionalAttrs (cfg.cgroups.agentsOomPressureLimit != null) {
        ManagedOOMMemoryPressure = "kill";
        ManagedOOMMemoryPressureLimit = cfg.cgroups.agentsOomPressureLimit;
      } // lib.optionalAttrs (cfg.cgroups.agentsOomPressureDuration != null) {
        ManagedOOMMemoryPressureDurationSec = cfg.cgroups.agentsOomPressureDuration;
      };
    };

    # V0.agents-unit: the service user may start Fyr's scopes and set their
    # properties (cpu.weight, memory.high), nothing else: no other unit, no
    # stop, no kill. systemd passes the unit name and the verb to polkit on
    # StartTransientUnit and SetUnitProperties (src/core/dbus-util.c,
    # bus_verify_manage_units_async_impl). A scope runs no command of its
    # own; it only takes processes in.
    security.polkit.enable = lib.mkIf (agentsUnit || cfg.desktop.enable) (lib.mkDefault true);
    security.polkit.extraConfig = lib.mkMerge [ (lib.mkIf agentsUnit ''
      // Fyr (services.fyr.cgroups.agentsUnit): the agents' scopes.
      polkit.addRule(function (action, subject) {
        if (action.id == "org.freedesktop.systemd1.manage-units" && subject.user == ${builtins.toJSON cfg.user}) {
          var unit = action.lookup("unit"), verb = action.lookup("verb");
          if (unit && /^fyr-(agent|deploy)-[A-Za-z0-9_.-]+\.scope$/.test(unit) && (verb == "start" || verb == "set-property")) {
            return polkit.Result.YES;
          }
        }
      });
    '')
    # Decision 0038: the app's Pause and Resume, and nothing else of the unit.
    (lib.mkIf cfg.desktop.enable ''
      // Fyr (services.fyr.desktop): Pause and Resume in the tray.
      polkit.addRule(function (action, subject) {
        if (action.id == "org.freedesktop.systemd1.manage-units" && subject.user == ${builtins.toJSON cfg.user}) {
          var unit = action.lookup("unit"), verb = action.lookup("verb");
          if (unit == "fyr.service" && (verb == "start" || verb == "stop" || verb == "restart")) {
            return polkit.Result.YES;
          }
        }
      });
    '') ];

    # Decision 0051 (V0.root-helper): one root process per connection
    # (Accept=yes), so a kept request lives and dies with its connection.
    # The socket is the service user's alone; the helper checks the peer's
    # uid too. stdout and stderr go to the journal, never to the socket.
    environment.etc."fyr-root/keys.json" = lib.mkIf (cfg.rootHelper.enable && cfg.rootHelper.keys != [ ]) {
      text = builtins.toJSON { keys = cfg.rootHelper.keys; };
      mode = "0444";
    };
    systemd.sockets.fyr-root = lib.mkIf cfg.rootHelper.enable {
      description = "Fyr's root helper (decision 0051)";
      wantedBy = [ "sockets.target" ];
      socketConfig = {
        ListenStream = "/run/fyr-root.sock";
        Accept = true;
        SocketUser = cfg.user;
        SocketMode = "0600";
        MaxConnections = 16;
      };
    };
    systemd.services."fyr-root@" = lib.mkIf cfg.rootHelper.enable {
      description = "Fyr's root helper, one connection (decision 0051)";
      serviceConfig = {
        ExecStart = "${lib.getExe cfg.rootHelper.package} serve --owner ${lib.escapeShellArg cfg.user} --path ${lib.escapeShellArg cfg.rootHelper.path}";
        StandardInput = "socket";
        StandardOutput = "journal";
        StandardError = "journal";
        StateDirectory = "fyr-root";
        StateDirectoryMode = "0700";
      };
    };

    environment.etc."xdg/autostart/io.github.meros.Fyr.desktop" = lib.mkIf (cfg.desktop.enable && cfg.desktop.autostart) {
      text = ''
        [Desktop Entry]
        Type=Application
        Name=Fyr
        Comment=Fyr in the tray, with its notifications
        Exec=${lib.getExe cfg.desktop.package} -background
        Icon=io.github.meros.Fyr
        Terminal=false
        X-GNOME-Autostart-enabled=true
      '';
    };
  };
}
