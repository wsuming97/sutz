"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Badge, Button, Dialog, Flex, Text } from "@radix-ui/themes";
import {
  CheckCircle2,
  Palette,
  RefreshCw,
  RotateCcw,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  Upload,
} from "lucide-react";
import { toast } from "sonner";
import { SettingCardLabel } from "@/components/admin/SettingCard";

interface ThemeItem {
  name: string;
  short: string;
  description?: string;
  version?: string;
  author?: string;
  url?: string;
  preview?: string;
}

const DEFAULT_THEME_FALLBACK: ThemeItem = {
  short: "default",
  name: "默认主题 (Default)",
  description: "Komari 内置默认前端与完整后台 / 终端界面",
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function normalizeThemeItem(value: unknown): ThemeItem | null {
  if (!isRecord(value)) return null;
  const short = typeof value.short === "string" ? value.short.trim() : "";
  if (!short) return null;
  const name = typeof value.name === "string" && value.name.trim() ? value.name.trim() : short;
  return {
    short,
    name,
    description: typeof value.description === "string" ? value.description.trim() : undefined,
    version: typeof value.version === "string" ? value.version.trim() : undefined,
    author: typeof value.author === "string" ? value.author.trim() : undefined,
    url: typeof value.url === "string" ? value.url.trim() : undefined,
    preview: typeof value.preview === "string" ? value.preview.trim() : undefined,
  };
}

function buildPreviewUrl(theme: ThemeItem): string | null {
  if (theme.short === "default" || !theme.preview) return null;
  const cleanPreview = theme.preview.replace(/^\/+/, "");
  if (!cleanPreview || cleanPreview.includes("..") || cleanPreview.includes("://")) {
    return null;
  }
  const encodedPath = cleanPreview
    .split("/")
    .map((segment) => encodeURIComponent(segment))
    .join("/");
  return `/themes/${encodeURIComponent(theme.short)}/${encodedPath}`;
}

async function readApiPayload(response: Response, fallbackMessage: string): Promise<Record<string, unknown>> {
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error(fallbackMessage);
  }
  if (!isRecord(payload)) {
    throw new Error(fallbackMessage);
  }
  const message =
    typeof payload.message === "string" && payload.message.trim()
      ? payload.message.trim()
      : fallbackMessage;
  if (!response.ok || payload.status !== "success") {
    throw new Error(message);
  }
  return payload;
}

function ThemePreview({ theme }: { theme: ThemeItem }) {
  const [failed, setFailed] = useState(false);
  const src = buildPreviewUrl(theme);

  useEffect(() => {
    setFailed(false);
  }, [src]);

  if (!src || failed) {
    return (
      <div className="flex h-36 w-full items-center justify-center rounded-lg border border-dashed bg-muted/40 text-muted-foreground">
        <Palette size={28} />
      </div>
    );
  }

  return (
    <div className="h-36 w-full overflow-hidden rounded-lg border bg-muted/30">
      <img
        src={src}
        alt={`${theme.name} 预览图`}
        className="h-full w-full object-cover object-top"
        onError={() => setFailed(true)}
      />
    </div>
  );
}

export default function ThemeInfoPage() {
  const { t } = useTranslation();
  const fileInputRef = useRef<HTMLInputElement>(null);

  const [themes, setThemes] = useState<ThemeItem[]>([DEFAULT_THEME_FALLBACK]);
  const [activeTheme, setActiveTheme] = useState<string>("default");
  const [loading, setLoading] = useState<boolean>(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [uploading, setUploading] = useState<boolean>(false);
  const [switchingShort, setSwitchingShort] = useState<string | null>(null);
  const [deletingTheme, setDeletingTheme] = useState<ThemeItem | null>(null);
  const [deletingBusy, setDeletingBusy] = useState<boolean>(false);

  const loadThemes = useCallback(async () => {
    setLoading(true);
    setLoadError(null);
    try {
      const [listRes, publicRes] = await Promise.all([
        fetch("/api/admin/theme/list", { credentials: "include" }),
        fetch("/api/public", { credentials: "include" }),
      ]);

      const [listPayload, publicPayload] = await Promise.all([
        readApiPayload(listRes, "获取主题列表失败"),
        readApiPayload(publicRes, "获取当前主题状态失败"),
      ]);

      const publicData = isRecord(publicPayload.data) ? publicPayload.data : {};
      const currentShort =
        typeof publicData.theme === "string" && publicData.theme.trim()
          ? publicData.theme.trim()
          : "default";

      const rawList = Array.isArray(listPayload.data) ? listPayload.data : [];
      const seen = new Set<string>();
      const normalized: ThemeItem[] = [];
      let defaultItem: ThemeItem = DEFAULT_THEME_FALLBACK;

      for (const entry of rawList) {
        const item = normalizeThemeItem(entry);
        if (!item || seen.has(item.short)) continue;
        seen.add(item.short);
        if (item.short === "default") {
          defaultItem = item;
        } else {
          normalized.push(item);
        }
      }

      setThemes([defaultItem, ...normalized]);
      setActiveTheme(currentShort);
    } catch (err) {
      const message = err instanceof Error ? err.message : "加载主题信息失败";
      setLoadError(message);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadThemes();
  }, [loadThemes]);

  const handleUploadFile = async (file: File | undefined) => {
    if (!file) return;
    if (!file.name.toLowerCase().endsWith(".zip")) {
      toast.error("只支持上传 .zip 格式的主题包");
      return;
    }

    setUploading(true);
    try {
      const res = await fetch("/api/admin/theme/upload", {
        method: "PUT",
        body: file,
        credentials: "include",
      });
      const payload = await readApiPayload(res, "主题上传失败");
      const uploaded = normalizeThemeItem(payload.data);
      toast.success(
        uploaded ? `主题「${uploaded.name}」上传成功` : "主题上传成功",
      );
      await loadThemes();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "主题上传失败");
    } finally {
      setUploading(false);
      if (fileInputRef.current) {
        fileInputRef.current.value = "";
      }
    }
  };

  const handleSetTheme = async (short: string) => {
    setSwitchingShort(short);
    try {
      const res = await fetch(
        `/api/admin/theme/set?theme=${encodeURIComponent(short)}`,
        { credentials: "include" },
      );
      await readApiPayload(res, "切换主题失败");
      setActiveTheme(short);
      toast.success(
        short === "default" ? "已切回默认主题" : `已启用主题「${short}」`,
      );
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "切换主题失败");
    } finally {
      setSwitchingShort(null);
    }
  };

  const handleConfirmDelete = async () => {
    if (!deletingTheme || deletingTheme.short === "default") return;
    const target = deletingTheme;
    setDeletingBusy(true);
    try {
      if (activeTheme === target.short) {
        const resetRes = await fetch("/api/admin/theme/set?theme=default", {
          credentials: "include",
        });
        await readApiPayload(resetRes, "切回默认主题失败，已取消删除");
        setActiveTheme("default");
      }

      const delRes = await fetch("/api/admin/theme/delete", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ short: target.short }),
        credentials: "include",
      });
      await readApiPayload(delRes, "删除主题失败");
      toast.success(`已删除主题「${target.name}」`);
      setDeletingTheme(null);
      await loadThemes();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除主题失败");
    } finally {
      setDeletingBusy(false);
    }
  };

  const isCustomThemeActive = activeTheme !== "default";
  const activeThemeItem = themes.find((item) => item.short === activeTheme);

  return (
    <div className="flex max-w-5xl flex-col gap-6 p-4">
      <SettingCardLabel>{t("theme.title", "主题管理")}</SettingCardLabel>

      {/* 主题包管理卡片 */}
      <div className="flex flex-col gap-5 rounded-xl border bg-card p-6 shadow-sm">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1">
            <h2 className="text-lg font-bold">主题包管理</h2>
            <p className="text-sm text-muted-foreground">
              上传、启用、配置或删除独立前端主题。管理后台（/admin）与终端（/terminal）始终保留默认主题承载，可随时安全回退。
            </p>
            <div className="flex flex-wrap items-center gap-2 pt-1 text-xs text-muted-foreground">
              <span>当前启用：</span>
              <Badge color={isCustomThemeActive ? "green" : "gray"} variant="soft">
                {activeThemeItem ? `${activeThemeItem.name} (${activeTheme})` : activeTheme}
              </Badge>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <input
              ref={fileInputRef}
              type="file"
              accept=".zip"
              className="hidden"
              onChange={(event) => {
                void handleUploadFile(event.target.files?.[0]);
              }}
            />
            <Button
              variant="solid"
              disabled={uploading}
              onClick={() => fileInputRef.current?.click()}
            >
              <Upload size={14} />
              {uploading ? "上传中..." : "上传主题 ZIP"}
            </Button>
            {isCustomThemeActive && (
              <>
                <Button variant="soft" asChild>
                  <a href="/?view=theme-manage">
                    <SlidersHorizontal size={14} />
                    打开主题设置
                  </a>
                </Button>
                <Button
                  variant="outline"
                  color="gray"
                  disabled={switchingShort !== null}
                  onClick={() => {
                    void handleSetTheme("default");
                  }}
                >
                  <RotateCcw size={14} />
                  切回默认
                </Button>
              </>
            )}
            <Button
              variant="ghost"
              color="gray"
              disabled={loading}
              onClick={() => {
                void loadThemes();
              }}
            >
              <RefreshCw size={14} className={loading ? "animate-spin" : undefined} />
              刷新
            </Button>
          </div>
        </div>

        {loadError && (
          <div className="rounded-lg border border-red-300 bg-red-50 px-4 py-3 text-sm text-red-700 dark:border-red-900/60 dark:bg-red-950/40 dark:text-red-300">
            {loadError}
          </div>
        )}

        {loading ? (
          <div className="py-10 text-center text-sm text-muted-foreground">
            正在加载主题列表...
          </div>
        ) : (
          <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
            {themes.map((theme) => {
              const isActive = activeTheme === theme.short;
              const isDefault = theme.short === "default";
              const isBusy = switchingShort === theme.short;

              return (
                <div
                  key={theme.short}
                  className={`flex flex-col gap-3 rounded-xl border p-4 transition-colors ${
                    isActive
                      ? "border-emerald-500/60 bg-emerald-50/40 dark:border-emerald-500/50 dark:bg-emerald-950/20"
                      : "bg-background/60"
                  }`}
                >
                  <ThemePreview theme={theme} />

                  <div className="flex flex-1 flex-col gap-1">
                    <div className="flex items-start justify-between gap-2">
                      <div className="min-w-0">
                        <h3 className="truncate text-sm font-semibold">{theme.name}</h3>
                        <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                          <span>{theme.short}</span>
                          {theme.version && <span>· v{theme.version}</span>}
                        </div>
                      </div>
                      {isActive && (
                        <Badge color="green" variant="solid" className="shrink-0">
                          <CheckCircle2 size={12} />
                          当前使用
                        </Badge>
                      )}
                    </div>

                    {theme.description && (
                      <p className="line-clamp-2 pt-1 text-xs text-muted-foreground">
                        {theme.description}
                      </p>
                    )}

                    {theme.author && (
                      <p className="pt-0.5 text-[11px] text-muted-foreground">
                        作者：{theme.author}
                      </p>
                    )}
                  </div>

                  <div className="flex flex-wrap items-center gap-2 border-t pt-3">
                    {!isActive ? (
                      <Button
                        size="2"
                        variant="solid"
                        disabled={switchingShort !== null}
                        onClick={() => {
                          void handleSetTheme(theme.short);
                        }}
                      >
                        {isBusy ? "切换中..." : isDefault ? "切回默认" : "启用"}
                      </Button>
                    ) : !isDefault ? (
                      <Button size="2" variant="soft" asChild>
                        <a href="/?view=theme-manage">
                          <SlidersHorizontal size={13} />
                          打开主题设置
                        </a>
                      </Button>
                    ) : (
                      <Button size="2" variant="soft" color="gray" disabled>
                        使用中
                      </Button>
                    )}

                    {!isDefault && (
                      <Button
                        size="2"
                        variant="outline"
                        color="red"
                        className="ml-auto"
                        disabled={deletingBusy || switchingShort !== null}
                        onClick={() => setDeletingTheme(theme)}
                      >
                        <Trash2 size={13} />
                        删除
                      </Button>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* 原有默认主题调色板说明 */}
      <div className="flex flex-col gap-4 rounded-xl border bg-card p-6 shadow-sm">
        <div className="flex items-center gap-3">
          <div className="rounded-lg bg-primary/10 p-3 text-primary">
            <Palette size={24} />
          </div>
          <div>
            <h2 className="text-lg font-bold">
              {t("themeCustomizer.title", "实时主题自定义")}
            </h2>
            <p className="text-sm text-muted-foreground">
              Komari 提供了强大而活泼的实时外观定制引擎（仅默认主题生效）。
            </p>
          </div>
        </div>

        <div className="space-y-2 border-t pt-4 text-sm text-muted-foreground">
          <p className="flex items-center gap-2">
            <Sparkles size={16} className="shrink-0 text-amber-500" />
            <span>
              使用默认主题时，点击页面右上角导航栏中的 <strong>调色板图标（Theme Switcher）</strong> 即可打开实时配置面板。
            </span>
          </p>
          <ul className="list-inside list-disc space-y-1 pl-2 text-xs">
            <li>配色方案（默认 / 紫罗兰 / 极光绿 / 珊瑚粉 / 极夜黑等）</li>
            <li>节点卡片布局（经典网格 / 极简压缩列表 / Modern 流线版）</li>
            <li>组件设计形态与图表平滑度</li>
            <li>自定义背景图片、高斯模糊与暗度遮罩</li>
          </ul>
        </div>
      </div>

      {/* 删除二次确认弹窗 */}
      <Dialog.Root
        open={deletingTheme !== null}
        onOpenChange={(open) => {
          if (!open && !deletingBusy) {
            setDeletingTheme(null);
          }
        }}
      >
        <Dialog.Content maxWidth="460px">
          <Dialog.Title>删除主题</Dialog.Title>
          <Dialog.Description size="2" mb="4">
            确定要删除主题「{deletingTheme?.name}」（{deletingTheme?.short}）吗？
            {deletingTheme && activeTheme === deletingTheme.short && (
              <Text as="span" color="orange" className="mt-2 block">
                该主题当前正在使用，确认删除后将自动切回默认主题（default）。
              </Text>
            )}
          </Dialog.Description>
          <Flex gap="3" justify="end">
            <Button
              variant="soft"
              color="gray"
              disabled={deletingBusy}
              onClick={() => setDeletingTheme(null)}
            >
              取消
            </Button>
            <Button
              variant="solid"
              color="red"
              disabled={deletingBusy}
              onClick={() => {
                void handleConfirmDelete();
              }}
            >
              {deletingBusy ? "删除中..." : "确认删除"}
            </Button>
          </Flex>
        </Dialog.Content>
      </Dialog.Root>
    </div>
  );
}
