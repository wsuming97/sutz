import { copyFileSync, existsSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import { MANIFEST_NAME, readJson, root } from "./theme-package-lib.mjs";

const PNG_MAGIC = "89504e470d0a1a0a";

const manifest = readJson(resolve(root, MANIFEST_NAME));
const previewRel = typeof manifest.preview === "string" && manifest.preview.trim()
  ? manifest.preview.trim()
  : "preview.png";
if (previewRel.includes("..") || previewRel.startsWith("/") || previewRel.includes("\\")) {
  throw new Error(`Invalid preview path in ${MANIFEST_NAME}: ${previewRel}`);
}

const sourcePath = resolve(root, "docs/images/theme-preview.png");
const outPath = resolve(root, previewRel);

if (!existsSync(sourcePath)) {
  throw new Error(`Missing preview source: ${sourcePath}`);
}

const header = readFileSync(sourcePath).subarray(0, 8).toString("hex");
if (header !== PNG_MAGIC) {
  throw new Error(`Preview source is not a valid PNG: ${sourcePath}`);
}

copyFileSync(sourcePath, outPath);
console.log(`Wrote ${outPath}`);
