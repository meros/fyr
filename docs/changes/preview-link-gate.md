# V0.preview-link-gate: a folder preview of a host behind a link loads its images

→ SPEC V0.19, V0.47, V0.preview-host-prefix, decision 0030 3.3.

A folder preview (`show {path: <folder>}`) of a host that a front reaches over a link showed its page with broken images when the front enforced sign-in. The page loads from a press in Fyr, so its navigation carries the session cookie. Its images, scripts and fetches come from a sandboxed page that has no origin. The browser calls them cross-site and leaves out the `SameSite=Strict` cookie. The front lets them through without a session (`exempt`, `browserRules`) and forwards them as the legacy device, but the host's link gate refused that device with 401 once the roster enforced. A host that is the front's own (the pipe) was never affected, nor were single images, which the Fyr page loads itself.

The link gate now serves a GET or HEAD of `/api/previews/{id}` and `/api/previews/{id}/{file}` without a known device, as the front does: the 80-bit id in the URL is the key (V0.19). A revoked device is still refused, and every other call is unchanged. `TestLinkGateServesPreviewReads` covers both sides.

The CSP was not the cause: through Tailscale Serve the folder prefix already names the origin the browser used (`https://<node>.ts.net:<port>/api/h/<host>/previews/{id}/`).
