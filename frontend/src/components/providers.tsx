"use client";

import * as React from "react";
import { ThemeProvider as NextThemesProvider } from "next-themes";
import { ThemeProvider } from "@/contexts/ThemeContext";
import { RPC2Provider } from "@/contexts/RPC2Context";
import { PublicInfoProvider } from "@/contexts/PublicInfoContext";
import { AccountProvider } from "@/contexts/AccountContext";
import { NodeListProvider } from "@/contexts/NodeListContext";
import { LiveDataProvider } from "@/contexts/LiveDataContext";
import { Toaster } from "@/components/ui/sonner";
import { OfflineIndicator } from "@/components/OfflineIndicator";
import ErrorBoundary from "@/components/ErrorBoundary";
import i18n, { detectClientLanguage } from "@/i18n/config";

function I18nClientLanguageSync() {
  React.useEffect(() => {
    const detectedLanguage = detectClientLanguage();
    if (i18n.language !== detectedLanguage) {
      void i18n.changeLanguage(detectedLanguage);
    }
  }, []);

  return null;
}

export function Providers({ children }: { children: React.ReactNode }) {
  return (
    <ErrorBoundary>
      <NextThemesProvider
        attribute="class"
        defaultTheme="system"
        enableSystem
        disableTransitionOnChange
      >
        <I18nClientLanguageSync />
        <PublicInfoProvider>
          <AccountProvider>
            <ThemeProvider>
              <RPC2Provider>
                <NodeListProvider>
                  <LiveDataProvider>
                    {children}
                    <Toaster />
                    <OfflineIndicator />
                  </LiveDataProvider>
                </NodeListProvider>
              </RPC2Provider>
            </ThemeProvider>
          </AccountProvider>
        </PublicInfoProvider>
      </NextThemesProvider>
    </ErrorBoundary>
  );
}
