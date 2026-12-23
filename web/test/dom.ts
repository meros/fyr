// A small DOM for render tests: enough of Node, Element, Text and document for Preact to mount a component, run its
// hooks (act from preact/test-utils flushes them) and let a test read what it rendered with a CSS-like selector.
// It has no layout: sizes are 0 and getBoundingClientRect is an empty box. A test that needs layout belongs in
// test/layout.e2e.mjs, which runs a real browser.
import { h, render, type ComponentChild } from "preact";
import { act } from "preact/test-utils";
import { DESKTOP, FrontContext, PHONE } from "../src/app/front.ts";

type Listener = (e: FakeEvent) => void;

export class FakeEvent {
  type: string;
  bubbles: boolean;
  defaultPrevented = false;
  propagationStopped = false;
  target: FakeNode | null = null;
  currentTarget: FakeNode | null = null;
  key?: string;
  constructor(type: string, init: { bubbles?: boolean; key?: string } & Record<string, unknown> = {}) {
    this.type = type;
    this.bubbles = init.bubbles ?? true;
    Object.assign(this, init);
  }
  preventDefault() {
    this.defaultPrevented = true;
  }
  stopPropagation() {
    this.propagationStopped = true;
  }
  stopImmediatePropagation() {
    this.propagationStopped = true;
  }
}

export class FakeNode {
  nodeType: number;
  nodeName: string;
  parentNode: FakeElement | null = null;
  childNodes: FakeNode[] = [];
  ownerDocument: FakeDocument;
  private listeners = new Map<string, Set<Listener>>();
  constructor(doc: FakeDocument, nodeType: number, nodeName: string) {
    this.ownerDocument = doc;
    this.nodeType = nodeType;
    this.nodeName = nodeName;
  }
  get parentElement() {
    return this.parentNode;
  }
  get firstChild() {
    return this.childNodes[0] ?? null;
  }
  get lastChild() {
    return this.childNodes[this.childNodes.length - 1] ?? null;
  }
  get nextSibling(): FakeNode | null {
    const p = this.parentNode;
    if (!p) return null;
    return p.childNodes[p.childNodes.indexOf(this) + 1] ?? null;
  }
  get previousSibling(): FakeNode | null {
    const p = this.parentNode;
    if (!p) return null;
    return p.childNodes[p.childNodes.indexOf(this) - 1] ?? null;
  }
  get isConnected(): boolean {
    let n: FakeNode | null = this;
    while (n) {
      if (n === this.ownerDocument.documentElement) return true;
      n = n.parentNode;
    }
    return false;
  }
  get textContent(): string {
    return this.childNodes.map((c) => c.textContent).join("");
  }
  set textContent(v: string) {
    for (const c of this.childNodes) c.parentNode = null;
    this.childNodes = [];
    if (v) this.appendChild(this.ownerDocument.createTextNode(v));
  }
  insertBefore<T extends FakeNode>(child: T, before: FakeNode | null): T {
    child.remove();
    const i = before ? this.childNodes.indexOf(before) : -1;
    if (i < 0) this.childNodes.push(child);
    else this.childNodes.splice(i, 0, child);
    child.parentNode = this as unknown as FakeElement;
    return child;
  }
  appendChild<T extends FakeNode>(child: T): T {
    return this.insertBefore(child, null);
  }
  removeChild<T extends FakeNode>(child: T): T {
    const i = this.childNodes.indexOf(child);
    if (i >= 0) this.childNodes.splice(i, 1);
    child.parentNode = null;
    return child;
  }
  remove() {
    this.parentNode?.removeChild(this);
  }
  contains(n: FakeNode | null): boolean {
    for (let c = n; c; c = c.parentNode) if (c === this) return true;
    return false;
  }
  addEventListener(type: string, fn: Listener) {
    if (!fn) return;
    let s = this.listeners.get(type);
    if (!s) this.listeners.set(type, (s = new Set()));
    s.add(fn);
  }
  removeEventListener(type: string, fn: Listener) {
    this.listeners.get(type)?.delete(fn);
  }
  dispatchEvent(e: FakeEvent): boolean {
    e.target ??= this;
    for (let n: FakeNode | null = this; n; n = e.bubbles ? n.parentNode : null) {
      e.currentTarget = n;
      for (const fn of [...(n.listeners.get(e.type) ?? [])]) fn.call(n, e);
      if (e.propagationStopped) break;
    }
    return !e.defaultPrevented;
  }
}

export class FakeText extends FakeNode {
  private value = "";
  constructor(doc: FakeDocument, data: string) {
    super(doc, 3, "#text");
    this.data = data;
  }
  get data(): string {
    return this.value;
  }
  set data(v: unknown) {
    this.value = String(v);
  }
  get nodeValue() {
    return this.data;
  }
  set nodeValue(v: string) {
    this.data = v;
  }
  override get textContent() {
    return this.data;
  }
  override set textContent(v: string) {
    this.data = v;
  }
}

type Style = Record<string, string> & { setProperty(k: string, v: string): void; removeProperty(k: string): void; getPropertyValue(k: string): string; cssText: string };

function makeStyle(): Style {
  const props: Record<string, string> = {};
  const target = {
    setProperty(k: string, v: string) {
      props[k] = String(v);
    },
    removeProperty(k: string) {
      delete props[k];
    },
    getPropertyValue(k: string) {
      return props[k] ?? "";
    },
  };
  return new Proxy(target, {
    get(t, k) {
      if (k in t) return t[k as keyof typeof t];
      if (k === "cssText")
        return Object.entries(props)
          .map(([a, b]) => `${a}: ${b}`)
          .join("; ");
      return typeof k === "string" ? (props[k] ?? "") : undefined;
    },
    set(_t, k, v) {
      if (typeof k !== "string") return true;
      if (k === "cssText") {
        for (const p of Object.keys(props)) delete props[p];
        for (const decl of String(v).split(";")) {
          const i = decl.indexOf(":");
          if (i > 0) props[decl.slice(0, i).trim()] = decl.slice(i + 1).trim();
        }
      } else if (v === "" || v == null) delete props[k];
      else props[k] = String(v);
      return true;
    },
    has(t, k) {
      return k in t || k === "cssText" || (typeof k === "string" && k in props);
    },
  }) as unknown as Style;
}

export class FakeElement extends FakeNode {
  localName: string;
  tagName: string;
  namespaceURI: string;
  attrs = new Map<string, string>();
  style: Style = makeStyle();
  /** HTML set through dangerouslySetInnerHTML: kept as text, not parsed. */
  rawHTML: string | null = null;
  // Properties Preact sets directly (prop in dom) rather than as attributes.
  value = "";
  checked = false;
  disabled = false;
  scrollTop = 0;
  scrollLeft = 0;
  clientWidth = 0;
  clientHeight = 0;
  scrollWidth = 0;
  scrollHeight = 0;
  offsetWidth = 0;
  offsetHeight = 0;
  constructor(doc: FakeDocument, name: string, ns = "http://www.w3.org/1999/xhtml") {
    super(doc, 1, name.toUpperCase());
    this.localName = name.toLowerCase();
    this.tagName = name.toUpperCase();
    this.namespaceURI = ns;
  }
  get attributes() {
    return [...this.attrs].map(([name, value]) => ({ name, value }));
  }
  get children(): FakeElement[] {
    return this.childNodes.filter((c): c is FakeElement => c instanceof FakeElement);
  }
  get firstElementChild() {
    return this.children[0] ?? null;
  }
  get innerHTML(): string {
    return this.rawHTML ?? this.childNodes.map(serialize).join("");
  }
  set innerHTML(v: string) {
    this.textContent = "";
    this.rawHTML = v || null;
  }
  override get textContent(): string {
    return this.rawHTML != null ? this.rawHTML.replace(/<[^>]*>/g, "") : super.textContent;
  }
  override set textContent(v: string) {
    this.rawHTML = null;
    super.textContent = v;
  }
  get className() {
    return this.getAttribute("class") ?? "";
  }
  set className(v: string) {
    this.setAttribute("class", v);
  }
  get id() {
    return this.getAttribute("id") ?? "";
  }
  get classList() {
    const el = this;
    const list = () => el.className.split(/\s+/).filter(Boolean);
    return {
      contains: (c: string) => list().includes(c),
      add: (...cs: string[]) => el.setAttribute("class", [...new Set([...list(), ...cs])].join(" ")),
      remove: (...cs: string[]) => el.setAttribute("class", list().filter((x) => !cs.includes(x)).join(" ")),
      toggle: (c: string, on?: boolean) => {
        const has = list().includes(c);
        const want = on ?? !has;
        if (want && !has) el.setAttribute("class", [...list(), c].join(" "));
        if (!want && has) el.setAttribute("class", list().filter((x) => x !== c).join(" "));
        return want;
      },
    };
  }
  get dataset(): Record<string, string> {
    const out: Record<string, string> = {};
    for (const [k, v] of this.attrs) if (k.startsWith("data-")) out[k.slice(5).replace(/-([a-z])/g, (_m, c: string) => c.toUpperCase())] = v;
    return out;
  }
  setAttribute(k: string, v: unknown) {
    this.attrs.set(k, String(v));
  }
  getAttribute(k: string): string | null {
    return this.attrs.get(k) ?? null;
  }
  hasAttribute(k: string) {
    return this.attrs.has(k);
  }
  removeAttribute(k: string) {
    this.attrs.delete(k);
  }
  setAttributeNS(_ns: string | null, k: string, v: unknown) {
    this.setAttribute(k, v);
  }
  removeAttributeNS(_ns: string | null, k: string) {
    this.removeAttribute(k);
  }
  focus() {
    this.ownerDocument.activeElement = this;
  }
  blur() {
    if (this.ownerDocument.activeElement === this) this.ownerDocument.activeElement = this.ownerDocument.body;
  }
  click() {
    this.dispatchEvent(new FakeEvent("click"));
  }
  scrollIntoView() {}
  scrollTo() {}
  scrollBy() {}
  getAnimations() {
    return [];
  }
  getBoundingClientRect() {
    return { x: 0, y: 0, left: 0, top: 0, right: 0, bottom: 0, width: 0, height: 0, toJSON: () => ({}) };
  }
  getClientRects() {
    return [];
  }
  matches(sel: string): boolean {
    return selectorMatches(this, sel);
  }
  closest(sel: string): FakeElement | null {
    for (let n: FakeElement | null = this; n; n = n.parentNode) if (n instanceof FakeElement && n.matches(sel)) return n;
    return null;
  }
  querySelectorAll(sel: string): FakeElement[] {
    const out: FakeElement[] = [];
    const walk = (n: FakeNode) => {
      for (const c of n.childNodes) {
        if (c instanceof FakeElement) {
          if (selectorMatches(c, sel, this)) out.push(c);
          walk(c);
        }
      }
    };
    walk(this);
    return out;
  }
  querySelector(sel: string): FakeElement | null {
    return this.querySelectorAll(sel)[0] ?? null;
  }
  /** The text a reader sees, with runs of white space folded. */
  get text(): string {
    return this.textContent.replace(/\s+/g, " ").trim();
  }
  get outerHTML(): string {
    return serialize(this);
  }
}

export class FakeDocument extends FakeNode {
  documentElement: FakeElement;
  head: FakeElement;
  body: FakeElement;
  activeElement: FakeElement;
  visibilityState = "visible";
  hidden = false;
  constructor() {
    super(undefined as unknown as FakeDocument, 9, "#document");
    this.ownerDocument = this;
    this.documentElement = new FakeElement(this, "html");
    this.head = new FakeElement(this, "head");
    this.body = new FakeElement(this, "body");
    this.documentElement.parentNode = this as unknown as FakeElement;
    this.childNodes = [this.documentElement];
    this.documentElement.appendChild(this.head);
    this.documentElement.appendChild(this.body);
    this.activeElement = this.body;
  }
  createElement(name: string) {
    return new FakeElement(this, name);
  }
  createElementNS(ns: string, name: string) {
    const el = new FakeElement(this, name, ns);
    el.tagName = name;
    el.nodeName = name;
    return el;
  }
  createTextNode(data: string) {
    return new FakeText(this, data);
  }
  createComment(data: string) {
    const n = new FakeText(this, "");
    n.nodeType = 8;
    n.nodeName = "#comment";
    void data;
    return n;
  }
  querySelectorAll(sel: string) {
    return this.documentElement.querySelectorAll(sel);
  }
  querySelector(sel: string) {
    return this.documentElement.querySelector(sel);
  }
  getElementById(id: string) {
    return this.documentElement.querySelector(`[id="${id}"]`);
  }
  hasFocus() {
    return true;
  }
}

const VOID = new Set(["area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "source", "track", "wbr"]);
const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

function serialize(n: FakeNode): string {
  if (n instanceof FakeText) return n.nodeType === 3 ? esc(n.data) : "";
  if (!(n instanceof FakeElement)) return "";
  const attrs = [...n.attrs].map(([k, v]) => ` ${k}="${esc(v).replace(/"/g, "&quot;")}"`).join("");
  const style = n.style.cssText ? ` style="${n.style.cssText}"` : "";
  const open = `<${n.localName}${attrs}${style}>`;
  if (VOID.has(n.localName)) return open;
  return `${open}${n.innerHTML}</${n.localName}>`;
}

// ---- selectors: a compound of tag, #id, .class and [attr], [attr=v], [attr~=v], [attr^=v], [attr*=v], [attr$=v],
// :not(compound), :hover (never matches), joined by a descendant space or a child >. A list with commas matches any of its parts.

type Compound = { tag?: string; id?: string; classes: string[]; attrs: { name: string; op?: string; value?: string }[]; not: Compound[]; scope?: boolean; never?: boolean };

function parseCompound(s: string): Compound {
  const c: Compound = { classes: [], attrs: [], not: [] };
  let i = 0;
  const ident = () => {
    const m = /^[\w-]+/.exec(s.slice(i));
    if (!m) throw new Error(`dom.ts: cannot read selector ${JSON.stringify(s)} at ${i}`);
    i += m[0].length;
    return m[0];
  };
  if (s[i] === "*") i++;
  else if (/[\w]/.test(s[i] ?? "")) c.tag = ident().toLowerCase();
  while (i < s.length) {
    const ch = s[i];
    if (ch === ".") {
      i++;
      c.classes.push(ident());
    } else if (ch === "#") {
      i++;
      c.id = ident();
    } else if (ch === "[") {
      const end = s.indexOf("]", i);
      const body = s.slice(i + 1, end);
      i = end + 1;
      const m = /^([\w-]+)\s*(?:([~^$*|]?=)\s*(?:"([^"]*)"|'([^']*)'|([^\]]*)))?$/.exec(body.trim());
      if (!m) throw new Error(`dom.ts: cannot read attribute selector [${body}]`);
      c.attrs.push({ name: m[1], op: m[2], value: m[3] ?? m[4] ?? m[5] });
    } else if (s.startsWith(":scope", i)) {
      // :scope is the element querySelector was called on (only as the first step, as in `:scope > .on`)
      c.scope = true;
      i += 6;
    } else if (s.startsWith(":hover", i)) {
      // a fake document has no pointer: nothing is hovered
      c.never = true;
      i += 6;
    } else if (s.startsWith(":not(", i)) {
      let depth = 0;
      let j = i + 4;
      for (; j < s.length; j++) {
        if (s[j] === "(") depth++;
        else if (s[j] === ")" && --depth === 0) break;
      }
      c.not.push(parseCompound(s.slice(i + 5, j)));
      i = j + 1;
    } else throw new Error(`dom.ts: unsupported selector ${JSON.stringify(s)} at ${i}`);
  }
  return c;
}

function compoundMatches(el: FakeElement, c: Compound): boolean {
  if (c.never) return false;
  if (c.tag && el.localName !== c.tag) return false;
  if (c.id && el.getAttribute("id") !== c.id) return false;
  if (c.classes.length) {
    const have = el.className.split(/\s+/);
    if (!c.classes.every((x) => have.includes(x))) return false;
  }
  for (const a of c.attrs) {
    const v = el.getAttribute(a.name);
    if (v == null) return false;
    if (!a.op) continue;
    const want = a.value ?? "";
    const ok =
      a.op === "=" ? v === want : a.op === "~=" ? v.split(/\s+/).includes(want) : a.op === "^=" ? v.startsWith(want) : a.op === "$=" ? v.endsWith(want) : a.op === "*=" ? v.includes(want) : v === want || v.startsWith(want + "-");
    if (!ok) return false;
  }
  return c.not.every((n) => !compoundMatches(el, n));
}

function splitTop(s: string, sep: string): string[] {
  const out: string[] = [];
  let depth = 0;
  let quote = "";
  let cur = "";
  for (const ch of s) {
    if (quote) {
      if (ch === quote) quote = "";
    } else if (ch === '"' || ch === "'") quote = ch;
    else if (ch === "(" || ch === "[") depth++;
    else if (ch === ")" || ch === "]") depth--;
    else if (depth === 0 && ch === sep) {
      out.push(cur);
      cur = "";
      continue;
    }
    cur += ch;
  }
  out.push(cur);
  return out;
}

function selectorMatches(el: FakeElement, sel: string, scope?: FakeElement): boolean {
  return splitTop(sel, ",").some((part) => {
    const tokens = splitTop(part.trim().replace(/\s*>\s*/g, " > "), " ").filter(Boolean);
    const steps: { c: Compound; child: boolean }[] = [];
    let child = false;
    for (const t of tokens) {
      if (t === ">") child = true;
      else {
        steps.push({ c: parseCompound(t), child });
        child = false;
      }
    }
    const at = (n: FakeElement | null, k: number): boolean => {
      if (steps[k].c.scope) return !!n && n === scope;
      if (!n || !compoundMatches(n, steps[k].c)) return false;
      if (k === 0) return !scope || (scope !== n && scope.contains(n));
      const up = (x: FakeElement | null) => (x && (x !== scope || steps[k - 1].c.scope) && x instanceof FakeElement ? x : null);
      if (steps[k].child) return at(up(n.parentNode), k - 1);
      for (let p = up(n.parentNode); p; p = up(p.parentNode)) if (at(p, k - 1)) return true;
      return false;
    };
    return at(el, steps.length - 1);
  });
}

// ---- globals

function memoryStorage() {
  const m = new Map<string, string>();
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, String(v)),
    removeItem: (k: string) => void m.delete(k),
    clear: () => m.clear(),
    key: (i: number) => [...m.keys()][i] ?? null,
    get length() {
      return m.size;
    },
  };
}

class NoopObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
  takeRecords() {
    return [];
  }
}

export type DomOptions = {
  width?: number;
  height?: number;
  touch?: boolean;
  hover?: boolean;
  /** the front the tree is drawn on: mount wraps it in FrontContext's provider (PHONE or DESKTOP); none leaves the
   *  context's default, the desktop */
  front?: "phone" | "desktop";
};

/** Puts a fresh document, window and the browser globals components touch on globalThis, and returns a function that
 *  puts back what was there. `touch` and `hover` answer the media queries `(pointer: coarse)` and `(hover: hover)`. */
export function installDom(o: DomOptions = {}): { document: FakeDocument; restore: () => void } {
  const doc = new FakeDocument();
  const width = o.width ?? 1280;
  const height = o.height ?? 800;
  const winTarget = new FakeNode(doc, 0, "#window");
  const media = (q: string) => {
    let matches = false;
    if (/pointer:\s*coarse/.test(q)) matches = !!o.touch;
    else if (/pointer:\s*fine/.test(q)) matches = !o.touch;
    else if (/hover:\s*hover/.test(q)) matches = o.hover ?? !o.touch;
    else if (/hover:\s*none/.test(q)) matches = !(o.hover ?? !o.touch);
    else {
      const max = /max-width:\s*(\d+)px/.exec(q);
      const min = /min-width:\s*(\d+)px/.exec(q);
      matches = (!max || width <= Number(max[1])) && (!min || width >= Number(min[1]));
    }
    return { matches, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} };
  };
  const win = {
    document: doc,
    innerWidth: width,
    innerHeight: height,
    devicePixelRatio: 1,
    visualViewport: undefined,
    location: { href: "http://127.0.0.1/", origin: "http://127.0.0.1", pathname: "/", search: "", hash: "", host: "127.0.0.1", hostname: "127.0.0.1", protocol: "http:" },
    history: { state: null, pushState() {}, replaceState() {}, back() {}, forward() {}, go() {} },
    matchMedia: media,
    addEventListener: winTarget.addEventListener.bind(winTarget),
    removeEventListener: winTarget.removeEventListener.bind(winTarget),
    dispatchEvent: winTarget.dispatchEvent.bind(winTarget),
    getComputedStyle: () => ({ getPropertyValue: () => "" }),
    getSelection: () => ({ toString: () => "", rangeCount: 0, removeAllRanges() {} }),
    scrollTo() {},
    requestAnimationFrame: (f: (t: number) => void) => setTimeout(() => f(Date.now()), 0) as unknown as number,
    cancelAnimationFrame: (id: number) => clearTimeout(id),
  };
  const globals: Record<string, unknown> = {
    document: doc,
    window: win,
    self: win,
    location: win.location,
    history: win.history,
    addEventListener: win.addEventListener,
    removeEventListener: win.removeEventListener,
    dispatchEvent: win.dispatchEvent,
    matchMedia: media,
    getComputedStyle: win.getComputedStyle,
    requestAnimationFrame: win.requestAnimationFrame,
    cancelAnimationFrame: win.cancelAnimationFrame,
    localStorage: memoryStorage(),
    sessionStorage: memoryStorage(),
    ResizeObserver: NoopObserver,
    MutationObserver: NoopObserver,
    IntersectionObserver: NoopObserver,
    Node: FakeNode,
    Element: FakeElement,
    HTMLElement: FakeElement,
    Text: FakeText,
    Event: FakeEvent,
    KeyboardEvent: FakeEvent,
    MouseEvent: FakeEvent,
    CustomEvent: FakeEvent,
  };
  const saved: [string, PropertyDescriptor | undefined][] = [];
  for (const [k, v] of Object.entries(globals)) {
    saved.push([k, Object.getOwnPropertyDescriptor(globalThis, k)]);
    Object.defineProperty(globalThis, k, { value: v, configurable: true, writable: true });
  }
  return {
    document: doc,
    restore() {
      for (const [k, d] of saved.reverse()) {
        if (d) Object.defineProperty(globalThis, k, d);
        else delete (globalThis as Record<string, unknown>)[k];
      }
    },
  };
}

export type Mounted = {
  root: FakeElement;
  document: FakeDocument;
  /** All elements under the root (portals in document.body too) that match. */
  all(sel: string): FakeElement[];
  /** The one element that matches; throws when none or several do. */
  one(sel: string): FakeElement;
  /** The first element that matches, or null. */
  find(sel: string): FakeElement | null;
  /** The visible text of everything rendered, white space folded. */
  text(): string;
  html(): string;
  /** Renders another tree into the same root (a prop change), effects flushed. */
  rerender(v: ComponentChild): void;
  /** Fires an event on an element (a selector or the element), effects flushed. */
  fire(target: string | FakeElement, type: string, init?: Record<string, unknown>): FakeEvent;
  unmount(): void;
};

/** Renders a tree into a fresh fake document with every effect run, for a test to read. Call unmount() (or use
 *  withMount) to put the globals back. `front` draws the tree (and every rerender) under that front's provider. */
export function mount(v: ComponentChild, o: DomOptions = {}): Mounted {
  const { document: doc, restore } = installDom(o);
  const root = doc.createElement("div");
  doc.body.appendChild(root);
  const front = o.front === "phone" ? PHONE : o.front === "desktop" ? DESKTOP : null;
  const draw = (x: ComponentChild) => act(() => render(front ? h(FrontContext.Provider, { value: front }, x) : x, root as unknown as Element));
  draw(v);
  const scope = () => doc.body;
  const m: Mounted = {
    root,
    document: doc,
    all: (sel) => scope().querySelectorAll(sel),
    one(sel) {
      const xs = scope().querySelectorAll(sel);
      if (xs.length !== 1) throw new Error(`expected one ${sel}, found ${xs.length} in ${m.html()}`);
      return xs[0];
    },
    find: (sel) => scope().querySelector(sel),
    text: () => scope().text,
    html: () => scope().innerHTML,
    rerender: draw,
    fire(target, type, init = {}) {
      const el = typeof target === "string" ? m.one(target) : target;
      const e = new FakeEvent(type, init);
      act(() => {
        el.dispatchEvent(e);
      });
      return e;
    },
    unmount() {
      act(() => render(null, root as unknown as Element));
      restore();
    },
  };
  return m;
}

/** Mounts, runs f, and always unmounts. */
export function withMount<T>(v: ComponentChild, f: (m: Mounted) => T, o: DomOptions = {}): T {
  const m = mount(v, o);
  try {
    return f(m);
  } finally {
    m.unmount();
  }
}
