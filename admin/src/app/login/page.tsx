"use client";

import { PageTitle } from "@/components/DesignSystem";
import { useState } from "react";
import { useRouter } from "next/navigation";
import { Button } from "@/components/Button";
import { Input } from "@/components/Input";
import { HelpIcon } from "@/components/HelpIcon";
import { Card } from "@/components/Card";
import { LanguageProvider, LanguageSwitcher, translate, useLanguage } from "@/components/LanguageContext";

export default function Login() {
  return (
    <LanguageProvider>
      <LoginForm />
    </LanguageProvider>
  );
}

function LoginForm() {
  const [key, setKey] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const router = useRouter();
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (!key || loading) return;
    setError("");
    setLoading(true);
    try {
      const result = await fetch("/api/login", {
        method: "POST",
        body: JSON.stringify({ key }),
        headers: { "content-type": "application/json" },
      });
      if (result.ok) {
        router.push("/dashboard");
      } else {
        setError(result.status === 401 ? "Invalid API key." : "Could not sign in. Try again.");
      }
    } catch {
      setError("Could not sign in. Try again.");
    } finally {
      setLoading(false);
    }
  }

  return (
    <main className="flex min-h-dvh items-center justify-center bg-bg px-4 py-8">
      <Card className="w-full max-w-sm p-7 sm:p-8">
        <header className="mb-7 flex items-center justify-between gap-3">
          <div className="flex items-center gap-2.5">
            <span
              aria-hidden="true"
              className="flex size-9 items-center justify-center rounded-lg bg-accent text-sm font-bold text-accent-fg"
            >
              e
            </span>
            <PageTitle>eye</PageTitle>
          </div>
          <div className="flex items-center gap-2">
            <LanguageSwitcher />
            <HelpIcon title={t("Sign in")}>{t(process.env.NEXT_PUBLIC_OIDC_ENABLED === "true" ? "Enter your admin API key or use your configured single sign-on provider." : "Enter your admin API key to access the workspace.")}</HelpIcon>
          </div>
        </header>
        <form onSubmit={submit} className="space-y-4">
          <div>
            <label htmlFor="admin-api-key" className="mb-1.5 block text-sm font-medium text-fg">
              {t("Admin API key")}
            </label>
            <Input
              id="admin-api-key"
              type="password"
              dir="ltr"
              autoComplete="current-password"
              required
              value={key}
              onChange={(event) => {
                setKey(event.target.value);
                setError("");
              }}
              aria-invalid={Boolean(error)}
              aria-describedby={error ? "login-error" : undefined}
            />
          </div>
          {error && (
            <p id="login-error" role="alert" className="text-sm text-danger">
              {t(error)}
            </p>
          )}
          <Button type="submit" loading={loading} disabled={!key} className="w-full">
            {t("Sign in")}
          </Button>
        </form>
        {process.env.NEXT_PUBLIC_OIDC_ENABLED === "true" && (
          <a
            href="/api/oidc/start"
            className="mt-3 block rounded-lg border px-3 py-2 text-center text-sm font-medium text-fg hover:bg-surface-2"
          >
            {t("Sign in with SSO")}
          </a>
        )}
      </Card>
    </main>
  );
}
