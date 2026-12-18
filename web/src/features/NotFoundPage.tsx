import { Activity, ArrowRight, Compass, GitBranch, Home, Search, Send } from "lucide-react";
import { useEffect } from "react";
import { useTranslation } from "react-i18next";
import { Link, useLocation, useOutletContext } from "react-router";
import { Button } from "@/components/ui/button";
import { Kbd } from "@/components/ui/kbd";
import { isApplePlatform } from "@/lib/platform";

interface ShellContext {
  openCommandPalette?: () => void;
}

export function NotFoundPage() {
  const { t } = useTranslation();
  const location = useLocation();
  const shellCtx = useOutletContext<ShellContext | null>();

  useEffect(() => {
    document.title = `404 · ${t("notFound.title")} · Watchpost`;
  }, [t]);

  const quickDestinations = [
    { to: "/rules", label: t("nav.rules"), icon: GitBranch },
    { to: "/deliveries", label: t("nav.deliveries"), icon: Send },
    { to: "/queue", label: t("nav.queue"), icon: Activity },
  ];

  return (
    <div className="mx-auto flex min-h-[64vh] w-full max-w-xl items-center justify-center py-8">
      <div className="w-full rounded-xl border border-border bg-card p-6 text-center sm:p-10">
        <div className="mx-auto mb-4 flex size-11 items-center justify-center rounded-lg border border-border bg-muted/50 text-muted-foreground">
          <Compass className="size-5" aria-hidden="true" />
        </div>

        <h1 className="text-xl font-semibold tracking-tight text-foreground sm:text-2xl">
          {t("notFound.title")}
        </h1>
        <p className="mx-auto mt-2 max-w-md text-sm leading-relaxed text-muted-foreground">
          {t("notFound.desc")}
        </p>

        <code className="mt-4 inline-flex max-w-full items-center truncate rounded-md border border-border bg-muted/50 px-3 py-1 font-mono text-xs text-foreground">
          {location.pathname}
        </code>

        <div className="mt-6 flex flex-wrap items-center justify-center gap-2">
          <Button variant="default" render={<Link to="/" />}>
            <Home aria-hidden="true" />
            <span>{t("notFound.returnHome")}</span>
          </Button>
          {shellCtx?.openCommandPalette ? (
            <Button variant="outline" onClick={shellCtx.openCommandPalette}>
              <Search aria-hidden="true" />
              <span>{t("notFound.openSearch")}</span>
              <Kbd className="ms-1">{isApplePlatform() ? "⌘K" : "Ctrl K"}</Kbd>
            </Button>
          ) : null}
        </div>

        <div className="mt-8 border-t border-border pt-5">
          <p className="mb-3 text-xs font-medium text-muted-foreground">
            {t("notFound.quickRoutes")}
          </p>
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
            {quickDestinations.map((dest) => {
              const Icon = dest.icon;
              return (
                <Link
                  key={dest.to}
                  to={dest.to}
                  className="flex items-center justify-between gap-2 rounded-lg border border-border bg-background px-3 py-2 text-xs font-medium text-foreground transition-colors hover:bg-accent"
                >
                  <span className="inline-flex items-center gap-2 truncate">
                    <Icon className="size-3.5 text-muted-foreground" aria-hidden="true" />
                    <span className="truncate">{dest.label}</span>
                  </span>
                  <ArrowRight className="size-3 text-muted-foreground" aria-hidden="true" />
                </Link>
              );
            })}
          </div>
        </div>
      </div>
    </div>
  );
}
