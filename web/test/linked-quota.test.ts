// Decision 0056, V0.linked-quota: one account on several hosts is one quota and one choice; each host's provider stays
// its own record.
import { test } from "node:test";
import assert from "node:assert/strict";
import { accountOf, linkedAccounts, memberOnHost, mergeQuotas } from "../src/features/providers/linked.ts";
import { ownQuota, quotaFor, type Quota } from "../src/features/providers/quota.ts";
import { quotasForHost } from "../src/features/hosts/host-tabs.ts";
import { sameProviderOn } from "../src/features/thread/runs-on.ts";
import { chooseHost, pickProfile, settleForm, initialForm, type FormCtx } from "../src/features/new-thread/new-thread.ts";
import { buildQuotaCalib, estimateQuotaShare, flattenQuotaAccounts, linkOfUsage, mergeUsage, type HostUsage, type HostUsageQuota } from "../src/features/providers/usage.ts";
import type { Profile } from "../src/state/types/project.ts";
import { hid, thread } from "./helpers.ts";

const A = hid("HOST-A");
const B = hid("HOST-B");
const hosts = [
  { id: A, name: "host-a", online: true },
  { id: B, name: "host-b", online: true },
];
const L = "l_00000000000000c1";
const prov = (id: string, o: Partial<Profile> = {}): Profile => ({ id, name: id, color: "", models: ["opus", "sonnet"], defaultModel: "opus", ...o });
// The account is "claude" on host-a and "main" on host-b; host-b has another "claude".
const byHost = (a: Partial<Profile> = {}, b: Partial<Profile> = {}) => ({
  [A]: [prov("claude", { link: L, ...a }), prov("work")],
  [B]: [prov("claude"), prov("main", { link: L, ...b })],
});
const linked = linkedAccounts(byHost(), hosts);
const q = (host: "a" | "b", profile: string, pct: number | null, o: Partial<Quota> = {}): Quota => ({
  profile, host: `host-${host}`, hostId: host === "a" ? A : B, kind: "anthropic-oauth", account: `a_${host}_${profile}`,
  ...(pct === null ? {} : { windows: [{ name: "5 h", usedPct: pct }] }), ...o,
});
const pcts = (list: Quota[]) => list.map((x) => x.windows?.[0].usedPct);

test("the members come in the owner's host order; a link with one member is a plain provider", () => {
  assert.deepEqual(linked.map((a) => a.members.map((m) => `${m.host}/${m.p.id}`)), [["host-a/claude", "host-b/main"]]);
  assert.deepEqual(linkedAccounts(byHost(), [...hosts].reverse())[0].members.map((m) => m.host), ["host-b", "host-a"]);
  assert.deepEqual(linkedAccounts({ [A]: [prov("claude", { link: L })], [B]: [prov("claude")] }, hosts), []);
});

test("one entry per account: the first host's fresh reading shows, and a host that reads later adds none", () => {
  const first = mergeQuotas([q("a", "claude", 34), q("a", "work", 5)], linked);
  assert.deepEqual(pcts(first), [34, 5]);
  const later = mergeQuotas([q("a", "claude", 34), q("a", "work", 5), q("b", "claude", 70), q("b", "main", 36)], linked);
  assert.deepEqual(pcts(later), [34, 5, 70], "host-b's own other login keeps its quota");
  assert.deepEqual(later[0].on?.map((m) => [m.host, m.profile, m.own?.windows?.[0].usedPct]), [["host-a", "claude", 34], ["host-b", "main", 36]]);
});

test("an old or failed reading gives way to a fresh one; without one the first with figures shows, else the first's words", () => {
  const b = q("b", "main", 36);
  assert.deepEqual(pcts(mergeQuotas([q("a", "claude", 34, { stale: true }), b], linked)), [36]);
  assert.deepEqual(pcts(mergeQuotas([q("a", "claude", null, { error: "Login expired" }), b], linked)), [36]);
  assert.deepEqual(pcts(mergeQuotas([q("a", "claude", 34, { stale: true }), q("b", "main", 36, { stale: true })], linked)), [34]);
  assert.equal(mergeQuotas([q("a", "claude", null, { error: "Login expired" }), q("b", "main", null, { error: "Offline" })], linked)[0].error, "Login expired");
  assert.deepEqual(pcts(mergeQuotas([b], linked)), [36], "host-a is offline");
  assert.deepEqual(mergeQuotas([], linked), [], "every host is offline: nothing, as for a plain provider");
});

test("an account that is out on one host is out on all, until the latest reset", () => {
  const [one] = mergeQuotas([q("a", "claude", 34, { outUntil: "2026-12-01T10:00:00Z" }), q("b", "main", 36, { outUntil: "2026-12-01T12:00:00Z" })], linked);
  assert.equal(one.outUntil, "2026-12-01T12:00:00Z");
});

test("a later sign-in to another account: each host shows its own quota again, until the logins agree", () => {
  const list = [q("a", "claude", 34), q("b", "main", 80)];
  const differ = linkedAccounts(byHost({ loginId: "u_1" }, { loginId: "u_2" }), hosts);
  assert.equal(differ[0].same, false, "the link is still there, for Settings");
  assert.deepEqual(mergeQuotas(list, differ), list);
  assert.equal(accountOf(differ, A, "claude"), undefined);
  assert.equal(memberOnHost(differ, A, "claude", B), undefined, "no picker maps one to the other");
  assert.deepEqual(pcts(mergeQuotas(list, linkedAccounts(byHost({ loginId: "u_1" }, { loginId: "u_1" }), hosts))), [34]);
  assert.deepEqual(pcts(mergeQuotas(list, linkedAccounts(byHost({ loginId: "u_1" }), hosts))), [34], "a host that cannot say leaves the owner's link");
});

test("a host's provider finds its account's quota under its own id; what the host read itself stays readable", () => {
  const list = mergeQuotas([q("a", "claude", 34), q("b", "claude", 70), q("b", "main", null, { error: "Login expired" })], linked);
  const main = quotaFor(list, "main", "host-b")!;
  assert.deepEqual([main.profile, main.host, main.windows?.[0].usedPct, main.account], ["main", "host-b", 34, "a_b_main"]);
  assert.equal(quotaFor(list, "claude", "host-b")?.windows?.[0].usedPct, 70, "the same id on host-b is another account");
  assert.equal(ownQuota(list, "main", "host-b")?.error, "Login expired");
  assert.deepEqual(quotasForHost(list, "host-b").map((x) => x.profile).sort(), ["claude", "main"]);
  assert.deepEqual(quotasForHost(list, "host-a").map((x) => x.profile), ["claude"]);
});

test("hand over to another host starts on the same account there, not on the same id; without it, the same id", () => {
  const there = byHost()[B];
  assert.equal(sameProviderOn({ hostId: A, profile: "claude" }, B, there, linked)?.id, "main");
  assert.equal(sameProviderOn({ hostId: A, profile: "claude" }, B, there, [])?.id, "claude");
  assert.equal(sameProviderOn({ hostId: A, profile: "work" }, B, there, linked), undefined, "host-b has no such account");
  assert.equal(sameProviderOn({ hostId: A, profile: "claude" }, B, [prov("main", { unavailable: "Needs a login." })], linked), undefined);
});

test("New thread: another host keeps the account that was picked, under that host's provider", () => {
  const ctx: FormCtx = { projects: [], profiles: byHost(), hosts };
  let f = settleForm(initialForm(), ctx, null, {});
  f = pickProfile(chooseHost(f, A, ctx), "claude", ctx);
  f = chooseHost({ ...f, model: "sonnet" }, B, ctx);
  assert.deepEqual([f.profile, f.model], ["main", "sonnet"]);
  f = chooseHost(f, A, ctx);
  assert.deepEqual([f.profile, f.model], ["claude", "sonnet"]);
});

test("usage: a linked account is one row and one quota, and counts once in the share of it", () => {
  const usage = (host: "a" | "b", provider: string, account: string, weighted: number): HostUsage => ({ hostId: host === "a" ? A : B, host: `host-${host}`, groups: [{ key: { provider, account }, input: weighted, weighted }], names: {} });
  const quota = (host: "a" | "b", provider: string, account: string, tokens: number): HostUsageQuota => ({
    hostId: host === "a" ? A : B, host: `host-${host}`,
    accounts: [{ account, label: provider, providers: [provider], kind: "anthropic-oauth", windows: [{ name: "7 d", spanHours: 168, usedPct: 10, windowTokens: tokens, weightedPerPct: tokens / 10, method: "window" }] }],
  });
  const quotas = [quota("a", "claude", "a_1", 600), quota("b", "main", "a_2", 400)];
  const linkOf = linkOfUsage(quotas, linked);
  const all = [usage("a", "claude", "a_1", 600), usage("b", "main", "a_2", 400)];
  for (const by of ["provider", "account"] as const) {
    assert.equal(mergeUsage(all, by).length, 2, "without the link");
    const rows = mergeUsage(all, by, linkOf);
    assert.deepEqual(rows.map((r) => [r.input, r.sub]), [[1000, "host-a, host-b"]]);
  }
  const accounts = flattenQuotaAccounts(quotas, linkOf);
  assert.deepEqual(accounts.map((a) => [a.hosts, a.on, a.windows?.[0].windowTokens]), [[["host-a", "host-b"], { [A]: "a_1", [B]: "a_2" }, 1000]]);
  // 10 % of the account's week is the 1000 tokens both hosts used together
  assert.deepEqual(estimateQuotaShare({ [`${A}/a_1`]: 600, [`${B}/a_2`]: 400 }, buildQuotaCalib(quotas, linkOf)).long, { name: "7 d", pct: 10, pooled: false });
});

test("usage: what is left follows from the percent that shows, not from the host that read less", () => {
  const h = (hostId: typeof A, host: string, provider: string, usedPct: number, perPct: number): HostUsageQuota => ({
    hostId, host, accounts: [{ account: "a_1", label: "Claude", providers: [provider], kind: "anthropic-oauth", windows: [{ name: "7 d", spanHours: 168, usedPct, estTokensPerPct: perPct, estWindowTokens: perPct * 100, estRemainingTokens: perPct * (100 - usedPct), method: "samples" }] }],
  });
  const quotas = [h(A, "host-a", "claude", 60, 1000), h(B, "host-b", "main", 20, 1200)];
  const w = flattenQuotaAccounts(quotas, linkOfUsage(quotas, linked))[0].windows![0];
  assert.deepEqual([w.usedPct, w.estTokensPerPct, w.estWindowTokens, w.estRemainingTokens], [60, 1200, 120_000, 48_000]);
});

test("New thread's load rule counts a linked account's threads on every host", () => {
  // host-b offers "main" (linked) and "other"; both are used equally there, and host-a runs three threads on the account.
  const policy = { pickMode: "balance", primary: [{ profile: "main" }, { profile: "other" }], fallback: [] };
  const profiles = { [A]: [prov("claude", { link: L })], [B]: [prov("main", { link: L }), prov("other")] };
  const projects = [{ id: "p1", name: "web", hostId: B, host: "host-b", ownProviders: true, providers: policy }] as unknown as FormCtx["projects"];
  const run = (id: string) => thread(`HOST-A/${id}`, "working", "working", { hostId: A, profile: "claude", running: true });
  const pick = (link: boolean) => settleForm(initialForm(), { projects, hosts, profiles: link ? profiles : { ...profiles, [A]: [prov("claude")] }, threads: [run("t1"), run("t2"), run("t3")], quotas: [] }, "p1", {}).profile;
  assert.deepEqual([pick(false), pick(true)], ["main", "other"]);
});
