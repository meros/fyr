# V0.device-add-origin: `fyr device add` links a phone where it can reach Fyr

→ amends decision 0030 3.5 (the LAN origin of `fyr device add`) and V0.157 (Settings → Sign-in, Add a device).

Why: with no `tls` in the config, `fyr device add` printed a link on `http://fyr.localhost:PORT`, the owner socket's own loopback origin, even when Tailscale Serve published `serve.sock` on `https://<node>.ts.net:7443`. A phone cannot open a loopback link, so the QR code led nowhere.

(1) **The phone's origin.** The link of `fyr device add` is on the LAN's HTTPS origin when `tls` is set, else on Tailscale Serve's (`https://<node>.ts.net:<port>`, the host:port fyrd already gives Serve's socket, known when tailscaled answers with this node's name). Settings → Sign-in → Add a device keeps the browser's own origin when it is not loopback (a browser on Serve or the LAN reached it, so a phone can too); on `fyr.localhost` it uses the same phone origin as the CLI.

(2) **None: say so.** With neither, the owner socket and `POST /api/front/auth/add` still answer `200` with the loopback link (a second browser on this computer can use it), and add `"reachable": false` and a `note`. `fyr device add` then prints no link and fails with the note: publish Fyr with Tailscale Serve or `tls` (docs/INSTALL.md, "The phone"), or type the phone's code into `fyr device approve CODE` or Settings → Sign-in. Add a device on the desktop and the phone shows the note under the link. With a phone origin, `"reachable": true` and no note.

What the owner sees while typing: nothing appears by itself; the note shows only after the owner's own press of Create link or Show phone QR.

Tested by `TestDeviceAddLinksWhereAPhoneReaches` (Serve only, LAN before Serve, neither) and `TestLocalHost`.
