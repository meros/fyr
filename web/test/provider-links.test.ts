// V0.provider-link-settings, decision 0056: what Settings shows, offers and says about one account on several hosts.
import { test } from "node:test";
import assert from "node:assert/strict";
import { hostWords, linkCandidates, linkFailure, linkOffers, providerAccounts, providerCount, providerRef, type LinkPart } from "../src/features/providers/provider-links.ts";
import type { ProviderDTO } from "../src/features/providers/providers.ts";
import { providersSummary } from "../src/settings/settings-nav.ts";
import { hid } from "./helpers.ts";

const L = "l_00000000000000c1";
const prov = (id: string, o: Partial<ProviderDTO> = {}): ProviderDTO => ({ id, name: id, kind: "claude-account", cli: "claude", auth: "cli-login", models: [], efforts: [], quota: "anthropic-oauth", status: "ready", keySet: false, threads: 0, ...o });
const part = (x: "a" | "b" | "c", providers: ProviderDTO[] | null, online = true): LinkPart => ({ host: { id: hid(`HOST-${x.toUpperCase()}`), label: `host-${x}`, online }, providers });
const refs = (parts: LinkPart[]) => linkOffers(parts).map((o) => o.map(providerRef));

test("a linked account counts once in the nav; one whose logins differ counts for each", () => {
  const one = [part("a", [prov("claude", { link: L }), prov("work")]), part("b", [prov("main", { link: L })])];
  assert.equal(providerCount(3, providerAccounts(one)), 2);
  assert.equal(providersSummary([{ status: "ready" }, { status: "ready" }, { status: "needs-login" }], 0, false, 2), "2 providers · 1 needs a login");
  const differ = [part("a", [prov("claude", { link: L, loginId: "u_1" })]), part("b", [prov("main", { link: L, loginId: "u_2" })])];
  assert.equal(providerCount(2, providerAccounts(differ)), 2);
  assert.deepEqual(providerAccounts([part("a", [prov("claude", { link: L })]), part("b", null)]), [], "a host not read yet");
});

test("the offer: one account on two online hosts that is not linked yet", () => {
  const a = prov("claude", { loginId: "u_1" });
  const b = prov("main", { loginId: "u_1" });
  assert.deepEqual(refs([part("a", [a]), part("b", [b])]), [["HOST-A/claude", "HOST-B/main"]]);
  assert.deepEqual(refs([part("a", [a]), part("b", [b], false)]), [], "an offline host cannot store a link");
  assert.deepEqual(refs([part("a", [a]), part("b", [prov("main", { loginId: "u_2" })])]), []);
  assert.deepEqual(refs([part("a", [prov("claude")]), part("b", [prov("main")])]), [], "nothing known: no guess by name");
  assert.deepEqual(refs([part("a", [a, prov("again", { loginId: "u_1" })])]), [], "two logins on one host are not two hosts");
  const la = { ...a, link: L };
  const lb = { ...b, link: L };
  assert.deepEqual(refs([part("a", [la]), part("b", [lb])]), [], "linked already");
  assert.deepEqual(refs([part("a", [la]), part("b", [lb]), part("c", [prov("claude", { loginId: "u_1" })])]), [["HOST-A/claude", "HOST-B/main", "HOST-C/claude"]], "a third host joins the link");
  assert.deepEqual(refs([part("a", [la]), part("b", [b])]), [["HOST-A/claude", "HOST-B/main"]], "a link one host did not store is finished");
  assert.deepEqual(refs([part("a", [la]), part("b", [{ ...b, link: "l_00000000000000d1" }])]), [], "two links never join");
  assert.deepEqual(refs([part("a", [prov("other", { loginId: "u_1", link: L }), a]), part("b", [lb])]), [], "the linked login speaks for its host");
});

test("linking by hand: the same kind of login on another online host, the surest first", () => {
  const key = prov("ep", { kind: "endpoint", auth: "api-key" });
  const parts = [part("a", [prov("claude", { loginId: "u_1" }), key]), part("b", [prov("other"), prov("main", { loginId: "u_1" }), prov("not", { loginId: "u_2" }), { ...key }]), part("c", [prov("far")], false)];
  const of = (p: ProviderDTO, ps = parts) => linkCandidates(p, hid("HOST-A"), ps).map(providerRef);
  assert.deepEqual(of(parts[0].providers![0]), ["HOST-B/main", "HOST-B/other"]);
  assert.deepEqual(of(key), ["HOST-B/ep"]);
  const mine = prov("claude", { link: L });
  const linked = [part("a", [mine]), part("b", [prov("main", { link: L }), prov("other")]), part("c", [prov("far"), prov("theirs", { link: "l_00000000000000d1" })])];
  assert.deepEqual(of(mine, linked), ["HOST-C/far"], "host-b has its member; another link is not joined");
  assert.deepEqual(linkCandidates(prov("far"), hid("HOST-C"), linked).map(providerRef), ["HOST-A/claude", "HOST-B/main", "HOST-B/other"], "a plain provider may join an account");
});

test("a partly stored link names who has it, who has not and why", () => {
  const hosts = [{ id: "HOST-A", name: "host-a", label: "host-a" }, { id: "HOST-B", name: "host-b", label: "host-b" }];
  assert.equal(linkFailure({ stored: ["HOST-A", "HOST-B"], failed: [] }, hosts), null);
  assert.equal(linkFailure(undefined, hosts), null);
  assert.equal(linkFailure({ stored: ["HOST-A"], failed: [{ host: "HOST-B", error: "host-b needs an update of Fyr to link providers" }] }, hosts), "Stored on host-a, not on host-b. host-b needs an update of Fyr to link providers. Link again to finish it.");
  assert.equal(linkFailure({ stored: [], failed: [{ host: "HOST-B", error: "no answer in 10 s." }] }, hosts), "Stored on no host, not on host-b. host-b: no answer in 10 s. Link again to finish it.");
  assert.equal(hostWords(["a", "b", "c"]), "a, b and c");
});
