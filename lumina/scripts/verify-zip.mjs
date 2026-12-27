import { existsSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import {
  MANIFEST_NAME,
  MAX_ARCHIVE_BYTES,
  readJson,
  readZip,
  root,
  sha256,
  validatePackageEntries,
} from "./theme-package-lib.mjs";

const manifest = readJson(resolve(root, MANIFEST_NAME));
const defaultZip = resolve(root, `${manifest.name}-v${manifest.version}.zip`);
const zipPath = process.argv[2] ? resolve(process.argv[2]) : defaultZip;

if (!existsSync(zipPath)) {
  console.error(`verify-zip: file not found: ${zipPath}`);
  process.exit(1);
}

const buf = readFileSync(zipPath);
if (buf.length === 0) {
  console.error(`verify-zip: archive is empty: ${zipPath}`);
  process.exit(1);
}
if (buf.length > MAX_ARCHIVE_BYTES) {
  console.error(`verify-zip: archive exceeds 50 MiB limit (${buf.length} bytes)`);
  process.exit(1);
}

const entries = readZip(buf);
const result = validatePackageEntries(entries, { manifestFromRoot: manifest });

for (const warn of result.warnings) {
  console.warn(`verify-zip [warn]: ${warn}`);
}

if (result.errors.length > 0) {
  console.error(`verify-zip: FAILED (${result.errors.length} error(s)):\n - ${result.errors.join("\n - ")}`);
  process.exit(1);
}

console.log(
  JSON.stringify(
    {
      status: "ok",
      zipPath,
      short: result.manifest?.short,
      name: result.manifest?.name,
      version: result.manifest?.version,
      entries: entries.size,
      bytes: buf.length,
      sha256: sha256(buf),
    },
    null,
    2,
  ),
);
