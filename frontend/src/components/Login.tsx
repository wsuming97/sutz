"use client";

import * as React from "react";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Flex } from "@/components/ui/flex";
import { Text } from "@/components/ui/text";
import { Input } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { useTranslation } from "react-i18next";
import { TablerSettings } from "./Icones/Tabler";
import { useAccount } from "@/contexts/AccountContext";
import { usePublicInfo } from "@/contexts/PublicInfoContext";
import { useMounted } from "@/hooks/useMounted";

type LoginDialogProps = {
  trigger?: React.ReactNode | string;
  autoOpen?: boolean;
  showSettings?: boolean;
  info?: string | React.ReactNode;
  onLoginSuccess?: () => void;
};

/**
 * 将 InnerLayout 提升至模块顶层，避免父组件重渲染时被 React 当作新组件类型卸载重挂导致输入丢失。
 * 同时复用根级 AccountProvider，消除登录态与 ThemeContext 割裂及重复 /api/me 请求。
 */
const LoginDialog = ({
  trigger,
  autoOpen = false,
  showSettings = true,
  info,
  onLoginSuccess,
}: LoginDialogProps) => {
  const { account, loading, error, refresh } = useAccount();
  const [t] = useTranslation();
  const mounted = useMounted();
  const [username, setUsername] = React.useState("");
  const [password, setPassword] = React.useState("");
  const [twoFac, setTwoFac] = React.useState("");
  const [errorMsg, setErrorMsg] = React.useState("");
  const [isLoading, setIsLoading] = React.useState(false);
  const [require2FA, setRequire2FA] = React.useState(false);
  const [open, setOpen] = React.useState(autoOpen || false);
  const { publicInfo } = usePublicInfo();

  const passwordLoginEnabled = !publicInfo?.disable_password_login;
  const oauthEnabled = !!publicInfo?.oauth_enable;
  const onlyOAuthLogin = oauthEnabled && !passwordLoginEnabled;
  const isFormValid =
    passwordLoginEnabled && username.trim() !== "" && password.trim() !== "";

  React.useEffect(() => {
    if (autoOpen) {
      setOpen(true);
    }
  }, [autoOpen]);

  const handleLogin = async () => {
    if (!isFormValid) {
      setErrorMsg(t("login.required", { defaultValue: "Username and password are required" }));
      return;
    }

    setErrorMsg("");
    setIsLoading(true);
    try {
      const res = await fetch("/api/login", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
        },
        body: JSON.stringify({
          username,
          password,
          ...(twoFac && !account?.["2fa_enabled"] ? { "2fa_code": twoFac } : {}),
        }),
      });
      const data = await res.json();
      if (res.status === 200) {
        await refresh();
        if (typeof onLoginSuccess === "function") {
          onLoginSuccess();
          return;
        }
        window.open("/admin", "_self");
      } else {
        if (data.message === "2FA code is required") {
          setRequire2FA(true);
          return;
        }
        setErrorMsg(data.message || t("login.failed", { defaultValue: "Login failed" }));
      }
    } catch (err) {
      setErrorMsg(t("login.network_error", { defaultValue: "Network error" }));
      console.error(err);
    } finally {
      setIsLoading(false);
    }
  };

  if (loading) {
    return <Button disabled>{mounted ? t("loading") : "Loading..."}</Button>;
  }
  if (error || !account) {
    return (
      <Button disabled className="text-destructive">
        Error
      </Button>
    );
  }
  if (account.logged_in) {
    if (!showSettings) {
      return null;
    }
    return (
      <a href="/admin" target="_blank" rel="noopener noreferrer">
        <Button variant="ghost" size="icon" aria-label="Admin">
          <TablerSettings />
        </Button>
      </a>
    );
  }

  if (onlyOAuthLogin && !autoOpen) {
    const redirect = () => {
      window.location.href = "/api/oauth";
    };
    if (trigger) {
      if (typeof trigger === "string") {
        return <Button onClick={redirect}>{trigger}</Button>;
      }
      return (
        <span onClick={redirect} style={{ cursor: "pointer", display: "inline-flex" }}>
          {trigger}
        </span>
      );
    }
    return <Button onClick={redirect}>{t("login.title")}</Button>;
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        {trigger ? trigger : <Button>{t("login.title")}</Button>}
      </DialogTrigger>
      <DialogContent className="max-w-[450px]">
        <DialogTitle>{t("login.title")}</DialogTitle>
        <DialogDescription className="mb-4" asChild>
          <div className="flex justify-center flex-col gap-2 text-sm text-muted-foreground">
            <span>{t("login.desc")}</span>
            {info && <span>{info}</span>}
          </div>
        </DialogDescription>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (isFormValid && !isLoading) {
              void handleLogin();
            }
          }}
        >
          <Flex direction="column" gap="3">
            {passwordLoginEnabled && (
              <>
                <label>
                  <Text as="div" size="2" weight="bold">
                    {t("login.username")}
                  </Text>
                  <Input
                    value={username}
                    onChange={(e) => setUsername(e.target.value)}
                    placeholder="admin"
                    disabled={isLoading}
                    autoComplete="username"
                    autoFocus
                  />
                </label>
                <label>
                  <Text as="div" size="2" weight="bold">
                    {t("login.password")}
                  </Text>
                  <Input
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    type="password"
                    placeholder={t("login.password_placeholder")}
                    disabled={isLoading}
                    autoComplete="current-password"
                  />
                </label>
                <label hidden={!require2FA}>
                  <Text as="div" size="2" weight="bold">
                    {t("login.two_factor")}
                  </Text>
                  <Input
                    value={twoFac}
                    onChange={(e) => setTwoFac(e.target.value)}
                    type="text"
                    inputMode="numeric"
                    placeholder="000000"
                    disabled={isLoading}
                    autoComplete="one-time-code"
                  />
                </label>
                {errorMsg && (
                  <Text as="div" size="2" className="text-destructive">
                    {errorMsg}
                  </Text>
                )}
                <Button
                  type="submit"
                  disabled={isLoading || !isFormValid}
                  style={{ opacity: isLoading || !isFormValid ? 0.6 : 1 }}
                >
                  {isLoading
                    ? t("login.logging_in", { defaultValue: "Logging in..." })
                    : t("login.title")}
                </Button>
              </>
            )}
            {publicInfo?.oauth_enable && (
              <Button
                onClick={() => {
                  window.location.href = "/api/oauth";
                }}
                variant={passwordLoginEnabled ? "outline" : "default"}
                disabled={isLoading}
                type="button"
              >
                {t("login.login_with", {
                  provider:
                    publicInfo?.oauth_provider === "generic"
                      ? "OAuth"
                      : publicInfo?.oauth_provider
                        ? publicInfo.oauth_provider.charAt(0).toUpperCase() +
                          publicInfo.oauth_provider.slice(1)
                        : "",
                })}
              </Button>
            )}
          </Flex>
        </form>
      </DialogContent>
    </Dialog>
  );
};

export default LoginDialog;
