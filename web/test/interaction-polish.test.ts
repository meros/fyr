// V0.interaction-keyboard-polish: unit tests for keyboard target exemption, menu closed-state shortcut propagation,
// toast placeKey serialization, still-list wash colour, composer send text preservation, decision in-flight deduplication,
// command busy tracking, and navTransition dataset cleanup.
import { test } from "node:test";
import assert from "node:assert/strict";
import { isTextTarget, takesActivateKey } from "../src/app/keys.ts";
import { shouldStopMenuKey } from "../src/ui/menu.ts";
import { toastPlaceKey } from "../src/app/toast-spot.ts";
import { washVarForSection } from "../src/features/inbox/still-list.ts";
import { remainingAfterSend } from "../src/features/thread/compose.ts";
import { createKeyGuard, isCommandBusy } from "../src/features/thread/send-guard.ts";
import { navTransition } from "../src/app/native.ts";

function fakeEl(tagName: string, o: { type?: string; href?: string; role?: string; contentEditable?: boolean } = {}): EventTarget {
  const attrs = new Map<string, string>();
  if (o.href !== undefined) attrs.set("href", o.href);
  if (o.role !== undefined) attrs.set("role", o.role);
  return {
    tagName,
    type: o.type ?? "",
    isContentEditable: !!o.contentEditable,
    hasAttribute: (k: string) => attrs.has(k),
    getAttribute: (k: string) => attrs.get(k) ?? null,
  } as unknown as EventTarget;
}

test("keyboard target exemption: Enter and Space yield to native interactive controls, not list options or divs", () => {
  const link = fakeEl("A", { href: "https://example.com" });
  const bareAnchor = fakeEl("A");
  const summary = fakeEl("SUMMARY");
  const button = fakeEl("BUTTON");
  const checkbox = fakeEl("INPUT", { type: "checkbox" });
  const radio = fakeEl("INPUT", { type: "radio" });
  const textInput = fakeEl("INPUT", { type: "text" });
  const rowOption = fakeEl("DIV", { role: "option" });
  const roleBtn = fakeEl("DIV", { role: "button" });
  const roleTab = fakeEl("DIV", { role: "tab" });
  const plainDiv = fakeEl("DIV");

  for (const el of [link, summary, button, checkbox, radio, roleBtn, roleTab]) {
    assert.equal(takesActivateKey(el, "Enter"), true);
    assert.equal(takesActivateKey(el, " "), true);
    assert.equal(takesActivateKey(el, "j"), false);
  }
  assert.equal(takesActivateKey(bareAnchor, "Enter"), false);
  assert.equal(takesActivateKey(textInput, "Enter"), false);
  assert.equal(takesActivateKey(rowOption, "Enter"), false, "inbox rows keep Enter to open");
  assert.equal(takesActivateKey(rowOption, " "), false);
  assert.equal(takesActivateKey(plainDiv, "Enter"), false);
  assert.equal(takesActivateKey(null, "Enter"), false);

  // Checkboxes and radios are not text targets, so their exemption relies on takesActivateKey.
  assert.equal(isTextTarget(checkbox), false);
  assert.equal(isTextTarget(radio), false);
  assert.equal(isTextTarget(textInput), true);
});

test("ThreadMenu and MoreMenu only swallow keydown propagation while open", () => {
  assert.equal(shouldStopMenuKey(false), false, "closed ⋯ button lets global shortcuts (j/k/e/s/n/Esc/?//) reach window");
  assert.equal(shouldStopMenuKey(true), true, "open menu owns its keys and stops propagation");
});

test("toast placeKey serializes AppRoute and list visibility instead of [object Object]", () => {
  assert.equal(toastPlaceKey(null, true), "|true");
  assert.equal(toastPlaceKey(null, false), "|false");
  const a = toastPlaceKey({ kind: "thread", id: "t_1" }, true);
  const b = toastPlaceKey({ kind: "thread", id: "t_2" }, true);
  const c = toastPlaceKey({ kind: "changes" }, true);
  const d = toastPlaceKey({ kind: "thread", id: "t_1" }, false);
  const e = toastPlaceKey({ kind: "settings", at: { page: "providers" } }, true);
  assert.equal(a, "thread:t_1|true");
  assert.doesNotMatch(a, /object Object/);
  assert.notEqual(a, b, "switching threads changes placeKey");
  assert.notEqual(a, c, "switching to changes changes placeKey");
  assert.notEqual(a, d, "toggling the list changes placeKey");
  assert.notEqual(c, e, "switching to settings changes placeKey");
});

test("still-list-ui wash uses --beam-wash strictly for Needs you and --select for neutral sections", () => {
  assert.equal(washVarForSection("needs"), "--beam-wash");
  for (const sec of ["working", "unread", "seen", "snoozed", "settled", "archived", undefined, ""]) {
    assert.equal(washVarForSection(sec), "--select", `section ${String(sec)} must not flash amber`);
  }
});

test("composer send preserves text typed or edited during the send round-trip (U26)", () => {
  // Normal send: nothing typed in flight -> clears completely.
  assert.equal(remainingAfterSend("Hello", "Hello"), "");
  // User kept typing while send was in flight -> only the sent prefix is removed.
  assert.equal(remainingAfterSend("Hello next message", "Hello"), " next message");
  // Attachment-only send while user started typing -> preserves all typed text.
  assert.equal(remainingAfterSend("follow-up note", ""), "follow-up note");
  // User edited/replaced the field while send was in flight -> preserves their new text.
  assert.equal(remainingAfterSend("Actually wait", "Hello"), "Actually wait");
});

test("decision in-flight key guard deduplicates concurrent answers and releases on settle or error", async () => {
  const snapshots: string[][] = [];
  const guard = createKeyGuard((active) => snapshots.push([...active]));
  let calls = 0;
  let finishA!: (v: boolean) => void;

  const p1 = guard.run(
    "d_1",
    () => {
      calls++;
      return new Promise<boolean>((r) => {
        finishA = r;
      });
    },
    false,
  );
  // Rapid second press on the same decision is dropped synchronously.
  const p2 = guard.run("d_1", async () => {
    calls++;
    return true;
  }, false);

  assert.equal(calls, 1);
  assert.equal(guard.busy("d_1"), true);
  assert.equal(guard.busy("d_2"), false);
  assert.equal(await p2, false);

  // A different decision id is not blocked.
  const other = await guard.run("d_2", async () => {
    calls++;
    return true;
  }, false);
  assert.equal(other, true);
  assert.equal(calls, 2);

  finishA(true);
  assert.equal(await p1, true);
  assert.equal(guard.busy("d_1"), false);
  assert.deepEqual(snapshots.at(-1), []);

  // Releases cleanly on rejection so the user can retry.
  await assert.rejects(
    guard.run("d_1", async () => {
      throw new Error("network");
    }, false),
    /network/,
  );
  assert.equal(guard.busy("d_1"), false);
  assert.equal(await guard.run("d_1", async () => true, false), true);
});

test("isCommandBusy matches exact thread commands and any-thread queries", () => {
  const busy = new Set(["thread.settle:t_1", "thread.retry:t_2"]);
  assert.equal(isCommandBusy(busy, "thread.settle", "t_1"), true);
  assert.equal(isCommandBusy(busy, "thread.settle", "t_2"), false);
  assert.equal(isCommandBusy(busy, "thread.settle"), true);
  assert.equal(isCommandBusy(busy, "thread.pin"), false);
});

test("navTransition clears document.documentElement.dataset.nav once finished", async () => {
  const prevDoc = globalThis.document;
  const prevMM = globalThis.matchMedia;
  const dataset: Record<string, string | undefined> = {};
  let finish!: () => void;
  let updated = 0;
  globalThis.matchMedia = (() => ({ matches: false })) as unknown as typeof matchMedia;
  globalThis.document = {
    documentElement: { dataset },
    startViewTransition(cb: () => Promise<void> | void) {
      void cb();
      return {
        ready: Promise.resolve(),
        updateCallbackDone: Promise.resolve(),
        finished: new Promise<void>((r) => {
          finish = r;
        }),
      };
    },
  } as unknown as Document;
  try {
    navTransition("fwd", () => updated++);
    assert.equal(updated, 1);
    assert.equal(dataset.nav, "fwd");
    finish();
    await new Promise((r) => setTimeout(r, 0));
    assert.equal("nav" in dataset, false, "dataset.nav is cleared after view transition finishes");
  } finally {
    globalThis.document = prevDoc;
    globalThis.matchMedia = prevMM;
  }
});
