/**
 * 安全且确定性地解析数字与乘法表达式（仅支持非负十进制/科学计数法与 `*` 乘号），
 * 严禁使用 eval / new Function，兼容严格 CSP。
 */
const SAFE_NUMBER_TOKEN_RE = /^\d+(?:\.\d+)?(?:e[+-]?\d+)?$/;

function parseSafeNumericProduct(expr: string): number {
  if (!expr) return NaN;
  const factors = expr.split("*");
  if (factors.length === 0 || factors.length > 8) return NaN;

  let product = 1;
  for (const factor of factors) {
    if (!SAFE_NUMBER_TOKEN_RE.test(factor)) {
      return NaN;
    }
    const n = Number(factor);
    if (!Number.isFinite(n)) {
      return NaN;
    }
    product *= n;
    if (!Number.isFinite(product)) {
      return NaN;
    }
  }
  return product;
}

const BYTE_UNITS: Record<string, number> = {
  b: 1,
  byte: 1,
  bytes: 1,
  k: 1024,
  kb: 1024,
  kib: 1024,
  kilobyte: 1024,
  m: 1024 ** 2,
  mb: 1024 ** 2,
  mib: 1024 ** 2,
  megabyte: 1024 ** 2,
  g: 1024 ** 3,
  gb: 1024 ** 3,
  gib: 1024 ** 3,
  gigabyte: 1024 ** 3,
  t: 1024 ** 4,
  tb: 1024 ** 4,
  tib: 1024 ** 4,
  terabyte: 1024 ** 4,
  p: 1024 ** 5,
  pb: 1024 ** 5,
  pib: 1024 ** 5,
  petabyte: 1024 ** 5,
};

const BYTE_UNIT_REGEX = new RegExp(
  `(${Object.keys(BYTE_UNITS)
    .sort((a, b) => b.length - a.length)
    .join("|")})$`
);

/**
 * 将表示数据大小的字符串（如 '1.5MB', '128*1024gb'）转换为字节数。
 * 无动态代码执行，无法解析时安全返回 0。
 */
export function stringToBytes(str: string): number {
  if (typeof str !== "string" || str.length === 0) {
    return 0;
  }

  const cleanStr = str.toLowerCase().replace(/,/g, "").replace(/\s/g, "");
  if (!cleanStr) {
    return 0;
  }

  let unit = "b";
  let numericPart = cleanStr;

  const match = cleanStr.match(BYTE_UNIT_REGEX);
  if (match) {
    unit = match[1];
    numericPart = cleanStr.substring(0, cleanStr.length - unit.length);
  }

  if (numericPart === "") {
    numericPart = "1";
  }

  const value = parseSafeNumericProduct(numericPart);
  if (!Number.isFinite(value) || value < 0) {
    return 0;
  }

  const result = Math.round(value * BYTE_UNITS[unit]);
  return Number.isFinite(result) ? result : 0;
}

export function formatBytes(bytes: number): string {
  if (typeof bytes !== "number" || !Number.isFinite(bytes) || bytes <= 0) {
    return "0 B";
  }

  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  let size = bytes;
  let unitIndex = 0;

  while (size >= 1024 && unitIndex < units.length - 1) {
    size /= 1024;
    unitIndex++;
  }

  if (unitIndex === 0) {
    return `${Math.round(size)} ${units[unitIndex]}`;
  } else if (unitIndex >= 2 && bytes >= 1024 ** 3) {
    return `${size.toFixed(2)} ${units[unitIndex]}`;
  } else if (size > 99.99) {
    return `${size.toFixed(1)} ${units[unitIndex]}`;
  } else {
    return `${size.toFixed(2)} ${units[unitIndex]}`;
  }
}

/**
 * 安全的网络速率格式化：防御负数、NaN、Infinity、<1 B/s 及 >= PB/s 越界。
 */
export function formatSpeed(bytesPerSec: number): string {
  if (typeof bytesPerSec !== "number" || !Number.isFinite(bytesPerSec) || bytesPerSec <= 0) {
    return "0 B/s";
  }

  const units = ["B/s", "KB/s", "MB/s", "GB/s", "TB/s", "PB/s"];
  let size = bytesPerSec;
  let unitIndex = 0;

  while (size >= 1024 && unitIndex < units.length - 1) {
    size /= 1024;
    unitIndex++;
  }

  let decimals = unitIndex === 0 ? 0 : 2;
  if (size >= 100) {
    decimals = Math.min(decimals, 1);
  }

  return `${size.toFixed(decimals)} ${units[unitIndex]}`;
}

/**
 * 使用 Web Crypto CSPRNG (crypto.getRandomValues + 拒绝采样) 生成高熵随机密钥。
 */
export function generateSecureKey(length: number, prefix = ""): string {
  const chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789";
  const maxValidByte = Math.floor(256 / chars.length) * chars.length; // 248，无模偏差
  const cryptoApi = globalThis.crypto;
  if (!cryptoApi || typeof cryptoApi.getRandomValues !== "function") {
    throw new Error("Secure random generator (crypto.getRandomValues) is unavailable");
  }

  let result = prefix;
  const buf = new Uint8Array(Math.max(16, length * 2));
  while (result.length < prefix.length + length) {
    cryptoApi.getRandomValues(buf);
    for (let i = 0; i < buf.length && result.length < prefix.length + length; i++) {
      if (buf[i] < maxValidByte) {
        result += chars.charAt(buf[i] % chars.length);
      }
    }
  }
  return result;
}

/**
 * 统一账单周期标签格式化（与 PriceTags / Node 紧凑布局共享）。
 */
export function formatBillingCycleLabel(
  billingCycle: number,
  t: (key: string, options?: any) => string
): string {
  if (billingCycle >= 27 && billingCycle <= 32) return t("common.monthly");
  if (billingCycle >= 87 && billingCycle <= 95) return t("common.quarterly");
  if (billingCycle >= 175 && billingCycle <= 185) return t("common.semi_annual");
  if (billingCycle >= 360 && billingCycle <= 370) return t("common.annual");
  if (billingCycle >= 720 && billingCycle <= 750) return t("common.biennial");
  if (billingCycle >= 1080 && billingCycle <= 1150) return t("common.triennial");
  if (billingCycle >= 1800 && billingCycle <= 1850) return t("common.quinquennial");
  if (billingCycle === -1) return t("common.once");
  return `${billingCycle}${t("nodeCard.time_day")}`;
}
