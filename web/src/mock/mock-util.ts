// What the mock files share: the page's ?query switches, the rail's fixed clock and the long fixture names.

/** One ?query switch of the page, read when asked; null without one (or without a page: a test). */
export function mockParam(name: string): string | null {
  return typeof location !== "undefined" ? new URLSearchParams(location.search).get(name) : null;
}

export const LONG_PROJECT = "acme-platform-infrastructure-terraform-modules-and-tooling"; // 59 chars

// ?mock=rail: the exact content of the first (light) frame of the rail direction (decision 0006).
export function railNow(real: number): number {
  const d = new Date(real);
  d.setHours(14, 32, 0, 0);
  return d.getTime();
}

/** ?hosts=2: a second host, "lab" (read once at load, like the other switches). */
/** V0.status-today-first: ?fleet=1 is one host with six quota lines; ?fleet=3 is three hosts (one offline, long names, one
 *  with a queue of heavy jobs) with the same six, the case the status page is judged with. */
export const MOCK_FLEET = mockParam("fleet") ?? "";
/** Decision 0056, ?linked=1 with ?hosts=2: desk's and lab's Claude are one linked account. "long" gives it a long name on
 *  desk; "differ" says the two are signed in to different accounts; "login" has lab's login gone; "offer" has one account
 *  that is not linked, and "fail" the same with a lab that does not store the link. */
export const MOCK_LINKED = mockParam("linked") ?? "";
/** The links, by "<host>/<provider id>"; front.providerLink and front.providerUnlink change them. */
export const mockLinks = new Map<string, string>(MOCK_LINKED && MOCK_LINKED !== "offer" && MOCK_LINKED !== "fail" ? [["desk/claude", "l_00000000000000c1"], ["lab/claude", "l_00000000000000c1"]] : []);
export function mockLinked<P extends { id: string; name: string }>(host: string, list: P[]): P[] {
  if (!MOCK_LINKED && !mockLinks.size) return list;
  const loginId = MOCK_LINKED === "differ" && host === "lab" ? "u_00000000000000b2" : "u_00000000000000a1";
  const link = (id: string) => (mockLinks.has(`${host}/${id}`) ? { link: mockLinks.get(`${host}/${id}`) } : {});
  return list.map((p) => (p.id !== "claude" || !MOCK_LINKED || (host !== "desk" && host !== "lab") ? { ...p, ...link(p.id) } : { ...p, ...link(p.id), ...(MOCK_LINKED === "login" && host === "lab" ? { status: "needs-login" } : { loginId }), ...(MOCK_LINKED === "long" && host === "desk" ? { name: "Claude (acme platform infrastructure and tooling)" } : {}) }));
}
export const MOCK_HOSTS = mockParam("hosts") === "2" || MOCK_FLEET === "3";
