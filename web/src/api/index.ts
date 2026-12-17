// The only module that talks HTTP and SSE to fyrd (docs/API-v0.md). With ?mock=1 it serves fixtures instead,
// from a chunk loaded only then (#42: the fixtures stay out of the production bundle).

import { mockScenario, type Api } from "./contract.ts";
import { createHttpApi } from "./http.ts";

export * from "./contract.ts";
export { STREAM_STALE_MS } from "./stream.ts";

export async function createApi(search: string = location.search): Promise<Api> {
  const scenario = mockScenario(search);
  return scenario ? (await import("../mock/mock-api.ts")).createMockApi(scenario) : createHttpApi();
}
