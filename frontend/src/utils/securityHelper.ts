/**
 * 纯安全与转义工具函数，独立于 React 组件，便于前台/后台共享及离线单测直接覆盖。
 */

/**
 * 严格校验自定义背景图 URL：仅允许空串、站内相对路径（`/` 开头但非 `//`）以及 `http:` / `https:` 协议，
 * 拒绝 `javascript:`、`data:`、`vbscript:`、控制字符及可能逃逸 CSS `url("...")` 的危险字符。
 */
export function sanitizeBackgroundImageUrl(input: unknown): string {
  if (typeof input !== "string") return "";
  const trimmed = input.trim();
  if (!trimmed) return "";
  // 禁止控制字符、引号、反斜杠，避免逃逸 CSS url("...") 语法
  if (/[\u0000-\u001f\u007f"'\\<>]/.test(trimmed)) {
    return "";
  }
  if (trimmed.startsWith("/") && !trimmed.startsWith("//")) {
    if (/[()]/.test(trimmed)) {
      return "";
    }
    return trimmed;
  }
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol === "http:" || parsed.protocol === "https:") {
      // parsed.href 对非安全字符会做百分号编码，再防御括号
      if (/[()"'\\]/.test(parsed.href)) {
        return "";
      }
      return parsed.href;
    }
  } catch {
    return "";
  }
  return "";
}

/** POSIX Shell 单引号安全转义，避免含空格/分号/反引号等元字符造成命令破坏或注入 */
export function quotePosixArg(value: string): string {
  return `'${value.replace(/'/g, `'\\''`)}'`;
}

/** PowerShell 单引号安全转义（单引号内仅需将 ' 双写为 ''） */
export function quotePowerShellArg(value: string): string {
  return `'${value.replace(/'/g, "''")}'`;
}
