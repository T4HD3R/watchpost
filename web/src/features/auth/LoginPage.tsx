import { useQuery } from "@tanstack/react-query";
import { AlertCircle, KeyRound, Moon, Sun } from "lucide-react";
import { type FormEvent, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { useLocation, useNavigate } from "react-router";
import { api, toApiError, unwrap } from "@/api/client";
import { BrandMark } from "@/components/layout/AppShell";
import { Alert, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { FlagIcon } from "@/components/watchpost/FlagIcon";
import { FormField } from "@/components/watchpost/FormControls";
import { useAuth } from "@/features/auth/AuthContext";
import { setAppLocale, translateErrorCode } from "@/i18n";
import { useTheme } from "@/lib/theme";

export function LoginPage() {
  const { t, i18n } = useTranslation();
  const { initialized, authenticated, applySessionToken } = useAuth();
  const { resolved, toggleTheme } = useTheme();
  const navigate = useNavigate();
  const location = useLocation();

  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [oidcBusySlug, setOidcBusySlug] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const returnTo = (location.state as { from?: string } | null)?.from || "/";

  useEffect(() => {
    document.title = `${t("auth.loginTitle")} · Watchpost`;
  }, [t]);

  useEffect(() => {
    if (!initialized) {
      void navigate("/setup", { replace: true });
    } else if (authenticated) {
      void navigate(returnTo, { replace: true });
    }
  }, [initialized, authenticated, navigate, returnTo]);

  const providersQuery = useQuery({
    queryKey: ["auth", "oidc-providers-public"],
    queryFn: async () => unwrap(await api.GET("/api/v1/auth/oidc/providers")),
    staleTime: 60_000,
  });

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      const data = unwrap(
        await api.POST("/api/v1/auth/login", {
          body: { username: username.trim(), password },
        }),
      );
      await applySessionToken(data.token);
      void navigate(returnTo, { replace: true });
    } catch (err) {
      const apiErr = toApiError(err);
      setError(translateErrorCode(apiErr.code, apiErr.message, apiErr.params));
    } finally {
      setSubmitting(false);
    }
  };

  const handleOidcStart = async (slug: string) => {
    setError(null);
    setOidcBusySlug(slug);
    try {
      const redirectUri = `${window.location.origin}/auth/oidc/callback/${encodeURIComponent(slug)}`;
      const res = unwrap(
        await api.GET("/api/v1/auth/oidc/{slug}/start", {
          params: {
            path: { slug },
            query: { redirect_uri: redirectUri, return_to: returnTo },
          },
        }),
      );
      window.location.assign(res.authorization_url);
    } catch (err) {
      const apiErr = toApiError(err);
      setError(translateErrorCode(apiErr.code, apiErr.message, apiErr.params));
      setOidcBusySlug(null);
    }
  };

  const providers = providersQuery.data?.items ?? [];
  const isZh = i18n.language.startsWith("zh");

  return (
    <div className="relative flex min-h-svh flex-col items-center justify-center bg-background px-4 py-10">
      <div className="fixed end-4 top-4 flex items-center gap-1">
        <Button variant="ghost" size="sm" onClick={() => setAppLocale(isZh ? "en" : "zh-CN")}>
          <FlagIcon locale={isZh ? "en" : "zh-CN"} />
          <span>{isZh ? "English" : "中文"}</span>
        </Button>
        <Button
          variant="ghost"
          size="icon"
          onClick={toggleTheme}
          aria-label={resolved === "dark" ? t("theme.switchToLight") : t("theme.switchToDark")}
        >
          {resolved === "dark" ? <Sun aria-hidden="true" /> : <Moon aria-hidden="true" />}
        </Button>
      </div>

      <main className="w-full max-w-md">
        <div className="mb-6 flex items-center justify-center gap-2.5">
          <BrandMark />
          <span className="text-base font-semibold tracking-tight text-foreground">
            {t("app.name")}
          </span>
        </div>

        <div className="rounded-xl border border-border bg-card p-6 sm:p-8">
          <div className="mb-6">
            <h1 className="text-xl font-semibold leading-tight tracking-tight text-foreground">
              {t("auth.loginTitle")}
            </h1>
            <p className="mt-1.5 text-sm leading-relaxed text-muted-foreground">
              {t("auth.loginSubtitle")}
            </p>
          </div>

          {error ? (
            <Alert variant="error" className="mb-5">
              <AlertCircle aria-hidden="true" />
              <AlertTitle>{error}</AlertTitle>
            </Alert>
          ) : null}

          <form onSubmit={(e) => void handleSubmit(e)} className="flex flex-col gap-4">
            <FormField id="login-username" label={t("auth.username")} required>
              <Input
                id="login-username"
                name="username"
                autoComplete="username"
                placeholder={t("auth.usernamePlaceholder")}
                required
                value={username}
                onChange={(e) => setUsername(e.target.value)}
              />
            </FormField>

            <FormField id="login-password" label={t("auth.password")} required>
              <Input
                id="login-password"
                name="password"
                type="password"
                autoComplete="current-password"
                placeholder={t("auth.passwordPlaceholder")}
                required
                value={password}
                onChange={(e) => setPassword(e.target.value)}
              />
            </FormField>

            <Button type="submit" size="lg" loading={submitting} className="mt-2 w-full">
              {t("auth.signIn")}
            </Button>
          </form>

          {providers.length > 0 ? (
            <div className="mt-6">
              <div className="relative flex items-center gap-3 py-2">
                <Separator className="flex-1" />
                <span className="shrink-0 text-xs text-muted-foreground">
                  {t("auth.orContinueWith")}
                </span>
                <Separator className="flex-1" />
              </div>
              <div className="mt-3 flex flex-col gap-2">
                {providers.map((provider) => (
                  <Button
                    key={provider.id}
                    variant="outline"
                    size="lg"
                    disabled={oidcBusySlug !== null}
                    loading={oidcBusySlug === provider.slug}
                    onClick={() => void handleOidcStart(provider.slug)}
                    className="w-full"
                  >
                    <KeyRound aria-hidden="true" />
                    <span>{t("auth.continueWithProvider", { name: provider.name })}</span>
                  </Button>
                ))}
              </div>
            </div>
          ) : null}
        </div>
      </main>
    </div>
  );
}
