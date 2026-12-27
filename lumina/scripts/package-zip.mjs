import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { relative, resolve } from "node:path";
import {
  buildZip,
  collectDist,
  INDEX_ENTRY,
  isExcluded,
  LICENSE_NAME,
  MANIFEST_NAME,
  MAX_ARCHIVE_BYTES,
  readJson,
  readZip,
  root,
  sha256,
  validateManifest,
  validatePackageEntries,
} from "./theme-package-lib.mjs";

const manifestPath = resolve(root, MANIFEST_NAME);
const pkgPath = resolve(root, "package.json");
const licensePath = resolve(root, LICENSE_NAME);
const distDir = resolve(root, "dist");

const pkg = readJson(pkgPath);
const manifest = readJson(manifestPath);

const manifestErrors = validateManifest(manifest);
if (manifestErrors.length > 0) {
  console.error(`package-zip: invalid ${MANIFEST_NAME}:\n - ${manifestErrors.join("\n - ")}`);
  process.exit(1);
}

if (pkg.version !== manifest.version) {
  console.error(
    `package-zip: version mismatch (package.json=${pkg.version}, ${MANIFEST_NAME}=${manifest.version})`,
  );
  process.exit(1);
}

const previewRel = manifest.preview || "preview.png";
const previewPath = resolve(root, previewRel);

for (const [targetPath, hint] of [
  [manifestPath, `ensure ${MANIFEST_NAME} exists`],
  [previewPath, "run `node scripts/make-preview.mjs` (or `npm run package`) first"],
  [licensePath, "preserve MIT LICENSE file in lumina/"],
  [resolve(root, INDEX_ENTRY), "run `npm run build` (or `npm run package`) first"],
]) {
  if (!existsSync(targetPath)) {
    console.error(`package-zip: missing ${relative(root, targetPath)} — ${hint}.`);
    process.exit(1);
  }
}

const distFiles = collectDist(distDir).filter((file) => !isExcluded(file.path));
const itemSpecs = [
  { path: MANIFEST_NAME, full: manifestPath },
  { path: previewRel, full: previewPath },
  { path: LICENSE_NAME, full: licensePath },
  ...distFiles,
];

const items = itemSpecs.map((spec) => ({
  path: spec.path,
  data: readFileSync(spec.full),
}));

const preMap = new Map(items.map((item) => [item.path, item.data]));
const preCheck = validatePackageEntries(preMap, { manifestFromRoot: manifest });
for (const warn of preCheck.warnings) {
  console.warn(`package-zip [warn]: ${warn}`);
}
if (preCheck.errors.length > 0) {
  console.error(`package-zip: pre-pack validation failed:\n - ${preCheck.errors.join("\n - ")}`);
  process.exit(1);
}

const zipBuffer = buildZip(items);
if (zipBuffer.length > MAX_ARCHIVE_BYTES) {
  console.error(
    `package-zip: archive size ${zipBuffer.length} exceeds backend limit (${MAX_ARCHIVE_BYTES} bytes).`,
  );
  process.exit(1);
}

const outPath = resolve(root, `${manifest.name}-v${manifest.version}.zip`);
writeFileSync(outPath, zipBuffer);

// 打包后反读校验（CRC32、解压完整性与后端上传契约）
const verifiedEntries = readZip(readFileSync(outPath));
const postCheck = validatePackageEntries(verifiedEntries, { manifestFromRoot: manifest });
if (postCheck.errors.length > 0) {
  console.error(`package-zip: post-pack verification failed:\n - ${postCheck.errors.join("\n - ")}`);
  process.exit(1);
}

const digest = sha256(zipBuffer);
console.log(
  `Wrote ${outPath} (short=${manifest.short}, entries=${verifiedEntries.size}, bytes=${zipBuffer.length}, sha256=${digest})`,
);
