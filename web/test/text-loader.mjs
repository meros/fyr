// Loaded with --import before the unit tests (package.json). Two loads Node cannot do by itself:
// - an .html import is its text, as esbuild's text loader gives the bundle (scripts/build.mjs). The one such file is
//   the live view's bridge, which the Go host embeds too;
// - a .tsx module is compiled by esbuild with the bundle's JSX settings, so a test can render a component
//   (test/dom.ts) instead of reading its source.
import { registerHooks } from "node:module";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { transformSync } from "esbuild";

registerHooks({
  load(url, context, next) {
    if (!url.startsWith("file:")) return next(url, context);
    if (url.endsWith(".html")) {
      return { format: "module", source: `export default ${JSON.stringify(readFileSync(fileURLToPath(url), "utf8"))};`, shortCircuit: true };
    }
    if (url.endsWith(".tsx")) {
      const file = fileURLToPath(url);
      const { code } = transformSync(readFileSync(file, "utf8"), { loader: "tsx", format: "esm", target: "es2022", jsx: "automatic", jsxImportSource: "preact", sourcefile: file, sourcemap: "inline" });
      return { format: "module", source: code, shortCircuit: true };
    }
    return next(url, context);
  },
});
