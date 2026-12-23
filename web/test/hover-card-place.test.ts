// V0.popover-sync-place: when a HoverCard's content grows asynchronously (e.g. Provider quotas arriving
// inside the rail's host popover) or resizes without a DOM mutation (e.g. font/image load), HoverCard
// re-places immediately instead of deferring to requestAnimationFrame (which left the grown card
// overflowing the bottom of the viewport for a full frame).
import assert from "node:assert/strict";
import { dirname, join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { build } from "esbuild";

const webRoot = join(dirname(fileURLToPath(import.meta.url)), "..");

interface FakeNode {
  nodeType: number;
  tagName?: string;
  data?: string;
  parentNode: FakeNode | null;
  childNodes: FakeNode[];
  firstChild: FakeNode | null;
  firstElementChild: FakeNode | null;
  nextSibling: FakeNode | null;
  isConnected: boolean;
  dataset: Record<string, string>;
  offsetWidth: number;
  offsetHeight: number;
  clientHeight: number;
  scrollHeight: number;
  style: {
    left: string;
    top: string;
    maxHeight: string;
    visibility: string;
    setProperty(name: string, value: string): void;
    getPropertyValue(name: string): string;
    removeProperty(name: string): void;
  };
  setAttribute(k: string, v: string): void;
  removeAttribute(k: string): void;
  insertBefore(node: FakeNode, before: FakeNode | null): FakeNode;
  appendChild(node: FakeNode): FakeNode;
  removeChild(node: FakeNode): FakeNode;
  remove(): void;
}

function makeNode(nodeType: number, tagName?: string, data?: string): FakeNode {
  const styleProps: Record<string, string> = {};
  const attrs: Record<string, string> = {};
  const setConnected = (n: FakeNode, connected: boolean) => {
    n.isConnected = connected;
    for (const c of n.childNodes) setConnected(c, connected);
  };
  const node: FakeNode = {
    nodeType,
    tagName,
    data,
    parentNode: null,
    childNodes: [],
    get firstChild() {
      return this.childNodes[0] ?? null;
    },
    get firstElementChild() {
      return this.childNodes.find((c) => c.nodeType === 1) ?? null;
    },
    get nextSibling() {
      if (!this.parentNode) return null;
      const i = this.parentNode.childNodes.indexOf(this);
      return i >= 0 ? (this.parentNode.childNodes[i + 1] ?? null) : null;
    },
    isConnected: false,
    dataset: {},
    offsetWidth: 0,
    offsetHeight: 0,
    clientHeight: 0,
    scrollHeight: 0,
    style: {
      get left() {
        return styleProps.left ?? "";
      },
      set left(v: string) {
        styleProps.left = v;
      },
      get top() {
        return styleProps.top ?? "";
      },
      set top(v: string) {
        styleProps.top = v;
      },
      get maxHeight() {
        return styleProps.maxHeight ?? "";
      },
      set maxHeight(v: string) {
        styleProps.maxHeight = v;
      },
      get visibility() {
        return styleProps.visibility ?? "";
      },
      set visibility(v: string) {
        styleProps.visibility = v;
      },
      setProperty(name: string, value: string) {
        styleProps[name] = value;
      },
      getPropertyValue(name: string) {
        return styleProps[name] ?? "";
      },
      removeProperty(name: string) {
        delete styleProps[name];
      },
    },
    setAttribute(k: string, v: string) {
      attrs[k] = v;
    },
    removeAttribute(k: string) {
      delete attrs[k];
    },
    insertBefore(child: FakeNode, before: FakeNode | null) {
      if (child.parentNode) child.parentNode.removeChild(child);
      child.parentNode = this;
      setConnected(child, this.isConnected);
      const i = before ? this.childNodes.indexOf(before) : -1;
      if (i >= 0) this.childNodes.splice(i, 0, child);
      else this.childNodes.push(child);
      return child;
    },
    appendChild(child: FakeNode) {
      return this.insertBefore(child, null);
    },
    removeChild(child: FakeNode) {
      const i = this.childNodes.indexOf(child);
      if (i >= 0) this.childNodes.splice(i, 1);
      child.parentNode = null;
      setConnected(child, false);
      return child;
    },
    remove() {
      this.parentNode?.removeChild(this);
    },
  };
  return node;
}

async function loadHoverCardBundle() {
  const res = await build({
    stdin: {
      contents: `
        export { h, render, options } from "preact";
        export { HoverCard } from "./src/ui/card-ui.tsx";
      `,
      resolveDir: webRoot,
      loader: "ts",
    },
    bundle: true,
    write: false,
    format: "esm",
    target: "es2022",
    jsx: "automatic",
    jsxImportSource: "preact",
  });
  const code = res.outputFiles[0].text;
  return import(`data:text/javascript;base64,${Buffer.from(code).toString("base64")}`) as Promise<{
    h: typeof import("preact").h;
    render: typeof import("preact").render;
    options: typeof import("preact").options;
    HoverCard: typeof import("../src/ui/card-ui.tsx").HoverCard;
  }>;
}

test("V0.popover-sync-place: HoverCard re-places synchronously on MutationObserver and ResizeObserver without waiting for rAF", async () => {
  const { h, render, HoverCard } = await loadHoverCardBundle();
  const g = globalThis as Record<string, unknown>;
  const keys = ["document", "window", "MutationObserver", "ResizeObserver", "requestAnimationFrame", "cancelAnimationFrame"] as const;
  const saved = Object.fromEntries(keys.map((k) => [k, Object.getOwnPropertyDescriptor(g, k)]));

  const body = makeNode(1, "BODY");
  body.isConnected = true;
  const fakeDoc = {
    body,
    createElement: (tag: string) => makeNode(1, tag.toUpperCase()),
    createElementNS: (_ns: string, tag: string) => makeNode(1, tag.toUpperCase()),
    createTextNode: (text: string) => makeNode(3, undefined, text),
  };

  let rafCount = 0;
  let rafId = 0;
  const pendingRaf = new Map<number, () => void>();
  const fakeRaf = (cb: () => void) => {
    rafCount++;
    const id = ++rafId;
    pendingRaf.set(id, cb);
    return id;
  };
  const fakeCancelRaf = (id: number) => {
    pendingRaf.delete(id);
  };

  const moInstances: { cb: () => void; target: FakeNode | null; disconnected: boolean }[] = [];
  class FakeMutationObserver {
    entry: { cb: () => void; target: FakeNode | null; disconnected: boolean };
    constructor(cb: () => void) {
      this.entry = { cb, target: null, disconnected: false };
      moInstances.push(this.entry);
    }
    observe(target: FakeNode) {
      this.entry.target = target;
    }
    disconnect() {
      this.entry.disconnected = true;
    }
  }

  const roInstances: { cb: () => void; target: FakeNode | null; disconnected: boolean }[] = [];
  class FakeResizeObserver {
    entry: { cb: () => void; target: FakeNode | null; disconnected: boolean };
    constructor(cb: () => void) {
      this.entry = { cb, target: null, disconnected: false };
      roInstances.push(this.entry);
    }
    observe(target: FakeNode) {
      this.entry.target = target;
    }
    disconnect() {
      this.entry.disconnected = true;
    }
  }

  const fakeWin = {
    innerWidth: 1280,
    innerHeight: 800,
    visualViewport: undefined,
    matchMedia: () => ({ matches: true }),
    addEventListener: () => {},
    removeEventListener: () => {},
  };

  Object.defineProperty(g, "document", { value: fakeDoc, configurable: true, writable: true });
  Object.defineProperty(g, "window", { value: fakeWin, configurable: true, writable: true });
  Object.defineProperty(g, "MutationObserver", { value: FakeMutationObserver, configurable: true, writable: true });
  Object.defineProperty(g, "ResizeObserver", { value: FakeResizeObserver, configurable: true, writable: true });
  Object.defineProperty(g, "requestAnimationFrame", { value: fakeRaf, configurable: true, writable: true });
  Object.defineProperty(g, "cancelAnimationFrame", { value: fakeCancelRaf, configurable: true, writable: true });

  try {
    const root = makeNode(1, "DIV");
    root.isConnected = true;
    // Anchor matching .rail .rldr on 1280x800 (left=2, top=572, width=72, height=36).
    const anchor = { left: 2, top: 572, width: 72, height: 36, right: 74, bottom: 608, x: 2, y: 572, toJSON: () => ({}) } as DOMRect;

    // Intercept appendChild on body to seed initial layout metrics before useLayoutEffect runs.
    const origInsert = body.insertBefore.bind(body);
    const refs: { pop: FakeNode | null; box: FakeNode | null } = { pop: null, box: null };
    body.insertBefore = (child: FakeNode, before: FakeNode | null) => {
      const res = origInsert(child, before);
      if (child.tagName === "DIV") {
        refs.pop = child;
        refs.box = child.firstElementChild;
        refs.pop.offsetWidth = 380;
        refs.pop.offsetHeight = 707;
        if (refs.box) {
          refs.box.clientHeight = 705;
          refs.box.scrollHeight = 705;
        }
      }
      return res;
    };

    render(h(HoverCard, { at: () => anchor, place: "right", interactive: true, children: h("div", { class: "hpop" }, "load") }), root as unknown as Element);

    const { pop: popEl, box: boxEl } = refs;
    assert.ok(popEl && boxEl, "HoverCard portaled its outer and inner containers to document.body");
    assert.equal(popEl.style.left, "82px");
    assert.equal(popEl.style.top, "85px", "initial placement fits 707 px card within 800 - 8 = 792 px");
    assert.equal(boxEl.style.maxHeight, "782px");
    assert.equal(moInstances.length, 1);
    assert.equal(roInstances.length, 1);
    assert.equal(moInstances[0].target, boxEl.firstElementChild, "MutationObserver watches inner content, not el/box styles");
    assert.equal(roInstances[0].target, boxEl.firstElementChild);

    // 1. Async content arrives (e.g. Provider quotas grow the card by 50 px to 757 px):
    // MutationObserver fires in the microtask — HoverCard must move top to 35px immediately without scheduling rAF.
    boxEl.scrollHeight = 755;
    boxEl.clientHeight = 755;
    popEl.offsetHeight = 757;
    moInstances[0].cb();
    assert.equal(popEl.style.top, "35px", "MutationObserver re-places immediately so bottom stays at 35 + 757 = 792 <= 800");
    assert.equal(rafCount, 0, "did not defer content growth to requestAnimationFrame");

    // 2. Non-DOM size change (e.g. font/image load grows content by another 20 px to 777 px):
    // ResizeObserver fires before paint — HoverCard must move top to 15px immediately without scheduling rAF.
    boxEl.scrollHeight = 775;
    boxEl.clientHeight = 775;
    popEl.offsetHeight = 777;
    roInstances[0].cb();
    assert.equal(popEl.style.top, "15px", "ResizeObserver re-places before paint so bottom stays at 15 + 777 = 792 <= 800");
    assert.equal(rafCount, 0, "did not defer ResizeObserver growth to requestAnimationFrame");

    // 3. Unmount disconnects both observers and ignores late callbacks on a disconnected node.
    render(null, root as unknown as Element);
    assert.equal(moInstances[0].disconnected, true);
    assert.equal(roInstances[0].disconnected, true);
    assert.equal(popEl.isConnected, false);
    assert.doesNotThrow(() => {
      moInstances[0].cb();
      roInstances[0].cb();
    });
  } finally {
    for (const key of keys) {
      const desc = saved[key];
      if (desc) Object.defineProperty(g, key, desc);
      else delete g[key];
    }
  }
});
