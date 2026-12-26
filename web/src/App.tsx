import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MotionConfig } from "motion/react";
import { lazy, Suspense } from "react";
import { useTranslation } from "react-i18next";
import { BrowserRouter, Navigate, Outlet, Route, Routes, useLocation } from "react-router";
import { AppShell } from "@/components/layout/AppShell";
import { Spinner } from "@/components/ui/spinner";
import { AppErrorBoundary } from "@/components/watchpost/ErrorBoundary";
import { AppToastProvider } from "@/components/watchpost/ToastBridge";
import { AuthProvider, useAuth } from "@/features/auth/AuthContext";
import { useAccessibleValidationSync } from "@/lib/form-validation";

const LoginPage = lazy(() =>
  import("@/features/auth/LoginPage").then((m) => ({ default: m.LoginPage })),
);
const OidcCallbackPage = lazy(() =>
  import("@/features/auth/OidcCallbackPage").then((m) => ({ default: m.OidcCallbackPage })),
);
const SetupPage = lazy(() =>
  import("@/features/auth/SetupPage").then((m) => ({ default: m.SetupPage })),
);
const DashboardPage = lazy(() =>
  import("@/features/dashboard/DashboardPage").then((m) => ({ default: m.DashboardPage })),
);
const RulesPage = lazy(() =>
  import("@/features/rules/RulesPage").then((m) => ({ default: m.RulesPage })),
);
const WatchSourcesPage = lazy(() =>
  import("@/features/watch-sources/WatchSourcesPage").then((m) => ({
    default: m.WatchSourcesPage,
  })),
);
const ChannelsPage = lazy(() =>
  import("@/features/channels/ChannelsPage").then((m) => ({ default: m.ChannelsPage })),
);
const TemplatesPage = lazy(() =>
  import("@/features/templates/TemplatesPage").then((m) => ({ default: m.TemplatesPage })),
);
const TemplateComposerPage = lazy(() =>
  import("@/features/templates/TemplateComposerPage").then((m) => ({
    default: m.TemplateComposerPage,
  })),
);
const SharesPage = lazy(() =>
  import("@/features/shares/SharesPage").then((m) => ({ default: m.SharesPage })),
);
const DeliveriesPage = lazy(() =>
  import("@/features/deliveries/DeliveriesPage").then((m) => ({ default: m.DeliveriesPage })),
);
const DeliveryDetailPage = lazy(() =>
  import("@/features/deliveries/DeliveryDetailPage").then((m) => ({
    default: m.DeliveryDetailPage,
  })),
);
const QueuePage = lazy(() =>
  import("@/features/queue/QueuePage").then((m) => ({ default: m.QueuePage })),
);
const EventsPage = lazy(() =>
  import("@/features/events/EventsPage").then((m) => ({ default: m.EventsPage })),
);
const SettingsPage = lazy(() =>
  import("@/features/settings/SettingsPage").then((m) => ({ default: m.SettingsPage })),
);
const UsersPage = lazy(() =>
  import("@/features/users/UsersPage").then((m) => ({ default: m.UsersPage })),
);
const NotFoundPage = lazy(() =>
  import("@/features/NotFoundPage").then((m) => ({ default: m.NotFoundPage })),
);

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 10_000,
      refetchOnWindowFocus: false,
      retry: 1,
    },
  },
});

function ProtectedRoute() {
  const { t } = useTranslation();
  const { initialized, authRequired, authenticated, loading } = useAuth();
  const location = useLocation();

  if (loading) {
    return (
      <div className="flex min-h-dvh items-center justify-center bg-background text-muted-foreground">
        <div className="flex items-center gap-2.5 text-sm">
          <Spinner className="size-4 text-primary" />
          <span className="text-sm text-muted-foreground">{t("app.loading")}</span>
        </div>
      </div>
    );
  }

  if (!initialized) {
    return <Navigate to="/setup" replace />;
  }

  if (authRequired && !authenticated) {
    return <Navigate to="/login" state={{ from: location.pathname }} replace />;
  }

  return <Outlet />;
}

function RouteFallback() {
  const { t } = useTranslation();
  return (
    <div className="flex min-h-[42vh] items-center justify-center text-muted-foreground">
      <div className="flex items-center gap-2.5 text-sm">
        <Spinner className="size-4 text-primary" />
        <span className="text-sm text-muted-foreground">{t("app.loading")}</span>
      </div>
    </div>
  );
}

function AppRoutes() {
  useAccessibleValidationSync();

  return (
    <Suspense fallback={<RouteFallback />}>
      <Routes>
        <Route path="/setup" element={<SetupPage />} />
        <Route path="/login" element={<LoginPage />} />
        <Route path="/auth/oidc/callback/:slug" element={<OidcCallbackPage />} />

        <Route element={<ProtectedRoute />}>
          <Route element={<AppShell />}>
            <Route index element={<DashboardPage />} />
            <Route path="/rules" element={<RulesPage />} />
            <Route path="/watch-sources" element={<WatchSourcesPage />} />
            <Route path="/channels" element={<ChannelsPage />} />
            <Route path="/templates" element={<TemplatesPage />} />
            <Route path="/templates/new" element={<TemplateComposerPage />} />
            <Route path="/templates/:id" element={<TemplateComposerPage />} />
            <Route path="/studio" element={<Navigate to="/templates" replace />} />
            <Route path="/shares" element={<SharesPage />} />
            <Route path="/deliveries" element={<DeliveriesPage />} />
            <Route path="/deliveries/:id" element={<DeliveryDetailPage />} />
            <Route path="/queue" element={<QueuePage />} />
            <Route path="/events" element={<EventsPage />} />
            <Route path="/settings" element={<SettingsPage />} />
            <Route path="/users" element={<UsersPage />} />
            <Route path="*" element={<NotFoundPage />} />
          </Route>
        </Route>
      </Routes>
    </Suspense>
  );
}

export function App() {
  return (
    <div className="isolate relative flex min-h-svh flex-col">
      <AppErrorBoundary>
        <MotionConfig reducedMotion="user">
          <QueryClientProvider client={queryClient}>
            <AppToastProvider>
              <AuthProvider>
                <BrowserRouter>
                  <AppRoutes />
                </BrowserRouter>
              </AuthProvider>
            </AppToastProvider>
          </QueryClientProvider>
        </MotionConfig>
      </AppErrorBoundary>
    </div>
  );
}
