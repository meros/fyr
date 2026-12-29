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
export const MOCK_HOSTS = mockParam("hosts") === "2" || MOCK_FLEET === "3";
