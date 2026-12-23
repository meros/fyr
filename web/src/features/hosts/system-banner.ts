// Pure urgency-ordered queue logic for the Global System Slot (Decision 0049 Pillar 1.2):
// Urgency order: frozen > stall > deploy action. Non-urgent update progress stays in DeployMark.
import type { DeployLine } from "./deploy.ts";
import type { HostInfo } from "./hosts.ts";
import { shownStall, type StallInfo } from "../thread/stall.ts";

export type SystemBannerItem =
  | { kind: "frozen"; host: HostInfo; extraCount: number }
  | { kind: "stall"; stall: StallInfo; extraCount: number }
  | { kind: "deploy"; line: DeployLine; extraCount: number };

export interface SystemBannerInput {
  hosts: HostInfo[];
  stalls: StallInfo[];
  dismissedStall: string | null;
  now: number;
  deployOnTop: boolean;
  deployLine: DeployLine | null;
}

/** Pick the single highest-urgency global banner to display in the Global System Slot. */
export function selectSystemBanner(input: SystemBannerInput): SystemBannerItem | null {
  const frozen = input.hosts.filter((h) => h.freeze?.on);
  const stall = shownStall(input.stalls, input.dismissedStall, input.now);
  const hasDeploy = input.deployOnTop && !!input.deployLine;

  const total = frozen.length + (stall ? 1 : 0) + (hasDeploy ? 1 : 0);
  if (total === 0) return null;

  if (frozen.length > 0) {
    return { kind: "frozen", host: frozen[0], extraCount: total - 1 };
  }
  if (stall) {
    return { kind: "stall", stall, extraCount: total - 1 };
  }
  return { kind: "deploy", line: input.deployLine!, extraCount: 0 };
}
