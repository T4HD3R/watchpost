import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Activity,
  CornerDownLeft,
  FileSearch,
  FolderSearch,
  GitBranch,
  Languages,
  LayoutDashboard,
  LayoutTemplate,
  Moon,
  Plus,
  RefreshCw,
  Send,
  Settings,
  Sun,
  Users,
  Webhook,
} from "lucide-react";
import { type ComponentType, Fragment, useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import { api, unwrap } from "@/api/client";
import { Badge } from "@/components/ui/badge";
import {
  Command,
  CommandCollection,
  CommandDialog,
  CommandDialogPopup,
  CommandEmpty,
  CommandFooter,
  CommandGroup,
  CommandGroupLabel,
  CommandInput,
  CommandItem,
  CommandList,
  CommandPanel,
  CommandSeparator,
} from "@/components/ui/command";
import { Kbd, KbdGroup } from "@/components/ui/kbd";
import { useAuth } from "@/features/auth/AuthContext";
import { setAppLocale, type SupportedLocale } from "@/i18n";
import { useTheme } from "@/lib/theme";
import { useToast } from "./ToastBridge";

interface PaletteItem {
  value: string;
  label: string;
  subtitle?: string;
  keywords: string;
  badge?: string;
  icon: ComponentType<{ className?: string }>;
  onSelect: () => void;
}

interface PaletteGroup {
  value: string;
  items: PaletteItem[];
}

export interface CommandPaletteProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function CommandPalette({ open, onOpenChange }: CommandPaletteProps) {
  const { t, i18n } = useTranslation();
  const { isAdmin, canOperate, authenticated, authRequired } = useAuth();
  const { resolved, toggleTheme } = useTheme();
  const { pushToast } = useToast();
  const queryClient = useQueryClient();
  const navigate = useNavigate();

  const [query, setQuery] = useState("");
  const canQuery = !authRequired || authenticated;

  const handleOpenChange = useCallback(
    (next: boolean) => {
      if (!next) setQuery("");
      onOpenChange(next);
    },
    [onOpenChange],
  );

  // Bind Cmd/Ctrl + K globally.
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        handleOpenChange(!open);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, handleOpenChange]);

  const rulesQuery = useQuery({
    queryKey: ["rules"],
    enabled: open && canQuery,
    queryFn: async () => unwrap(await api.GET("/api/v1/rules")),
    staleTime: 30_000,
  });

  const channelsQuery = useQuery({
    queryKey: ["channels"],
    enabled: open && canQuery,
    queryFn: async () => unwrap(await api.GET("/api/v1/channels")),
    staleTime: 30_000,
  });

  const templatesQuery = useQuery({
    queryKey: ["templates"],
    enabled: open && canQuery,
    queryFn: async () => unwrap(await api.GET("/api/v1/templates")),
    staleTime: 30_000,
  });

  const deliveriesQuery = useQuery({
    queryKey: ["deliveries", "palette-recent"],
    enabled: open && canQuery,
    queryFn: async () =>
      unwrap(await api.GET("/api/v1/deliveries", { params: { query: { limit: 6, offset: 0 } } })),
    staleTime: 15_000,
  });

  const currentLocale: SupportedLocale = i18n.language.startsWith("zh") ? "zh-CN" : "en";
  const nextLocale: SupportedLocale = currentLocale === "en" ? "zh-CN" : "en";

  const groups: PaletteGroup[] = useMemo(() => {
    const go = (to: string) => {
      handleOpenChange(false);
      void navigate(to);
    };

    const navItems: PaletteItem[] = [
      {
        value: "nav-dashboard",
        label: t("nav.dashboard"),
        subtitle: "/",
        keywords: "dashboard overview home telemetry metrics 首页 概览",
        icon: LayoutDashboard,
        onSelect: () => go("/"),
      },
      {
        value: "nav-rules",
        label: t("nav.rules"),
        subtitle: "/rules",
        keywords: "rules automation fanout cron schedule 规则",
        icon: GitBranch,
        onSelect: () => go("/rules"),
      },
      {
        value: "nav-watch-sources",
        label: t("nav.watchSources"),
        subtitle: "/watch-sources",
        keywords: "watch sources directory folder sandbox fsnotify 监控源",
        icon: FolderSearch,
        onSelect: () => go("/watch-sources"),
      },
      {
        value: "nav-channels",
        label: t("nav.channels"),
        subtitle: "/channels",
        keywords: "channels smtp webhook slack discord telegram feishu dingtalk s3 通道",
        icon: Webhook,
        onSelect: () => go("/channels"),
      },
      {
        value: "nav-templates",
        label: t("nav.templates"),
        subtitle: "/templates",
        keywords: "templates email im webhook blocks html markdown composer 消息模板 模板",
        icon: LayoutTemplate,
        onSelect: () => go("/templates"),
      },
      {
        value: "nav-deliveries",
        label: t("nav.deliveries"),
        subtitle: "/deliveries",
        keywords: "deliveries history audit retry failed 投递 记录",
        icon: Send,
        onSelect: () => go("/deliveries"),
      },
      {
        value: "nav-shares",
        label: t("shares.title"),
        subtitle: "/shares",
        keywords: "share links recipient 交付链接",
        icon: Send,
        onSelect: () => go("/shares"),
      },
      {
        value: "quick-share",
        label: t("shares.quick"),
        subtitle: "/shares",
        keywords: "upload quick share 快速分享",
        icon: Send,
        onSelect: () => go("/shares?new=1"),
      },
      {
        value: "nav-queue",
        label: t("nav.queue"),
        subtitle: "/queue",
        keywords: "queue live workers lease backlog 队列 监控",
        icon: Activity,
        onSelect: () => go("/queue"),
      },
      {
        value: "nav-events",
        label: t("nav.events"),
        subtitle: "/events",
        keywords: "file events watcher unmatched filesystem 事件",
        icon: FileSearch,
        onSelect: () => go("/events"),
      },
      {
        value: "nav-settings",
        label: t("nav.settings"),
        subtitle: "/settings",
        keywords: "settings branding oidc backup dry run 设置",
        icon: Settings,
        onSelect: () => go("/settings"),
      },
    ];

    if (isAdmin) {
      navItems.push({
        value: "nav-users",
        label: t("nav.users"),
        subtitle: "/users",
        keywords: "users rbac roles admin operator viewer 用户",
        icon: Users,
        onSelect: () => go("/users"),
      });
    }

    const actionItems: PaletteItem[] = [
      {
        value: "act-theme",
        label: resolved === "dark" ? t("theme.switchToLight") : t("theme.switchToDark"),
        keywords: "theme dark light mode appearance 主题 深色 浅色",
        icon: resolved === "dark" ? Sun : Moon,
        onSelect: () => {
          toggleTheme();
          handleOpenChange(false);
        },
      },
      {
        value: "act-locale",
        label: `${t("locale.label")}: ${nextLocale === "zh-CN" ? t("locale.zhCN") : t("locale.en")}`,
        keywords: "language locale english chinese 中文 英文 语言",
        icon: Languages,
        onSelect: () => {
          setAppLocale(nextLocale);
          handleOpenChange(false);
        },
      },
      {
        value: "act-refresh",
        label: t("command.refreshTelemetry", { defaultValue: t("common.refresh") }),
        keywords: "refresh reload invalidate telemetry sync 刷新",
        icon: RefreshCw,
        onSelect: () => {
          void queryClient.invalidateQueries();
          pushToast(t("common.refresh"), "info");
          handleOpenChange(false);
        },
      },
    ];

    if (canOperate) {
      actionItems.unshift({
        value: "act-new-template",
        label: t("templates.create"),
        subtitle: "/templates/new",
        keywords: "create new template composer 新建 模板",
        icon: Plus,
        onSelect: () => go("/templates/new"),
      });
    }

    const result: PaletteGroup[] = [
      { value: t("command.groupNavigate", { defaultValue: "Navigate" }), items: navItems },
      { value: t("command.groupActions", { defaultValue: "Quick actions" }), items: actionItems },
    ];

    const rules = (rulesQuery.data?.items ?? []).slice(0, 6);
    if (rules.length > 0) {
      result.push({
        value: t("nav.rules"),
        items: rules.map((r) => ({
          value: `rule-${r.id}`,
          label: r.name,
          subtitle:
            r.path_pattern ||
            r.cron_expression ||
            (r.trigger_kind === "manual"
              ? t("ingestCurl.triggerLabel")
              : t(`triggers.${r.trigger_kind}`, { defaultValue: r.trigger_kind })),
          keywords: `${r.name} ${r.description ?? ""} ${r.path_pattern ?? ""} ${r.trigger_kind}`,
          badge: r.auto_paused_at
            ? t("rules.autoPausedBadge")
            : r.enabled
              ? t("common.enabled")
              : t("common.disabled"),
          icon: GitBranch,
          onSelect: () => go("/rules"),
        })),
      });
    }

    const channels = (channelsQuery.data?.items ?? []).slice(0, 6);
    if (channels.length > 0) {
      result.push({
        value: t("nav.channels"),
        items: channels.map((c) => ({
          value: `channel-${c.id}`,
          label: c.name,
          subtitle: `${t(`drivers.${c.driver}`, { defaultValue: c.driver })} · ${t(`categories.${c.category}`, { defaultValue: c.category })}`,
          keywords: `${c.name} ${c.driver} ${c.category} ${c.id}`,
          badge: c.consecutive_failures > 0 ? t("status.degraded") : t("status.healthy"),
          icon: Webhook,
          onSelect: () => go("/channels"),
        })),
      });
    }

    const templates = (templatesQuery.data?.items ?? []).slice(0, 6);
    if (templates.length > 0) {
      result.push({
        value: t("nav.templates"),
        items: templates.map((tpl) => ({
          value: `tpl-${tpl.id}`,
          label: tpl.name,
          subtitle: `${tpl.key} · ${t(`templates.modes.${tpl.mode}`, { defaultValue: tpl.mode })}`,
          keywords: `${tpl.name} ${tpl.key} ${tpl.category} ${tpl.mode}`,
          icon: LayoutTemplate,
          onSelect: () => go(`/templates/${tpl.id}`),
        })),
      });
    }

    const deliveries = deliveriesQuery.data?.items ?? [];
    if (deliveries.length > 0) {
      result.push({
        value: t("dashboard.recentDeliveries"),
        items: deliveries.map((dlv) => ({
          value: `dlv-${dlv.id}`,
          label: dlv.plan?.rule_name || dlv.id,
          subtitle: `${dlv.channel_name} · ${dlv.id}`,
          keywords: `${dlv.id} ${dlv.plan?.rule_name ?? ""} ${dlv.channel_name} ${dlv.status}`,
          badge: t(`status.${dlv.status}`, { defaultValue: dlv.status }),
          icon: Send,
          onSelect: () => go(`/deliveries/${dlv.id}`),
        })),
      });
    }

    return result;
  }, [
    canOperate,
    channelsQuery.data?.items,
    deliveriesQuery.data?.items,
    handleOpenChange,
    isAdmin,
    navigate,
    nextLocale,
    pushToast,
    queryClient,
    resolved,
    rulesQuery.data?.items,
    t,
    templatesQuery.data?.items,
    toggleTheme,
  ]);

  return (
    <CommandDialog open={open} onOpenChange={handleOpenChange}>
      <CommandDialogPopup>
        <Command
          items={groups}
          value={query}
          onValueChange={(nextValue) => setQuery(nextValue)}
          itemToStringValue={(raw: unknown) => {
            const item = raw as PaletteItem;
            return `${item.label} ${item.subtitle ?? ""} ${item.keywords}`;
          }}
        >
          <CommandInput
            placeholder={t("command.placeholder", {
              defaultValue: "Search pages, rules, channels, deliveries, or actions...",
            })}
          />
          <CommandPanel>
            <CommandEmpty>
              {t("command.empty", { defaultValue: "No matching routes, entities, or actions." })}
            </CommandEmpty>
            <CommandList>
              {(group: PaletteGroup, idx: number) => (
                <Fragment key={group.value}>
                  {idx > 0 ? <CommandSeparator /> : null}
                  <CommandGroup items={group.items}>
                    <CommandGroupLabel>{group.value}</CommandGroupLabel>
                    <CommandCollection>
                      {(item: PaletteItem) => {
                        const Icon = item.icon;
                        return (
                          <CommandItem
                            key={item.value}
                            value={item}
                            onClick={item.onSelect}
                            className="gap-2.5"
                          >
                            <Icon
                              className="size-4 shrink-0 text-muted-foreground"
                              aria-hidden="true"
                            />
                            <div className="flex min-w-0 flex-1 flex-col">
                              <span className="truncate font-medium text-foreground">
                                {item.label}
                              </span>
                              {item.subtitle ? (
                                <span className="truncate text-xs text-muted-foreground">
                                  {item.subtitle}
                                </span>
                              ) : null}
                            </div>
                            {item.badge ? (
                              <Badge variant="outline" size="sm" className="shrink-0">
                                {item.badge}
                              </Badge>
                            ) : null}
                          </CommandItem>
                        );
                      }}
                    </CommandCollection>
                  </CommandGroup>
                </Fragment>
              )}
            </CommandList>
          </CommandPanel>
          <CommandFooter>
            <div className="flex items-center gap-3">
              <span className="inline-flex items-center gap-1.5">
                <Kbd>
                  <CornerDownLeft className="size-3" />
                </Kbd>
                <span>{t("command.hintOpen", { defaultValue: "Open" })}</span>
              </span>
              <span className="inline-flex items-center gap-1.5">
                <KbdGroup>
                  <Kbd>↑</Kbd>
                  <Kbd>↓</Kbd>
                </KbdGroup>
                <span>{t("command.hintMove", { defaultValue: "Navigate" })}</span>
              </span>
            </div>
            <span className="inline-flex items-center gap-1.5">
              <Kbd>Esc</Kbd>
              <span>{t("command.hintClose", { defaultValue: "Close" })}</span>
            </span>
          </CommandFooter>
        </Command>
      </CommandDialogPopup>
    </CommandDialog>
  );
}
