/**
 * 通用日期与到期天数解析工具库
 * 解决前后端日期格式不统一 ("YYYY-MM-DD HH:mm:ss", ISO 格式, 时间戳数字) 导致 Date 解析为 NaN 的问题，
 * 并提供 datetime-local 输入框与 UTC ISO 字符串之间的无时区漂移双向转换。
 */

export function parseExpiryDate(expired_at?: string | number | null): Date | null {
  if (expired_at === undefined || expired_at === null || expired_at === "") return null;
  let date: Date;
  if (typeof expired_at === "number") {
    date = new Date(expired_at < 1e11 ? expired_at * 1000 : expired_at);
  } else if (typeof expired_at === "string") {
    let str = expired_at.trim();
    if (!str) return null;
    // 替换 "YYYY-MM-DD HH:mm:ss" 中的空格为 "T"，使其符合 ISO 8601 标准规范
    if (/^\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}/.test(str)) {
      str = str.replace(" ", "T");
    }
    date = new Date(str);
    if (isNaN(date.getTime()) && /^\d+$/.test(str)) {
      const num = Number(str);
      date = new Date(num < 1e11 ? num * 1000 : num);
    }
  } else {
    return null;
  }

  if (isNaN(date.getTime())) return null;
  return date;
}

export function parseExpiryDiffDays(expired_at?: string | number | null): number | null {
  const date = parseExpiryDate(expired_at);
  if (!date) return null;
  const now = new Date();
  return Math.ceil((date.getTime() - now.getTime()) / (1000 * 60 * 60 * 24));
}

function pad2(n: number): string {
  return String(n).padStart(2, "0");
}

/**
 * 将任意有效到期时间（通常为 UTC ISO 串）转换为 `<input type="datetime-local">` 所需的
 * 浏览器本地时间格式 "YYYY-MM-DDTHH:mm"，避免直接 slice UTC 字符串导致非 UTC 时区偏移。
 */
export function toLocalDateTimeInputValue(expired_at?: string | number | null): string {
  const d = parseExpiryDate(expired_at);
  if (!d) return "";
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}T${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
}

/**
 * 将 `<input type="datetime-local">` 的本地时间值（"YYYY-MM-DDTHH:mm"）转换为 UTC ISO 串。
 * 空串返回 ""，不完整或非法输入返回 null（调用方保留原状态）。
 */
export function fromLocalDateTimeInputValue(localValue: string): string | null {
  const trimmed = localValue.trim();
  if (!trimmed) return "";
  if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2})?$/.test(trimmed)) {
    return null;
  }
  const d = new Date(trimmed);
  if (Number.isNaN(d.getTime())) {
    return null;
  }
  return d.toISOString();
}
