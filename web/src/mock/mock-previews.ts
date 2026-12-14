// The previews' content (V0.19, V0.37, V0.47): drawn screenshots, an HTML chart, a WebGL page and the live view
// page, all without network. Loaded with the mock Api only.

import viewBridge from "../../viewbridge/bridge.html";
import zoomScript from "../../viewbridge/zoom.html";


/** `changed`: V0.merge-brief-compare's "after" of a shot: one row longer, the circle moved and a new button, so the
 *  compare viewer's diff has areas to find. */
function svgShot(w: number, h: number, label: string, dark = false, changed = false): string {
  const bg = dark ? "#0f1419" : "#f6f7f8";
  const bar = dark ? "#2a3a4a" : "#14212d";
  const line = dark ? "#26303a" : "#dde1e6";
  const rows = Array.from({ length: Math.min(40, Math.floor((h - 160) / 56)) }, (_, i) => `<rect x="${w * 0.06}" y="${150 + i * 56}" width="${w * (0.5 + ((i * 37) % 40) / 100) + (changed && i === 2 ? w * 0.12 : 0)}" height="14" rx="4" fill="${line}"/>`).join("");
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}"><rect width="${w}" height="${h}" fill="${bg}"/><rect width="${w}" height="${Math.min(110, h * 0.12)}" fill="${bar}"/><text x="${w * 0.06}" y="70" font-family="sans-serif" font-size="${Math.max(18, w / 40)}" fill="#f6f7f8">${label}</text>${rows}<circle cx="${w * (changed ? 0.74 : 0.7)}" cy="${h * 0.55}" r="${Math.min(w, h) * 0.12}" fill="#e8960f" opacity=".55"/>${changed ? `<rect x="${w * 0.06}" y="${h - 90}" width="${Math.max(120, w * 0.2)}" height="44" rx="8" fill="#3b6c9e"/>` : ""}</svg>`;
  return "data:image/svg+xml," + encodeURIComponent(svg);
}

const CHART_HTML = `<!doctype html><meta charset="utf-8"><style>
:root{color-scheme:light dark;--ink:#111820;--bar:#2f6fb0;--bg:#fff}
@media (prefers-color-scheme:dark){:root{--ink:#e8ecf0;--bar:#6fa8e8;--bg:#161d24}}
body{margin:0;padding:16px;font:13px/18px system-ui,sans-serif;color:var(--ink);background:var(--bg)}
.r{display:grid;grid-template-columns:130px 1fr 44px;gap:8px;align-items:center;height:28px}
.b{height:14px;border-radius:4px;background:var(--bar);width:0;transition:width .6s}
</style><h3 style="margin:0 0 10px">Test durations, src/map</h3><div id=c></div><p id=n></p><script>
const d=[["lasso.test.ts",14.2],["tiles.test.ts",9.8],["snapshot.test.ts",7.1],["filter.test.ts",3.4],["sheet.test.ts",2.2],["util.test.ts",1.1]];
const m=Math.max(...d.map(x=>x[1]));c.innerHTML=d.map(([f,s])=>'<div class=r><span>'+f+'</span><div><div class=b data-w='+(s/m*100)+'></div></div><span>'+s+' s</span></div>').join("");
requestAnimationFrame(()=>document.querySelectorAll(".b").forEach(b=>b.style.width=b.dataset.w+"%"));n.textContent="Scripts run in the sandbox; the page has no origin.";
</script>`;


// V0.47: a WebGL page (one red triangle; headless Chrome draws it with SwiftShader). It marks body[data-gl] with what it saw.
const GL_HTML = `<!doctype html><meta charset="utf-8"><style>html,body{margin:0;height:100%;background:#111}canvas{display:block;width:100%;height:100%;touch-action:none}</style><canvas id=c></canvas><script>
const c=document.getElementById("c");c.width=c.clientWidth||320;c.height=c.clientHeight||200;const g=c.getContext("webgl",{preserveDrawingBuffer:true});
if(!g){document.body.dataset.gl="no-webgl"}else{const sh=(t,src)=>{const s=g.createShader(t);g.shaderSource(s,src);g.compileShader(s);return s};const p=g.createProgram();
g.attachShader(p,sh(g.VERTEX_SHADER,"attribute vec2 a;void main(){gl_Position=vec4(a,0,1);}"));g.attachShader(p,sh(g.FRAGMENT_SHADER,"precision mediump float;void main(){gl_FragColor=vec4(1,0,0,1);}"));
g.linkProgram(p);g.useProgram(p);g.bindBuffer(g.ARRAY_BUFFER,g.createBuffer());g.bufferData(g.ARRAY_BUFFER,new Float32Array([-.8,-.8,.8,-.8,0,.8]),g.STATIC_DRAW);
g.enableVertexAttribArray(0);g.vertexAttribPointer(0,2,g.FLOAT,false,0,0);g.viewport(0,0,c.width,c.height);g.clearColor(0,0,0,1);g.clear(g.COLOR_BUFFER_BIT);g.drawArrays(g.TRIANGLES,0,3);
const px=new Uint8Array(4);g.readPixels(c.width>>1,c.height>>1,1,1,g.RGBA,g.UNSIGNED_BYTE,px);document.body.dataset.gl=px[0]>200&&px[1]<50?"ok":"pixel "+px.join(",")}
</script>`;

// V0.37: the live view page as the host stores it: the Fyr theme around a fragment, the bridge first in <head>.
// The bridge is the host's own file (V0.single-sources): esbuild and the unit tests' loader read it as text.
const VIEW_BRIDGE = viewBridge.trim();
const VIEW_THEME = `
:root{--bg:#ffffff;--fg:#111820;--muted:#56616d;--line:#dde1e6;--accent:#e8960f;--surface:#f6f7f8;color-scheme:light dark}
@media (prefers-color-scheme: dark){:root{--bg:#161d24;--fg:#e8ecf0;--muted:#9aa6b2;--line:#26303a;--accent:#f5a524;--surface:#0f1419}}
html,body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.5 system-ui,-apple-system,"Segoe UI",sans-serif}
body{padding:16px}*{box-sizing:border-box}img,svg,canvas,video{max-width:100%;height:auto}
table{border-collapse:collapse}td,th{border:1px solid var(--line);padding:4px 8px}
`;
const VIEW_FRAGMENT = `<style>
.hd{font:600 17px/24px system-ui,sans-serif;margin:0 0 10px}
.st{display:flex;flex-wrap:wrap;gap:6px 14px;margin:0 0 12px;padding:0;list-style:none;font-size:13px}
.st li{display:flex;align-items:center;gap:6px}.st i{width:9px;height:9px;border-radius:50%;background:var(--line)}
.st .done i{background:#2f9e5b}.st .now i{background:var(--accent)}.st .now{font-weight:600}
.nx{color:var(--muted);font-size:13px;margin:0 0 12px}
.bt{display:flex;gap:8px;flex-wrap:wrap}.bt button{font:500 13px/18px system-ui,sans-serif;padding:7px 12px;border-radius:8px;border:1px solid var(--line);background:var(--surface);color:var(--fg);cursor:pointer}
.bt button.p{background:var(--fg);color:var(--bg);border-color:var(--fg)}
body{padding:12px 16px}
</style>
<p class="hd" data-text="headline"></p>
<ul class="st" id="steps"></ul>
<p class="nx">Next: <span data-text="next"></span></p>
<div class="bt"><button class="p" data-send="Open the PR">Open the PR</button><button data-send="Run the e2e suite again">Run e2e again</button><button data-send="Pause; I will look first">Pause</button></div>
<script>
fyr.onState(function(s){var el=document.getElementById("steps");el.innerHTML="";(s.steps||[]).forEach(function(x){var li=document.createElement("li");li.className=x.state;li.innerHTML="<i></i>";li.appendChild(document.createTextNode(x.label));el.appendChild(li)})});
</script>`;
const VIEW_HTML = `<!doctype html><html><head>${VIEW_BRIDGE}<meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Live view</title><style>${VIEW_THEME}</style></head><body>${VIEW_FRAGMENT}</body></html>`;

export const MOCK_SHOTS: Record<string, string> = {
  pv_phone: svgShot(390, 844, "Filter sheet, iPhone mini"),
  pv_desk: svgShot(1280, 800, "Map, desktop 1280 × 800"),
  pv_phone_after: svgShot(390, 844, "Filter sheet, iPhone mini", false, true),
  pv_desk_after: svgShot(1280, 800, "Map, desktop 1280 × 800", false, true),
  pv_tall: svgShot(390, 2600, "Listing page, full", true),
};
// V0.viewer-zoom: the host serves every sandboxed page with the viewer's zoom script first in its head
// (viewbridge.Prepend); the mock's pages carry it the same way.
const ZOOM = zoomScript.trim();
function withZoom(page: string): string {
  const head = /<head(\s[^>]*)?>/i.exec(page);
  if (head) return page.slice(0, head.index + head[0].length) + ZOOM + page.slice(head.index + head[0].length);
  const doctype = /^\s*<!doctype[^>]*>/i.exec(page);
  if (doctype) return page.slice(0, doctype[0].length) + ZOOM + page.slice(doctype[0].length);
  return ZOOM + page;
}
const page = (html: string) => "data:text/html;charset=utf-8," + encodeURIComponent(withZoom(html));

export const MOCK_PREVIEWS: Record<string, string> = {
  pv_chart: page(CHART_HTML),
  pv_view: page(VIEW_HTML),
  pv_gl: page(GL_HTML),
  // V0.47: a folder preview; the layout test serves web/test/fixtures/preview-site here (with the host's CSP).
  pv_site: "/api/previews/pv_site/index.html",
};
