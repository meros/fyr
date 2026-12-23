// V0.pop-resize-unmount: a resize event arriving after Pop unmounts (ref.current === null)
// and before Preact's deferred passive useEffect cleanup removes the resize listener must not
// invoke `place` with null (which threw `Cannot read properties of null (reading 'offsetParent')`
// in placeToast).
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
  nextSibling: FakeNode | null;
  isConnected: boolean;
  dataset: Record<string, string>;
  offsetParent: null;
  style: {
    top?: string;
    left?: string;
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
  const node: FakeNode = {
    nodeType,
    tagName,
    data,
    parentNode: null,
    childNodes: [],
    get firstChild() {
      return this.childNodes[0] ?? null;
    },
    get nextSibling() {
      if (!this.parentNode) return null;
      const i = this.parentNode.childNodes.indexOf(this);
      return i >= 0 ? (this.parentNode.childNodes[i + 1] ?? null) : null;
    },
    isConnected: false,
    dataset: {},
    offsetParent: null,
    style: {
      get top() {
        return styleProps.top;
      },
      set top(v: string | undefined) {
        if (v === undefined) delete styleProps.top;
        else styleProps.top = v;
      },
      get left() {
        return styleProps.left;
      },
      set left(v: string | undefined) {
        if (v === undefined) delete styleProps.left;
        else styleProps.left = v;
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
      child.isConnected = this.isConnected;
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
      child.isConnected = false;
      return child;
    },
    remove() {
      this.parentNode?.removeChild(this);
    },
  };
  return node;
}

async function loadPopBundle() {
  const res = await build({
    stdin: {
      contents: `
        export { h, render, options } from "preact";
        export { Pop } from "./src/ui/motion-ui.tsx";
        export { placeToast } from "./src/app/toast-spot.ts";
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
    Pop: typeof import("../src/ui/motion-ui.tsx").Pop;
    placeToast: typeof import("../src/app/toast-spot.ts").placeToast;
  }>;
}

test("V0.pop-resize-unmount: resize firing between Pop unmount (ref cleared) and deferred useEffect cleanup does not call place(null)", async () => {
  const { h, render, options, Pop, placeToast } = await loadPopBundle();
  const g = globalThis as Record<string, unknown>;
  const saved = {
    document: Object.getOwnPropertyDescriptor(g, "document"),
    addEventListener: Object.getOwnPropertyDescriptor(g, "addEventListener"),
    removeEventListener: Object.getOwnPropertyDescriptor(g, "removeEventListener"),
    raf: options.requestAnimationFrame,
  };

  const listeners = new Map<string, Set<() => void>>();
  const pendingPaint: (() => void)[] = [];
  const flushPaint = () => {
    while (pendingPaint.length) pendingPaint.shift()!();
  };

  const fakeDoc = {
    createElement: (tag: string) => makeNode(1, tag.toUpperCase()),
    createElementNS: (_ns: string, tag: string) => makeNode(1, tag.toUpperCase()),
    createTextNode: (text: string) => makeNode(3, undefined, text),
    querySelector: () => null,
  };

  Object.defineProperty(g, "document", { value: fakeDoc, configurable: true, writable: true });
  Object.defineProperty(g, "addEventListener", {
    value: (type: string, fn: () => void) => {
      let set = listeners.get(type);
      if (!set) listeners.set(type, (set = new Set()));
      set.add(fn);
    },
    configurable: true,
    writable: true,
  });
  Object.defineProperty(g, "removeEventListener", {
    value: (type: string, fn: () => void) => {
      listeners.get(type)?.delete(fn);
    },
    configurable: true,
    writable: true,
  });
  options.requestAnimationFrame = (cb) => {
    pendingPaint.push(cb);
  };

  try {
    const root = makeNode(1, "DIV");
    root.isConnected = true;
    const placed: (HTMLElement | null)[] = [];
    const place = (el: HTMLElement) => {
      placed.push(el);
      placeToast(el, true);
    };

    render(h(Pop, { kind: "toast", class: "m-toast", place, placeKey: "t1", children: "Settled" }), root as unknown as Element);
    assert.equal(placed.length, 1, "useLayoutEffect places the mounted element once");
    assert.ok(placed[0] !== null);

    // Flush deferred passive useEffect so Pop registers its window resize listener.
    flushPaint();
    const resizeListeners = listeners.get("resize");
    assert.equal(resizeListeners?.size, 1, "Pop registered one resize listener");

    // While mounted, resize invokes place with the live element.
    for (const fn of resizeListeners!) fn();
    assert.equal(placed.length, 2, "resize while mounted calls place");

    // Unmount Pop: Preact synchronously clears ref.current = null and defers useEffect cleanup
    // until after paint. Do NOT flush pendingPaint yet so the resize listener is still attached.
    render(null, root as unknown as Element);
    assert.equal(resizeListeners?.size, 1, "passive useEffect cleanup is still pending");
    assert.ok(pendingPaint.length > 0, "cleanup is queued for after-paint flush");

    // A resize arriving in that window must neither throw in placeToast nor invoke place(null).
    assert.doesNotThrow(() => {
      for (const fn of resizeListeners!) fn();
    });
    assert.equal(placed.length, 2, "place is not called after unmount cleared ref.current");

    // Flushing after-paint cleanup removes the listener cleanly.
    flushPaint();
    assert.equal(resizeListeners?.size, 0, "cleanup removed the resize listener");
  } finally {
    options.requestAnimationFrame = saved.raf;
    for (const key of ["document", "addEventListener", "removeEventListener"] as const) {
      const desc = saved[key];
      if (desc) Object.defineProperty(g, key, desc);
      else delete g[key];
    }
  }
});
