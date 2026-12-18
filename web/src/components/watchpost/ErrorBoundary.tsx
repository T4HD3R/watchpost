import { AlertTriangle, ChevronDown, Home, RotateCcw, Terminal } from "lucide-react";
import { Component, type ErrorInfo, type ReactNode, useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsiblePanel, CollapsibleTrigger } from "@/components/ui/collapsible";
import { CopyButton } from "./CopyButton";

interface ErrorFallbackViewProps {
  error: Error | null;
  componentStack: string | null;
  capturedAt: string;
  onReset: () => void;
}

function ErrorFallbackView({ error, componentStack, capturedAt, onReset }: ErrorFallbackViewProps) {
  const { t } = useTranslation();
  const [detailsOpen, setDetailsOpen] = useState(false);

  const diagnosticReport = [
    `Watchpost UI Runtime Exception`,
    `Timestamp: ${capturedAt}`,
    `Route: ${typeof window !== "undefined" ? window.location.pathname : "unknown"}`,
    `Message: ${error?.message || "Unexpected rendering error"}`,
    error?.stack ? `\nStack:\n${error.stack}` : "",
    componentStack ? `\nComponent Stack:${componentStack}` : "",
  ]
    .filter(Boolean)
    .join("\n");

  return (
    <div className="flex min-h-dvh items-center justify-center bg-background px-4 py-12 text-foreground">
      <div className="w-full max-w-xl rounded-xl border border-border bg-card p-6 text-center sm:p-10">
        <div className="mx-auto mb-4 flex size-11 items-center justify-center rounded-lg border border-destructive/25 bg-destructive/8 text-destructive-foreground">
          <AlertTriangle className="size-5" aria-hidden="true" />
        </div>

        <h1 className="text-xl font-semibold tracking-tight text-foreground sm:text-2xl">
          {t("errorPage.title", { defaultValue: "This view encountered an unexpected fault" })}
        </h1>
        <p className="mx-auto mt-2 max-w-md text-sm leading-relaxed text-muted-foreground">
          {t("errorPage.desc", {
            defaultValue:
              "Watchpost isolated the interface exception so your background file watchers, queue workers, and deliveries keep running undisturbed.",
          })}
        </p>

        {error?.message ? (
          <div className="mx-auto mt-5 max-w-lg rounded-lg border border-destructive/24 bg-destructive/6 px-3.5 py-2.5 text-start text-xs text-destructive-foreground">
            {error.message}
          </div>
        ) : null}

        <div className="mt-6 flex flex-wrap items-center justify-center gap-2">
          <Button variant="default" onClick={onReset}>
            <RotateCcw aria-hidden="true" />
            <span>{t("errorPage.retry", { defaultValue: "Reload interface" })}</span>
          </Button>
          <Button
            variant="outline"
            onClick={() => {
              window.location.assign("/");
            }}
          >
            <Home aria-hidden="true" />
            <span>{t("notFound.returnHome")}</span>
          </Button>
          <CopyButton
            value={diagnosticReport}
            label={t("errorPage.copyDiagnostics", { defaultValue: "Copy diagnostics" })}
            size="default"
          />
        </div>

        <Collapsible
          open={detailsOpen}
          onOpenChange={setDetailsOpen}
          className="mt-8 border-t border-border pt-4 text-start"
        >
          <CollapsibleTrigger
            render={
              <Button
                variant="ghost"
                size="sm"
                className="w-full justify-between text-xs text-muted-foreground"
              />
            }
          >
            <span className="inline-flex items-center gap-2">
              <Terminal className="size-3.5" aria-hidden="true" />
              <span>
                {t("errorPage.technicalTrace", { defaultValue: "Technical stack trace" })}
              </span>
            </span>
            <ChevronDown
              className={`size-3.5 transition-transform duration-200 ${detailsOpen ? "rotate-180" : ""}`}
              aria-hidden="true"
            />
          </CollapsibleTrigger>
          <CollapsiblePanel>
            <pre className="mt-2 max-h-56 overflow-auto rounded-lg border border-border bg-background p-3.5 font-mono text-xs leading-relaxed text-muted-foreground">
              {diagnosticReport}
            </pre>
          </CollapsiblePanel>
        </Collapsible>
      </div>
    </div>
  );
}

interface AppErrorBoundaryProps {
  children: ReactNode;
}

interface AppErrorBoundaryState {
  hasError: boolean;
  error: Error | null;
  componentStack: string | null;
  capturedAt: string;
}

export class AppErrorBoundary extends Component<AppErrorBoundaryProps, AppErrorBoundaryState> {
  state: AppErrorBoundaryState = {
    hasError: false,
    error: null,
    componentStack: null,
    capturedAt: "",
  };

  static getDerivedStateFromError(error: Error): Partial<AppErrorBoundaryState> {
    return {
      hasError: true,
      error,
      capturedAt: new Date().toISOString(),
    };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    this.setState({
      error,
      componentStack: info.componentStack ?? null,
    });
    if (import.meta.env.DEV) {
      console.error("[Watchpost ErrorBoundary]", error, info);
    }
  }

  private handleReset = () => {
    this.setState({
      hasError: false,
      error: null,
      componentStack: null,
      capturedAt: "",
    });
  };

  render() {
    if (this.state.hasError) {
      return (
        <ErrorFallbackView
          error={this.state.error}
          componentStack={this.state.componentStack}
          capturedAt={this.state.capturedAt}
          onReset={this.handleReset}
        />
      );
    }
    return this.props.children;
  }
}
