import { AlertCircle } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useParams, useSearchParams } from "react-router";
import { api, toApiError, unwrap } from "@/api/client";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { useAuth } from "@/features/auth/AuthContext";
import { translateErrorCode } from "@/i18n";

export function OidcCallbackPage() {
  const { t } = useTranslation();
  const { slug } = useParams();
  const [searchParams] = useSearchParams();
  const { applySessionToken } = useAuth();

  const code = searchParams.get("code") ?? "";
  const state = searchParams.get("state") ?? "";
  const errParam = searchParams.get("error_description") || searchParams.get("error");
  const initialError = errParam || (!slug || !code || !state ? t("auth.oidcFailed") : null);

  const [asyncError, setAsyncError] = useState<string | null>(null);
  const startedRef = useRef(false);

  useEffect(() => {
    if (startedRef.current || initialError || !slug) return;
    startedRef.current = true;

    const redirectUri = `${window.location.origin}/auth/oidc/callback/${encodeURIComponent(slug)}`;

    void (async () => {
      try {
        const res = unwrap(
          await api.POST("/api/v1/auth/oidc/{slug}/callback", {
            params: { path: { slug } },
            body: { code, state, redirect_uri: redirectUri },
          }),
        );
        await applySessionToken(res.token);
        const target = res.return_to && res.return_to.startsWith("/") ? res.return_to : "/";
        window.location.replace(target);
      } catch (err) {
        const apiErr = toApiError(err);
        setAsyncError(translateErrorCode(apiErr.code, apiErr.message, apiErr.params));
      }
    })();
  }, [slug, code, state, initialError, applySessionToken]);

  const error = initialError || asyncError;

  return (
    <div className="flex min-h-svh items-center justify-center bg-background px-4">
      <div className="w-full max-w-md rounded-xl border border-border bg-card p-6">
        {error ? (
          <div className="flex flex-col gap-4">
            <Alert variant="error">
              <AlertCircle aria-hidden="true" />
              <AlertTitle>{t("auth.oidcFailed")}</AlertTitle>
              <AlertDescription>{error}</AlertDescription>
            </Alert>
            <div>
              <Button render={<Link to="/login" />}>{t("auth.backToLogin")}</Button>
            </div>
          </div>
        ) : (
          <div className="flex items-center gap-3.5 py-2">
            <Spinner className="size-5 shrink-0 text-primary" />
            <div>
              <h1 className="text-base font-semibold text-foreground">
                {t("auth.oidcCompleting")}
              </h1>
              <p className="mt-0.5 text-sm text-muted-foreground">{t("auth.oidcCompletingDesc")}</p>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
