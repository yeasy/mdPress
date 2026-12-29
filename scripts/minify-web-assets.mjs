// Writes the minified scripts that built books carry. Run "make assets" after
// changing one of the sources below and commit the result: mdPress builds
// without Node, so the minified files are embedded in the binary.
// esbuild comes from the Live Preview's dependencies.
import { createHash } from "node:crypto";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";

const root = new URL("../", import.meta.url);
const { transformSync } = createRequire(new URL("desktop/macos/live-preview/package.json", root))("esbuild");

const sources = {
  "internal/webassets/": ["common", "phrases"],
  "internal/output/assets/": ["site", "pages", "line_numbers", "reader", "reader_notes", "reader_ask", "reader_preview"],
};

for (const [dir, names] of Object.entries(sources)) {
  mkdirSync(fileURLToPath(new URL(dir + "min/", root)), { recursive: true });
  for (const name of names) {
    const source = readFileSync(new URL(dir + name + ".js", root));
    // A Go test compares this digest, so a stale file fails without Node too.
    const digest = createHash("sha256").update(source).digest("hex").slice(0, 16);
    const { code } = transformSync(source.toString("utf8"), { minify: true, charset: "utf8", legalComments: "none" });
    writeFileSync(new URL(dir + "min/" + name + ".js", root), `/* ${name} ${digest} */\n${code}`);
  }
}
