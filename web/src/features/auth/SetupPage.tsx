import { AlertCircle, Moon, Sun } from "lucide-react";
import { type FormEvent, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import { api, toApiError, unwrap } from "@/api/client";
import { BrandMark } from "@/components/layout/AppShell";
import { Alert, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { FlagIcon } from "@/components/watchpost/FlagIcon";
import { FormField } from "@/components/watchpost/FormControls";
import { useAuth } from "@/features/auth/AuthContext";
import { setAppLocale, translateErrorCode } from "@/i18n";
import { useTheme } from "@/lib/theme";

export function SetupPage() {
  const { t, i18n } = useTranslation();
  const { initialized, setupTokenRequired, applySessionToken } = useAuth();
  const { resolved, toggleTheme } = useTheme();
  const navigate = useNavigate();

  const [username, setUsername] = useState("admin");
  const [email, setEmail] = useState("");
  const [setupToken, setSetupToken] = useState("");
  const [password, setPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    document.title = `${t("auth.setupTitle")} · Watchpost`;
  }, [t]);

  useEffect(() => {
    if (initialized) {
      void navigate("/", { replace: true });
    }
  }, [initialized, navigate]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);

    if (password.length < 8) {
      setError(t("auth.passwordHint"));
      return;
    }
    if (password !== confirmPassword) {
      setError(t("auth.passwordMismatch"));
      return;
    }

    setSubmitting(true);
    try {
      const data = unwrap(
        await api.POST("/api/v1/auth/setup", {
          body: {
            username: username.trim(),
            email: email.trim() || undefined,
            password,
            setup_token: setupTokenRequired ? setupToken.trim() || undefined : undefined,
          },
        }),
      );
      await applySessionToken(data.token);
      void navigate("/", { replace: true });
    } catch (err) {
      const apiErr = toApiError(err);
      setError(translateErrorCode(apiErr.code, apiErr.message, apiErr.params));
    } finally {
      setSubmitting(false);
    }
  };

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
              {t("auth.setupTitle")}
            </h1>
            <p className="mt-1.5 text-sm leading-relaxed text-muted-foreground">
              {t("auth.setupSubtitle")}
            </p>
          </div>

          {error ? (
            <Alert variant="error" className="mb-5">
              <AlertCircle aria-hidden="true" />
              <AlertTitle>{error}</AlertTitle>
            </Alert>
          ) : null}

          <form onSubmit={(e) => void handleSubmit(e)} className="flex flex-col gap-4">
            <FormField
              id="setup-username"
              label={t("auth.username")}
              hint={t("auth.usernameHint")}
              required
            >
              <Input
                id="setup-username"
                name="username"
                autoComplete="username"
                placeholder={t("auth.usernamePlaceholder")}
                required
                minLength={2}
                maxLength={64}
                value={username}
                onChange={(e) => setUsername(e.target.value)}
              />
            </FormField>

            <FormField
              id="setup-email"
              label={t("auth.email")}
              hint={t("auth.emailHint")}
              optionalLabel={t("common.optional")}
            >
              <Input
                id="setup-email"
                name="email"
                type="email"
                autoComplete="email"
                placeholder="ops@company.example"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
              />
            </FormField>

            <FormField
              id="setup-password"
              label={t("auth.password")}
              hint={t("auth.passwordHint")}
              required
            >
              <Input
                id="setup-password"
                name="password"
                type="password"
                autoComplete="new-password"
                placeholder={t("auth.newPasswordPlaceholder")}
                required
                minLength={8}
                maxLength={128}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
              />
            </FormField>

            <FormField id="setup-confirm" label={t("auth.confirmPassword")} required>
              <Input
                id="setup-confirm"
                name="confirm_password"
                type="password"
                autoComplete="new-password"
                placeholder={t("auth.confirmPasswordPlaceholder")}
                required
                minLength={8}
                maxLength={128}
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
              />
            </FormField>

            {setupTokenRequired ? (
              <FormField
                id="setup-token"
                label={t("errors.fields.setup_token")}
                hint={t("auth.setupTokenHelp")}
                required
              >
                <Input
                  id="setup-token"
                  name="setup_token"
                  aria-describedby="setup-token-hint"
                  autoComplete="one-time-code"
                  className="font-mono"
                  placeholder="wpb_..."
                  required
                  value={setupToken}
                  onChange={(e) => setSetupToken(e.target.value)}
                />
              </FormField>
            ) : null}

            <Button type="submit" size="lg" loading={submitting} className="mt-2 w-full">
              {t("auth.createAdmin")}
            </Button>
          </form>
        </div>
      </main>
    </div>
  );
}
