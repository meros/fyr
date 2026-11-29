// Build a self-contained HTML workbench from the real Preact component library (`src/ui/`).
import { build } from "esbuild";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const outArg = process.argv.indexOf("--out");
const outFile = outArg > 0 ? resolve(process.argv[outArg + 1]) : join(root, "dist-workbench", "index.html");

const jsRes = await build({
  entryPoints: [join(root, "src/ui/workbench.tsx")],
  bundle: true,
  write: false,
  format: "iife",
  target: "es2022",
  jsx: "automatic",
  jsxImportSource: "preact",
  minify: true,
  legalComments: "none",
});

const themesCss = await readFile(join(root, "src/ui/themes.css"), "utf8");
const compCss = await readFile(join(root, "src/ui/components.css"), "utf8");

const workbenchCss = `
*{box-sizing:border-box}
html,body,#app{margin:0;min-height:100%;height:100%}
.wb-root{min-height:100%;display:flex;flex-direction:column}
.wb-top{display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap;padding:10px 16px;background:var(--ui-raised);border-bottom:var(--ui-border-w) solid var(--ui-line);backdrop-filter:blur(var(--ui-blur))}
.wb-brand{display:flex;align-items:center;gap:8px;flex-wrap:wrap}
.wb-controls{display:flex;align-items:center;gap:8px;flex-wrap:wrap}
.wb-shell{flex:1;padding:14px 16px 24px;display:flex;flex-direction:column;gap:14px;max-width:1180px;width:100%;margin:0 auto}
.wb-picker-bar{width:100%}
.wb-lab-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(210px,1fr));gap:12px;align-items:start}
.wb-swatches{display:flex;flex-wrap:wrap;gap:6px}
.wb-dot-btn{display:inline-flex;align-items:center;gap:5px;padding:4px 8px;border-radius:var(--ui-radius-pill);border:1px solid var(--ui-line-strong);background:var(--ui-raised);color:var(--ui-ink);font:500 11px/1 var(--ui-font-ui);cursor:pointer}
.wb-dot-btn span:first-child{width:10px;height:10px;border-radius:50%}
.wb-dot-btn.on{border-color:var(--ui-accent);background:var(--ui-accent-wash)}
.wb-nav{display:flex;align-items:center}
.wb-workspace{display:grid;grid-template-columns:minmax(250px,300px) minmax(0,1fr);gap:14px;align-items:start}
.wb-inbox{display:flex;flex-direction:column;gap:8px;padding:10px;border-radius:var(--ui-radius-m);border:var(--ui-border-w) solid var(--ui-line);background:var(--ui-raised);box-shadow:var(--ui-shadow-card);backdrop-filter:blur(var(--ui-blur))}
.wb-inbox-top{display:flex;gap:6px;align-items:center}
.wb-inbox-top .ui-search{flex:1}
.wb-list{display:flex;flex-direction:column;gap:3px}
.wb-meter-box{padding:8px 6px 2px;border-top:1px solid var(--ui-line);display:flex;flex-direction:column;gap:4px}
.wb-thread{display:flex;flex-direction:column;gap:12px;padding:14px;border-radius:var(--ui-radius-m);border:var(--ui-border-w) solid var(--ui-line);background:var(--ui-raised);box-shadow:var(--ui-shadow-card);backdrop-filter:blur(var(--ui-blur))}
.wb-th-head{display:flex;flex-direction:column;gap:10px;padding-bottom:10px;border-bottom:var(--ui-border-w) solid var(--ui-line)}
.wb-th-top{display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap}
.wb-th-title{margin:0;font:700 17px/22px var(--ui-font-display);letter-spacing:-.02em}
.wb-convo{display:flex;flex-direction:column;gap:11px}
.wb-comp{display:flex;align-items:center;gap:8px;padding-top:10px;border-top:var(--ui-border-w) solid var(--ui-line)}
.wb-comp .ui-input{flex:1}
.wb-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(320px,1fr));gap:14px;align-items:start}
@media (max-width:760px){
  .wb-workspace{grid-template-columns:1fr}
  .wb-grid{grid-template-columns:1fr}
}
`;

const js = jsRes.outputFiles[0].text.replace(/<\/script/gi, "<\\/script");
const html = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Fyr UI — Themeable Component Library</title>
<style>
${themesCss}
${compCss}
${workbenchCss}
</style>
</head>
<body>
<div id="app"></div>
<script>${js}</script>
</body>
</html>
`;

await mkdir(dirname(outFile), { recursive: true });
await writeFile(outFile, html);
console.log(`built workbench (${Math.round(html.length / 1024)} kB) -> ${outFile}`);
