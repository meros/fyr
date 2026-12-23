// Assistant markdown. Raw HTML in the source is escaped, links are limited to safe schemes,
// and images render as links (no remote fetches from the log).

import type { HostId } from "../../state/hostid.ts";
import { Marked, type Tokens } from "marked";
import { inlineAttachmentId } from "./previews.ts";
import { attachmentUrl } from "./attach.ts";
import { localUrl, pathRef } from "./filelinks.ts";
import { splitThreadRefs, threadHref } from "./threadlinks.ts";

// V0.38: a message renders once; a new event does not parse the old ones again.
const memo = new Map<string, string>();
// V0.54: the host of the thread being rendered; its attachments load from there (#41: through the Api's URLs).
let curHost: HostId | undefined;
let curUrl: (host: HostId | undefined, id: string) => string = attachmentUrl;
/** Nesting depth inside an outer markdown link, so inner text/codespan does not emit nested thread links. */
let inLink = 0;

/** The page's origin; tests set one. */
let originOverride: string | null = null;
export function setMarkdownOrigin(o: string | null): void {
  originOverride = o;
  memo.clear();
}
function mdOrigin(): string {
  return originOverride ?? (typeof location !== "undefined" ? location.origin : "http://localhost");
}

function escapeHtml(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]!);
}

function safeHref(href: string): string | null {
  const h = href.trim();
  if (/^(https?:|mailto:)/i.test(h)) return h;
  if (/^[a-z][a-z0-9+.-]*:/i.test(h)) return null; // javascript:, data:, file: ...
  return null; // a relative link is a file path or nothing (pathAttrs)
}

/** V0.message-links-files: the attributes of a file path in a thread's message. The path is only a candidate here:
 *  the conversation asks the thread's host which exist and turns those into links (file-view-ui.tsx). Without a host
 *  (a PR's text) no path is marked. */
function pathAttrs(s: string): string | null {
  if (!curHost) return null;
  let raw = s;
  try {
    raw = decodeURIComponent(s);
  } catch {
    /* not percent-encoded: as written */
  }
  const r = pathRef(raw);
  if (!r) return null;
  return ` class="md-path" data-path="${escapeHtml(r.path)}"${r.line ? ` data-line="${r.line}"` : ""}`;
}

/** V0.forwarded-ports: the attributes of a link to a server on the thread's host. The conversation points such a
 *  link at the front's forward (file-view-ui.tsx); as written it would open the reader's own machine. */
function localAttrs(href: string): string {
  const l = curHost ? localUrl(href) : null;
  return l ? ` class="md-local" data-port="${l.port}" data-rest="${escapeHtml(l.rest)}"` : "";
}

/** V0.message-links-threads: candidate thread ref attributes. The client checks ThreadTitlesContext and activates
 *  known threads with their human-readable title and an in-app link (thread-links-ui.tsx). */
function threadAttrs(id: string, keep = false): string {
  return ` class="md-thread" data-thread="${escapeHtml(id)}"${keep ? ' data-thread-keep="1"' : ""}`;
}

function plainLabel(html: string): string {
  return html
    .replace(/<[^>]*>/g, "")
    .replace(/&(?:amp|lt|gt|quot|#39);/g, (e) => ({ "&amp;": "&", "&lt;": "<", "&gt;": ">", "&quot;": '"', "&#39;": "'" })[e] ?? e)
    .trim();
}

function markTextThreads(s: string, alreadyEscaped: boolean): string {
  if (!s.includes("t_")) return alreadyEscaped ? s : escapeHtml(s);
  return splitThreadRefs(s)
    .map((p) => (p.kind === "thread" ? `<span${threadAttrs(p.raw, false)}>${escapeHtml(p.text)}</span>` : alreadyEscaped ? p.text : escapeHtml(p.text)))
    .join("");
}

const md = new Marked({
  gfm: true,
  breaks: false,
  renderer: {
    html({ text }: Tokens.HTML | Tokens.Tag) {
      return escapeHtml(text);
    },
    link({ href, title, tokens }: Tokens.Link) {
      inLink++;
      let inner: string;
      try {
        inner = this.parser.parseInline(tokens);
      } finally {
        inLink--;
      }
      const tid = threadHref(href, mdOrigin());
      const h = safeHref(href);
      if (tid) {
        const lbl = plainLabel(inner);
        const isRaw = !lbl || lbl === tid || lbl === href.trim() || threadHref(lbl, mdOrigin()) === tid;
        const attrs = threadAttrs(tid, !isRaw);
        if (h) {
          const t = title ? ` title="${escapeHtml(title)}"` : "";
          return `<a href="${escapeHtml(h)}"${t}${attrs} target="_blank" rel="noopener noreferrer">${inner}</a>`;
        }
        return `<span${attrs}>${inner}</span>`;
      }
      if (!h) {
        const file = pathAttrs(href);
        return file ? `<span${file}>${inner}</span>` : inner;
      }
      const t = title ? ` title="${escapeHtml(title)}"` : "";
      return `<a href="${escapeHtml(h)}"${t}${localAttrs(h)} target="_blank" rel="noopener noreferrer">${inner}</a>`;
    },
    codespan({ text }: Tokens.Codespan) {
      // V0.message-links-files, V0.message-links-threads: a thread id renders as its linked title, a URL written as code
      // is still a link, and a file path is marked as one.
      const code = `<code>${escapeHtml(text)}</code>`;
      if (inLink > 0) return code;
      const trimmed = text.trim();
      const url = /^https?:\/\/[^\s<>"'`]+$/i.test(trimmed) ? trimmed : null;
      const tid = threadHref(trimmed, mdOrigin());
      if (tid) {
        if (url) return `<a href="${escapeHtml(url)}"${threadAttrs(tid, false)} target="_blank" rel="noopener noreferrer">${code}</a>`;
        return `<code${threadAttrs(tid, false)}>${escapeHtml(text)}</code>`;
      }
      if (url) return `<a href="${escapeHtml(url)}"${localAttrs(url)} target="_blank" rel="noopener noreferrer">${code}</a>`;
      const file = pathAttrs(text);
      return file ? `<code${file}>${escapeHtml(text)}</code>` : code;
    },
    text(token: Tokens.Text | Tokens.Escape) {
      if ("tokens" in token && token.tokens) return this.parser.parseInline(token.tokens);
      const escaped = "escaped" in token && token.escaped === true;
      if (inLink > 0) return escaped ? token.text : escapeHtml(token.text);
      return markTextThreads(token.text, escaped);
    },
    table(token: Tokens.Table) {
      // V0.35: every cell names its column, so a narrow screen shows each row as a card.
      const label = (c: Tokens.TableCell) => escapeHtml(c.text.replace(/[`*_~]/g, "").trim());
      const align = (c: Tokens.TableCell) => (c.align ? ` style="text-align:${c.align}"` : "");
      const head = token.header.map((c) => `<th${align(c)}>${this.parser.parseInline(c.tokens)}</th>`).join("");
      const body = token.rows
        .map((r) => `<tr>${r.map((c, i) => `<td data-label="${label(token.header[i] ?? c)}"${align(c)}>${this.parser.parseInline(c.tokens)}</td>`).join("")}</tr>`)
        .join("");
      return `<div class="tblw"><table><thead><tr>${head}</tr></thead><tbody>${body}</tbody></table></div>`;
    },
    code({ text, lang }: Tokens.Code) {
      // V0.34: each code block has its own Copy button (the click is handled in the conversation).
      const cls = lang ? ` class="language-${escapeHtml(lang.split(/\s/)[0])}"` : "";
      return `<div class="codeb"><button type="button" class="cpy" data-cpy aria-label="Copy code">Copy</button><pre><code${cls}>${escapeHtml(text)}\n</code></pre></div>`;
    },
    image({ href, text }: Tokens.Image) {
      // A same-origin attachment renders inline (V0.19); every other image stays a link.
      const id = inlineAttachmentId(href, mdOrigin());
      if (id && curHost) return `<img class="md-img" src="${escapeHtml(curUrl(curHost, id))}" alt="${escapeHtml(text || "")}" loading="lazy">`;
      const h = safeHref(href);
      const label = escapeHtml(text || "image");
      return h ? `<a href="${escapeHtml(h)}" target="_blank" rel="noopener noreferrer">[${label}]</a>` : `[${label}]`;
    },
  },
});

/** V0.longtask-work: counts of the main thread's work units (a markdown parse, a store flush), read by the layout test
 *  in place of a wall-time budget: the count does not depend on how busy the machine is. */
export function workCount(k: "mdParses" | "flushes"): void {
  const w = ((globalThis as { __fyrWork?: Record<string, number> }).__fyrWork ??= {});
  w[k] = (w[k] ?? 0) + 1;
}

export function renderMarkdown(src: string, host?: HostId, urlFor: (host: HostId | undefined, id: string) => string = attachmentUrl): string {
  if (urlFor !== curUrl) {
    // Another Api's URLs: what is cached points elsewhere.
    curUrl = urlFor;
    memo.clear();
  }
  const key = host ? `${host}\u0000${src}` : src;
  const hit = memo.get(key);
  if (hit !== undefined) {
    memo.delete(key); // keep recently used entries last
    memo.set(key, hit);
    return hit;
  }
  curHost = host;
  inLink = 0;
  workCount("mdParses");
  let html: string;
  try {
    html = md.parse(src, { async: false }) as string;
  } finally {
    curHost = undefined;
    inLink = 0;
  }
  memo.set(key, html);
  if (memo.size > 600) memo.delete(memo.keys().next().value as string);
  return html;
}
