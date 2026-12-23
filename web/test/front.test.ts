// V0.web-use-front: a component reads the front it is drawn on from useFront(); app.tsx provides PHONE or DESKTOP.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { DESKTOP, FrontContext, PHONE, useFront, type FrontLook } from "../src/app/front.ts";
import { ThreadRow } from "../src/features/inbox/row-ui.tsx";
import { ApiContext } from "../src/api/api-context.ts";
import { thread } from "./helpers.ts";
import { withMount } from "./dom.ts";
import { fakeApi } from "./phone-props.ts";

test("useFront() is the desktop with no provider above, and the phone under FrontContext's PHONE", () => {
  let seen: FrontLook | null = null;
  const Probe = () => {
    seen = useFront();
    return null;
  };
  withMount(h(Probe, null), () => assert.equal(seen, DESKTOP));
  withMount(h(FrontContext.Provider, { value: PHONE }, h(Probe, null)), () => assert.equal(seen, PHONE));
  withMount(h(Probe, null), () => assert.equal(seen, PHONE), { front: "phone" });
  withMount(h(Probe, null), () => assert.equal(seen, DESKTOP), { front: "desktop" });
});

test("ThreadRow draws each front's look from useFront(): the retry key on the desktop only, a 14 or 16 px project icon", () => {
  const t = thread("t1", "failed", "needs", { attention: { state: "failed", section: "needs", reason: "The build broke" } });
  const row = h(ApiContext.Provider, { value: fakeApi([]) }, h(ThreadRow, { t, now: Date.now(), density: "compact" }));
  const look = (front: "phone" | "desktop") =>
    withMount(row, (m) => ({ text: m.text(), html: m.html() }), { front });
  const desk = look("desktop");
  assert.match(desk.text, /r to retry/, "the desktop names the retry key");
  assert.match(desk.html, /class="hd" style="--ri: 14px"/);
  assert.match(desk.html, /class="pi monogram" style="[^"]*width: 14px; height: 14px/);
  const phone = look("phone");
  assert.doesNotMatch(phone.text, /r to retry/, "the phone has no keyboard, so no key");
  assert.match(phone.html, /class="hd" style="--ri: 16px"/);
  assert.match(phone.html, /class="pi monogram" style="[^"]*width: 16px; height: 16px/);
});
