// V0.send-once: one written message goes to the host once, whatever puts its text back in the field after the send:
// the phone's keyboard, a composer that was replaced while the send was under way. The real composer over the real
// useThreadCommands; only the host is a stub.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { act } from "preact/test-utils";
import type { Api } from "../src/api/contract.ts";
import { ApiContext } from "../src/api/api-context.ts";
import { useThreadCommands } from "../src/state/commands.ts";
import { Composer, PhoneComposer } from "../src/features/thread/composer.tsx";
import { remainingAfterSend } from "../src/features/thread/compose.ts";
import { thread } from "./helpers.ts";
import { mount, type FakeElement, type Mounted } from "./dom.ts";
import { fakeApi } from "./phone-props.ts";

const TEXT = "Status? Eta?";

/** A thread screen on one front; `key` is the composer's, so another key replaces it as a tab or screen change does. */
function screen(front: "phone" | "desktop", id: string) {
  const sent: string[] = [];
  const answers: (() => void)[] = [];
  const api = fakeApi([], {
    command: ((_host: string, action: string, _id: string, args: { text: string }) => {
      assert.equal(action, "thread.send");
      sent.push(args.text);
      return new Promise((r) => answers.push(() => r({ ok: true })));
    }) as unknown as Api["command"],
  });
  const t = thread(id, "waiting", "working");
  const App = (p: { k: string }) => {
    const cmds = useThreadCommands({ undoMs: 5000, hostIdOf: () => "TEST-H1" as never });
    const props = { key: p.k, t, now: Date.now(), onSend: (a: { text: string }) => cmds.send(t.id, a), onRestart() {} };
    return front === "phone" ? h(PhoneComposer, { ...props, onStop() {} }) : h(Composer, { ...props, answer: null, onInterrupt() {} });
  };
  const draw = (k: string) => h(ApiContext.Provider, { value: api }, h(App, { k }));
  const m: Mounted = mount(draw("a"), front === "phone" ? { touch: true, width: 390, front } : { front });
  const field = () => m.one("textarea") as FakeElement & { value: string };
  return {
    sent,
    value: () => field().value,
    write(text: string) {
      field().value = text;
      m.fire(field(), "input");
    },
    press: () => m.fire(front === "phone" ? ".m-send" : ".btn.p", "click"),
    /** The host takes what was sent; resolves when the composer has dealt with it. */
    answer: () =>
      act(async () => {
        answers.splice(0).forEach((f) => f());
        await new Promise((r) => setImmediate(r)); // after every promise the answer settles
      }),
    replaceComposer: () => m.rerender(draw("b")),
    unmount: () => m.unmount(),
  };
}

for (const front of ["phone", "desktop"] as const) {
  test(`${front}: text the keyboard writes back after a send is not sent again by a second press`, async () => {
    const s = screen(front, `t_back_${front}`);
    try {
      s.write(TEXT);
      s.press();
      await s.answer();
      assert.equal(s.value(), "");
      s.write(TEXT); // the keyboard commits the words it still held
      s.press();
      await s.answer();
      assert.deepEqual(s.sent, [TEXT]);
      assert.equal(s.value(), "", "the repeat leaves the field too");
      s.write("And the other one?");
      s.press();
      await s.answer();
      assert.deepEqual(s.sent, [TEXT, "And the other one?"], "another message goes out at once");
    } finally {
      s.unmount();
    }
  });

  test(`${front}: a composer replaced while a send is under way is emptied by it`, async () => {
    const s = screen(front, `t_swap_${front}`);
    try {
      s.write(TEXT);
      s.press();
      s.replaceComposer();
      assert.equal(s.value(), TEXT, "the draft stays until the host has the message");
      await s.answer();
      assert.equal(s.value(), "");
    } finally {
      s.unmount();
    }
  });
}

test("what the owner writes in the new composer while the old one's send is under way stays (U26)", async () => {
  const s = screen("phone", "t_swap_more");
  try {
    s.write(TEXT);
    s.press();
    s.replaceComposer();
    s.write(`${TEXT} And the tests?`);
    await s.answer();
    assert.equal(s.value(), " And the tests?");
  } finally {
    s.unmount();
  }
});

test("white space the keyboard adds or removes during a send does not keep the sent text in the field", () => {
  assert.equal(remainingAfterSend("Status? Eta?", "Status? Eta? "), "");
  assert.equal(remainingAfterSend("Status? Eta? ", "Status? Eta?"), "");
  assert.equal(remainingAfterSend("Status? Eta? Also", "Status? Eta?"), " Also");
});
