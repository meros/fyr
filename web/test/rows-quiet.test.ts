// V0.rows-quiet: normal is not news. A row names its provider and its host only when they are not the usual ones.
import { test } from "node:test";
import assert from "node:assert/strict";
import { rowProvider } from "../src/features/hosts/hosts.ts";
import { hid } from "./helpers.ts";
import { rowHost, usualProvider, usualProviders } from "../src/features/projects/usual.ts";
import type { Project } from "../src/state/types/project.ts";

const prof = (id: string, name: string) => ({ id, name, models: [] });
const A = hid("HA");
const B = hid("HB");
const byHost = { HA: [prof("claude", "Claude"), prof("work", "Claude (work account)")], HB: [prof("claude", "Claude"), prof("zai", "GLM")] } as never;

test("a row leaves out the provider its project names as its default", () => {
  const projects: Project[] = [{ id: "p_web", name: "acme/web", hostId: A, profile: "claude" }];
  const usual = usualProviders([], projects, byHost);
  const on = (profile: string) => ({ hostId: A, projectId: "p_web", project: "acme/web", profile });
  assert.equal(usualProvider(on("claude"), projects, byHost, usual), "Claude");
  assert.equal(rowProvider(on("claude"), byHost, usualProvider(on("claude"), projects, byHost, usual)), null);
  assert.equal(rowProvider(on("work"), byHost, usualProvider(on("work"), projects, byHost, usual))?.name, "Claude (work account)");
});

test("without a project default, the provider most of the project's threads run on is the usual one", () => {
  const projects: Project[] = [{ id: "p_ops", name: "acme/ops", hostId: B }];
  const ts = [
    { hostId: B, projectId: "p_ops", project: "acme/ops", profile: "zai" },
    { hostId: B, projectId: "p_ops", project: "acme/ops", profile: "zai" },
    { hostId: B, projectId: "p_ops", project: "acme/ops", profile: "claude" },
    // a loose thread counts under its own name, not under acme/ops
    { hostId: B, project: "loose", profile: "claude" },
  ];
  const usual = usualProviders(ts, projects, byHost);
  assert.equal(usualProvider(ts[0], projects, byHost, usual), "GLM");
  assert.equal(rowProvider(ts[0], byHost, usualProvider(ts[0], projects, byHost, usual)), null);
  assert.equal(rowProvider(ts[2], byHost, usualProvider(ts[2], projects, byHost, usual))?.name, "Claude");
  assert.equal(usualProvider(ts[3], projects, byHost, usual), "Claude");
});

test("a row names its host only off the default host, or when its host is offline", () => {
  const hosts = [
    { id: A, name: "desk" },
    { id: B, name: "host-b" },
  ];
  assert.equal(rowHost({ host: "desk", hostId: A }, hosts), undefined);
  assert.equal(rowHost({ host: "host-b", hostId: B }, hosts), "host-b");
  assert.equal(rowHost({ host: "desk", hostId: A, hostOffline: "2026-12-08T10:00:00Z" }, hosts), "desk");
  // one host: never
  assert.equal(rowHost({ host: "host-b", hostId: B }, hosts.slice(1)), undefined);
  assert.equal(rowHost({ host: "host-b", hostId: B }, undefined), undefined);
});
