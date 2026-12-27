// 主题包公共库：打包 / 校验共用，严格对齐后端 web/api/admin/theme.go 的上传校验。
//
// 后端契约（见 web/api/admin/theme.go、web/public/public.go）：
//   - ZIP 根目录必须有 komari-theme.json（条目名严格等于该字符串）；
//   - name / short 必填；short 只允许 [A-Za-z0-9_-] 且不能是 "default"；
//   - 解压到 ./data/theme/<short>/，已存在同名目录会被整体删除后覆盖；
//   - 运行期入口为 <theme>/dist/index.html，静态资源位于 <theme>/dist/**；
//   - 上传体积上限 50 MiB。
import { createHash } from "node:crypto";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import zlib from "node:zlib";

const __dirname = dirname(fileURLToPath(import.meta.url));
export const root = resolve(__dirname, "..");

export const SHORT_PATTERN = /^[A-Za-z0-9_-]+$/;
export const RESERVED_SHORTS = new Set(["default"]);
export const MAX_ARCHIVE_BYTES = 50 * 1024 * 1024; // 后端上限
export const SOFT_ARCHIVE_BYTES = 40 * 1024 * 1024; // 留出余量的内部上限
export const MANIFEST_NAME = "komari-theme.json";
export const LICENSE_NAME = "LICENSE";
export const INDEX_ENTRY = "dist/index.html";

// 仅排除系统垃圾文件与 sourcemap，保留全部 dist 静态资源，避免缺失引用。
export const EXCLUDED_DIST_PATTERNS = [
  /(^|\/)\.DS_Store$/,
  /(^|\/)Thumbs\.db$/,
  /\.map$/,
];

// 绝不允许出现在主题包里的路径（凭据 / 依赖 / 源码）。
const FORBIDDEN_ENTRY_PATTERNS = [
  /(^|\/)\.env(\.|$)/,
  /(^|\/)node_modules(\/|$)/,
  /(^|\/)\.git(\/|$)/,
  /(^|\/)src\//,
];

// 容许缺失的根路径引用（由后端回退到 ./data/favicon.ico 或默认主题）。
const OPTIONAL_ROOT_REFS = new Set(["/favicon.ico"]);

export function readJson(path) {
  return JSON.parse(readFileSync(path, "utf8"));
}

export function sha256(buf) {
  return createHash("sha256").update(buf).digest("hex");
}

export function toPosix(p) {
  return p.replace(/\\/g, "/");
}

/** 校验 komari-theme.json（与后端校验一致，并追加独立性要求）。返回错误数组。 */
export function validateManifest(manifest) {
  const errors = [];
  if (!manifest || typeof manifest !== "object") return ["komari-theme.json 不是对象"];
  if (!manifest.name || typeof manifest.name !== "string") errors.push("缺少 name");
  if (!manifest.short || typeof manifest.short !== "string") {
    errors.push("缺少 short");
  } else {
    if (!SHORT_PATTERN.test(manifest.short)) errors.push(`short 非法（仅允许字母数字 _ -）: ${manifest.short}`);
    if (RESERVED_SHORTS.has(manifest.short)) errors.push(`short 不能为保留值: ${manifest.short}`);
    if (manifest.short === "LuminaPlus") {
      errors.push("short 不得与上游 LuminaPlus 相同（会覆盖同名主题目录与其保存的主题设置）");
    }
  }
  if (!manifest.version || typeof manifest.version !== "string") errors.push("缺少 version");
  if (!manifest.preview || typeof manifest.preview !== "string") errors.push("缺少 preview");
  else if (manifest.preview.includes("..") || manifest.preview.startsWith("/")) {
    errors.push(`preview 路径非法: ${manifest.preview}`);
  }
  const confType = String(manifest.configuration?.type ?? "").trim().toLowerCase() || "managed";
  if (!["managed", "raw", "redirect"].includes(confType)) errors.push(`configuration.type 不受支持: ${confType}`);
  return errors;
}

/** 校验 dist 目录（打包前）。返回 { errors, warnings, files }。 */
export function collectDist(distDir) {
  const files = [];
  const walk = (dir) => {
    const entries = readdirSync(dir, { withFileTypes: true }).sort((a, b) =>
      a.name < b.name ? -1 : a.name > b.name ? 1 : 0,
    );
    for (const entry of entries) {
      const full = join(dir, entry.name);
      if (entry.isDirectory()) walk(full);
      else if (entry.isFile()) files.push({ path: toPosix(join("dist", relative(distDir, full))), full });
    }
  };
  walk(distDir);
  return files;
}

export function isExcluded(entryPath) {
  return EXCLUDED_DIST_PATTERNS.some((re) => re.test(entryPath));
}

/** 从 index.html 提取站内绝对路径引用（/assets/xxx.js 等）。 */
export function extractRootRefs(html) {
  const refs = new Set();
  const attr = /\b(?:src|href)\s*=\s*(?:"([^"]*)"|'([^']*)')/gi;
  let m;
  while ((m = attr.exec(html))) {
    const value = (m[1] ?? m[2] ?? "").trim();
    if (!value.startsWith("/") || value.startsWith("//")) continue;
    refs.add(value.split(/[?#]/)[0]);
  }
  return [...refs];
}

/**
 * 对「条目名 -> Buffer」映射做主题包契约校验（打包前、打包后复用同一套逻辑）。
 * @param {Map<string, Buffer>} entries 全部条目（posix 路径）
 */
export function validatePackageEntries(entries, { manifestFromRoot } = {}) {
  const errors = [];
  const warnings = [];
  const names = [...entries.keys()];

  for (const name of names) {
    if (name.startsWith("/") || /^[A-Za-z]:/.test(name) || name.includes("\\") || name.split("/").includes("..")) {
      errors.push(`非法条目路径: ${name}`);
    }
    if (FORBIDDEN_ENTRY_PATTERNS.some((re) => re.test(name))) errors.push(`禁止打入的条目: ${name}`);
  }

  const manifestBuf = entries.get(MANIFEST_NAME);
  let manifest = null;
  if (!manifestBuf) {
    errors.push(`根目录缺少 ${MANIFEST_NAME}`);
  } else {
    try {
      manifest = JSON.parse(manifestBuf.toString("utf8"));
      errors.push(...validateManifest(manifest).map((e) => `${MANIFEST_NAME}: ${e}`));
    } catch (err) {
      errors.push(`${MANIFEST_NAME} 不是合法 JSON: ${err.message}`);
    }
  }
  if (manifest && manifestFromRoot && manifest.short !== manifestFromRoot.short) {
    errors.push("ZIP 内 komari-theme.json 与源文件 short 不一致");
  }

  const previewName = manifest?.preview || "preview.png";
  const preview = entries.get(previewName);
  if (!preview) errors.push(`根目录缺少预览图 ${previewName}`);
  else if (preview.subarray(0, 8).toString("hex") !== "89504e470d0a1a0a") errors.push(`${previewName} 不是 PNG`);

  const license = entries.get(LICENSE_NAME);
  if (!license) errors.push(`根目录缺少 ${LICENSE_NAME}（需保留 MIT 许可与原作者署名）`);
  else if (!/MIT License/i.test(license.toString("utf8")) || !/Shanyang242/i.test(license.toString("utf8"))) {
    errors.push("LICENSE 缺少 MIT 许可声明或原作者 Shanyang242 署名");
  }

  const index = entries.get(INDEX_ENTRY);
  if (!index) {
    errors.push(`缺少 ${INDEX_ENTRY}`);
  } else {
    const html = index.toString("utf8");
    if (/\/src\/main\.tsx|localhost:\d+/.test(html)) errors.push("index.html 仍含开发态引用（/src/main.tsx 或 localhost）");
    const refs = extractRootRefs(html);
    if (!refs.some((r) => r.startsWith("/assets/") && r.endsWith(".js"))) {
      errors.push("index.html 未引用 /assets/*.js 入口脚本");
    }
    for (const ref of refs) {
      const target = `dist${ref}`;
      if (entries.has(target)) continue;
      if (OPTIONAL_ROOT_REFS.has(ref)) warnings.push(`index.html 引用 ${ref} 不在包内，将由后端回退（data/favicon.ico 或默认主题）`);
      else errors.push(`index.html 引用的资源缺失: ${ref}`);
    }
  }

  return { errors, warnings, manifest };
}

// ---------- ZIP 读写（零依赖） ----------
const CRC32_TABLE = new Uint32Array(256);
for (let n = 0; n < 256; n++) {
  let v = n;
  for (let bit = 0; bit < 8; bit++) v = v & 1 ? 0xedb88320 ^ (v >>> 1) : v >>> 1;
  CRC32_TABLE[n] = v >>> 0;
}
export function crc32(buf) {
  let crc = 0xffffffff;
  for (const byte of buf) crc = CRC32_TABLE[(crc ^ byte) & 0xff] ^ (crc >>> 8);
  return (crc ^ 0xffffffff) >>> 0;
}

const ZIP_VERSION = 20;
const UTF8_FLAG = 0x0800;
const DEFLATE = 8;
const DOS_EPOCH_DATE = 0x0021; // 1980-01-01，保证可重复构建（字节级确定）

/** 生成 ZIP（条目顺序即传入顺序；无目录条目，Go 解压端按需 MkdirAll）。 */
export function buildZip(items) {
  const chunks = [];
  const central = [];
  let offset = 0;
  for (const { path, data } of items) {
    const nameBuf = Buffer.from(toPosix(path), "utf8");
    const deflated = zlib.deflateRawSync(data, { level: 9 });
    const crc = crc32(data);
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(ZIP_VERSION, 4);
    local.writeUInt16LE(UTF8_FLAG, 6);
    local.writeUInt16LE(DEFLATE, 8);
    local.writeUInt16LE(0, 10);
    local.writeUInt16LE(DOS_EPOCH_DATE, 12);
    local.writeUInt32LE(crc, 14);
    local.writeUInt32LE(deflated.length, 18);
    local.writeUInt32LE(data.length, 22);
    local.writeUInt16LE(nameBuf.length, 26);
    local.writeUInt16LE(0, 28);
    chunks.push(local, nameBuf, deflated);
    central.push({ nameBuf, crc, compSize: deflated.length, size: data.length, offset });
    offset += 30 + nameBuf.length + deflated.length;
  }
  const cdStart = offset;
  for (const e of central) {
    const cd = Buffer.alloc(46);
    cd.writeUInt32LE(0x02014b50, 0);
    cd.writeUInt16LE(ZIP_VERSION, 4);
    cd.writeUInt16LE(ZIP_VERSION, 6);
    cd.writeUInt16LE(UTF8_FLAG, 8);
    cd.writeUInt16LE(DEFLATE, 10);
    cd.writeUInt16LE(0, 12);
    cd.writeUInt16LE(DOS_EPOCH_DATE, 14);
    cd.writeUInt32LE(e.crc, 16);
    cd.writeUInt32LE(e.compSize, 20);
    cd.writeUInt32LE(e.size, 24);
    cd.writeUInt16LE(e.nameBuf.length, 28);
    cd.writeUInt32LE(e.offset, 42);
    chunks.push(cd, e.nameBuf);
    offset += 46 + e.nameBuf.length;
  }
  const eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(central.length, 8);
  eocd.writeUInt16LE(central.length, 10);
  eocd.writeUInt32LE(offset - cdStart, 12);
  eocd.writeUInt32LE(cdStart, 16);
  chunks.push(eocd);
  return Buffer.concat(chunks);
}

/** 读取 ZIP 全部文件条目并校验 CRC / 大小，返回 Map(name -> Buffer)。 */
export function readZip(buf) {
  let eocd = -1;
  for (let i = buf.length - 22; i >= Math.max(0, buf.length - 22 - 65535); i--) {
    if (buf.readUInt32LE(i) === 0x06054b50) {
      eocd = i;
      break;
    }
  }
  if (eocd < 0) throw new Error("不是合法 ZIP（找不到 EOCD）");
  const count = buf.readUInt16LE(eocd + 10);
  let p = buf.readUInt32LE(eocd + 16);
  const out = new Map();
  for (let i = 0; i < count; i++) {
    if (buf.readUInt32LE(p) !== 0x02014b50) throw new Error("中央目录损坏");
    const method = buf.readUInt16LE(p + 10);
    const crc = buf.readUInt32LE(p + 16);
    const compSize = buf.readUInt32LE(p + 20);
    const size = buf.readUInt32LE(p + 24);
    const nameLen = buf.readUInt16LE(p + 28);
    const extraLen = buf.readUInt16LE(p + 30);
    const commentLen = buf.readUInt16LE(p + 32);
    const localOffset = buf.readUInt32LE(p + 42);
    const name = buf.subarray(p + 46, p + 46 + nameLen).toString("utf8");
    p += 46 + nameLen + extraLen + commentLen;
    if (name.endsWith("/")) continue;
    const lhNameLen = buf.readUInt16LE(localOffset + 26);
    const lhExtraLen = buf.readUInt16LE(localOffset + 28);
    const start = localOffset + 30 + lhNameLen + lhExtraLen;
    const raw = buf.subarray(start, start + compSize);
    const data = method === 0 ? Buffer.from(raw) : method === DEFLATE ? zlib.inflateRawSync(raw) : null;
    if (!data) throw new Error(`${name}: 不支持的压缩方式 ${method}`);
    if (data.length !== size) throw new Error(`${name}: 大小校验失败`);
    if (crc32(data) !== crc) throw new Error(`${name}: CRC 校验失败`);
    if (out.has(name)) throw new Error(`重复条目: ${name}`);
    out.set(name, data);
  }
  return out;
}

export function fileSize(path) {
  return existsSync(path) ? statSync(path).size : 0;
}
