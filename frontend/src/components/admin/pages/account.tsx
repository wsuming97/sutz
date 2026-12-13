"use client";

import React from "react";
import { toast } from "sonner";
import { useTranslation } from "react-i18next";
import { useAccount } from "@/contexts/AccountContext";
import {
  Badge,
  Button,
  Dialog,
  Flex,
  TextField,
} from "@radix-ui/themes";
import Loading from "@/components/loading";

export default function AccountPage() {
  const { t } = useTranslation();
  const { account, loading, error, refresh } = useAccount();
  const [usernameSaving, setUsernameSaving] = React.useState(false);
  const [passwordSaving, setPasswordSaving] = React.useState(false);

  // 2FA 绑定状态
  const [enableDialogOpen, setEnableDialogOpen] = React.useState(false);
  const [twoFaLoading, setTwoFaLoading] = React.useState(false);
  const [twoFaSubmitting, setTwoFaSubmitting] = React.useState(false);
  const [twoFaQr, setTwoFaQr] = React.useState<string | null>(null);
  const [twoFaSecret, setTwoFaSecret] = React.useState<string | null>(null);
  const [enableCode, setEnableCode] = React.useState("");

  // 2FA 解绑状态
  const [disableDialogOpen, setDisableDialogOpen] = React.useState(false);
  const [disableCode, setDisableCode] = React.useState("");
  const [disableSubmitting, setDisableSubmitting] = React.useState(false);

  if (loading) {
    return <Loading />;
  }
  if (error) {
    return <div className="p-4 text-red-500">{error.message}</div>;
  }

  function handleSubmitUsernameChange(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setUsernameSaving(true);
    const form = event.currentTarget as HTMLFormElement;
    const username = (form.elements.namedItem("username") as HTMLInputElement).value;
    fetch("/api/admin/update/user", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        uuid: account?.uuid,
        username,
      }),
    })
      .then((res) => {
        if (!res.ok) throw new Error("Failed to update username");
        return res.json();
      })
      .then(() => {
        toast.success(t("common.updated_successfully", "用户名已更新"));
        void refresh();
      })
      .catch((err) => toast.error(err.message))
      .finally(() => setUsernameSaving(false));
  }

  function handleSubmitPasswordChange(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setPasswordSaving(true);
    const form = event.currentTarget as HTMLFormElement;
    const password = (form.elements.namedItem("password") as HTMLInputElement).value;
    fetch("/api/admin/update/user", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        uuid: account?.uuid,
        password,
      }),
    })
      .then((res) => {
        if (!res.ok) throw new Error("Failed to update password");
        return res.json();
      })
      .then(() => {
        toast.success(t("common.updated_successfully", "密码已更新"));
        form.reset();
      })
      .catch((err) => toast.error(err.message))
      .finally(() => setPasswordSaving(false));
  }

  const generateTwoFa = () => {
    setTwoFaLoading(true);
    setTwoFaQr(null);
    setTwoFaSecret(null);
    setEnableCode("");
    fetch("/api/admin/2fa/generate")
      .then((res) => res.json())
      .then((data) => {
        if (data.status === "success" && data.data) {
          setTwoFaQr(data.data.qr_code);
          setTwoFaSecret(data.data.secret);
        } else {
          toast.error(data.message || t("common.error"));
        }
      })
      .catch((err) => toast.error(err.message))
      .finally(() => setTwoFaLoading(false));
  };

  const handleEnableTwoFa = async (e: React.FormEvent) => {
    e.preventDefault();
    const code = enableCode.trim();
    if (!/^\d{6}$/.test(code)) {
      toast.error(t("account.2fa_code_invalid", "请输入 6 位数字验证码"));
      return;
    }

    setTwoFaSubmitting(true);
    try {
      const res = await fetch("/api/admin/2fa/enable", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ code }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok || data.status === "error") {
        toast.error(data.message || t("account.2fa_enable_failed", "启用 2FA 失败"));
        return;
      }
      toast.success(t("account.2fa_enable_success", "双因素认证已成功启用"));
      setEnableDialogOpen(false);
      setEnableCode("");
      await refresh();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t("common.error", "请求失败"));
    } finally {
      setTwoFaSubmitting(false);
    }
  };

  const handleDisableTwoFa = async (e: React.FormEvent) => {
    e.preventDefault();
    const code = disableCode.trim();
    if (!/^\d{6}$/.test(code)) {
      toast.error(t("account.2fa_code_invalid", "请输入 6 位数字验证码"));
      return;
    }

    setDisableSubmitting(true);
    try {
      const res = await fetch("/api/admin/2fa/disable", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ code }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok || data.status === "error") {
        toast.error(data.message || t("account.2fa_disable_failed", "关闭 2FA 失败"));
        return;
      }
      toast.success(t("account.2fa_disable_success", "双因素认证已关闭"));
      setDisableDialogOpen(false);
      setDisableCode("");
      await refresh();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t("common.error", "请求失败"));
    } finally {
      setDisableSubmitting(false);
    }
  };

  return (
    <div className="flex flex-col gap-6 p-4 max-w-2xl">
      <h1 className="text-2xl font-bold">{t("account.title", "账号设置")}</h1>

      {/* 用户名 */}
      <div className="border rounded-lg p-4 flex flex-col gap-3">
        <h2 className="text-lg font-semibold">{t("account.username", "修改用户名")}</h2>
        <form onSubmit={handleSubmitUsernameChange} className="flex flex-col gap-3">
          <div>
            <label className="text-sm text-muted-foreground block mb-1">
              {t("account.current_username", "当前用户名")}
            </label>
            <TextField.Root
              name="username"
              defaultValue={account?.username || ""}
              required
            />
          </div>
          <Flex justify="end">
            <Button disabled={usernameSaving} type="submit">
              {t("common.save", "保存修改")}
            </Button>
          </Flex>
        </form>
      </div>

      {/* 修改密码 */}
      <div className="border rounded-lg p-4 flex flex-col gap-3">
        <h2 className="text-lg font-semibold">{t("account.change_password", "修改密码")}</h2>
        <form onSubmit={handleSubmitPasswordChange} className="flex flex-col gap-3">
          <div>
            <label className="text-sm text-muted-foreground block mb-1">
              {t("account.new_password", "新密码")}
            </label>
            <TextField.Root
              type="password"
              name="password"
              placeholder="••••••••"
              required
            />
          </div>
          <Flex justify="end">
            <Button disabled={passwordSaving} type="submit">
              {t("common.save", "更新密码")}
            </Button>
          </Flex>
        </form>
      </div>

      {/* 2FA 设置 */}
      <div className="border rounded-lg p-4 flex flex-col gap-3">
        <div className="flex justify-between items-center">
          <div>
            <h2 className="text-lg font-semibold">{t("account.2fa", "双因素认证 (2FA)")}</h2>
            <p className="text-sm text-muted-foreground">
              {account?.["2fa_enabled"]
                ? t("account.2fa_enabled_desc", "已启用 2FA 认证保护")
                : t("account.2fa_disabled_desc", "使用 Google Authenticator 或 OTP 应用增强账户安全")}
            </p>
          </div>
          <Badge color={account?.["2fa_enabled"] ? "green" : "gray"}>
            {account?.["2fa_enabled"] ? t("common.enabled", "已启用") : t("common.disabled", "未启用")}
          </Badge>
        </div>

        {!account?.["2fa_enabled"] ? (
          <Dialog.Root
            open={enableDialogOpen}
            onOpenChange={(nextOpen) => {
              setEnableDialogOpen(nextOpen);
              if (nextOpen) {
                generateTwoFa();
              }
            }}
          >
            <Dialog.Trigger>
              <Button disabled={twoFaLoading}>
                {t("account.enable_2fa", "绑定 2FA")}
              </Button>
            </Dialog.Trigger>
            <Dialog.Content maxWidth="420px">
              <Dialog.Title>{t("account.enable_2fa", "绑定双因素认证")}</Dialog.Title>
              <Dialog.Description size="2" mb="3">
                {t("account.2fa_scan_desc", "请使用身份验证器 App 扫描二维码后，输入 6 位动态验证码完成激活。")}
              </Dialog.Description>
              {twoFaQr ? (
                <form onSubmit={handleEnableTwoFa} className="flex flex-col gap-4">
                  <div className="flex flex-col items-center gap-2 py-2">
                    <img src={twoFaQr} alt="2FA QR Code" className="w-48 h-48 border rounded bg-white p-1" />
                    <p className="text-xs text-muted-foreground font-mono break-all select-all">
                      {twoFaSecret}
                    </p>
                  </div>
                  <div>
                    <label className="text-sm font-medium block mb-1">
                      {t("account.2fa_code_label", "6 位验证码")}
                    </label>
                    <TextField.Root
                      value={enableCode}
                      onChange={(e) => setEnableCode(e.target.value.replace(/\D/g, "").slice(0, 6))}
                      placeholder="000000"
                      inputMode="numeric"
                      autoComplete="one-time-code"
                      disabled={twoFaSubmitting}
                      required
                    />
                  </div>
                  <Flex justify="end" gap="2" mt="2">
                    <Dialog.Close>
                      <Button type="button" variant="soft" color="gray" disabled={twoFaSubmitting}>
                        {t("common.cancel", "取消")}
                      </Button>
                    </Dialog.Close>
                    <Button type="submit" disabled={twoFaSubmitting || enableCode.trim().length !== 6}>
                      {twoFaSubmitting
                        ? t("common.submitting", "验证中...")
                        : t("account.confirm_enable_2fa", "验证并启用")}
                    </Button>
                  </Flex>
                </form>
              ) : (
                <div className="py-4">
                  <Loading />
                </div>
              )}
            </Dialog.Content>
          </Dialog.Root>
        ) : (
          <Dialog.Root
            open={disableDialogOpen}
            onOpenChange={(nextOpen) => {
              setDisableDialogOpen(nextOpen);
              if (!nextOpen) setDisableCode("");
            }}
          >
            <Dialog.Trigger>
              <Button color="red" variant="soft">
                {t("account.disable_2fa", "解绑 / 关闭 2FA")}
              </Button>
            </Dialog.Trigger>
            <Dialog.Content maxWidth="420px">
              <Dialog.Title>{t("account.disable_2fa", "关闭双因素认证")}</Dialog.Title>
              <Dialog.Description size="2" mb="3">
                {t("account.2fa_disable_confirm_desc", "请输入当前身份验证器中的 6 位动态验证码以确认关闭 2FA。")}
              </Dialog.Description>
              <form onSubmit={handleDisableTwoFa} className="flex flex-col gap-4">
                <div>
                  <label className="text-sm font-medium block mb-1">
                    {t("account.2fa_code_label", "6 位验证码")}
                  </label>
                  <TextField.Root
                    value={disableCode}
                    onChange={(e) => setDisableCode(e.target.value.replace(/\D/g, "").slice(0, 6))}
                    placeholder="000000"
                    inputMode="numeric"
                    autoComplete="one-time-code"
                    disabled={disableSubmitting}
                    required
                  />
                </div>
                <Flex justify="end" gap="2" mt="2">
                  <Dialog.Close>
                    <Button type="button" variant="soft" color="gray" disabled={disableSubmitting}>
                      {t("common.cancel", "取消")}
                    </Button>
                  </Dialog.Close>
                  <Button
                    type="submit"
                    color="red"
                    disabled={disableSubmitting || disableCode.trim().length !== 6}
                  >
                    {disableSubmitting
                      ? t("common.submitting", "处理中...")
                      : t("account.confirm_disable_2fa", "确认关闭")}
                  </Button>
                </Flex>
              </form>
            </Dialog.Content>
          </Dialog.Root>
        )}
      </div>
    </div>
  );
}
