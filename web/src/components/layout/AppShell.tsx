import {
  Activity,
  AlertTriangle,
  ChevronsUpDown,
  FileSearch,
  FolderSearch,
  GitBranch,
  LayoutDashboard,
  LayoutTemplate,
  LogOut,
  Menu as MenuIcon,
  Monitor,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  Search,
  Send,
  Link2,
  Settings,
  Sun,
  UserRound,
  Users,
  Webhook,
  X,
} from "lucide-react";
import { type ComponentType, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { NavLink, Outlet, useLocation, useNavigate } from "react-router";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Drawer, DrawerClose, DrawerPopup } from "@/components/ui/drawer";
import { Kbd, KbdGroup } from "@/components/ui/kbd";
import {
  Menu,
  MenuGroup,
  MenuItem,
  MenuPopup,
  MenuRadioGroup,
  MenuRadioItem,
  MenuSeparator,
  MenuSub,
  MenuSubPopup,
  MenuSubTrigger,
  MenuTrigger,
} from "@/components/ui/menu";
import { Tooltip, TooltipPopup, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
import { CommandPalette } from "@/components/watchpost/CommandPalette";
import { FlagIcon } from "@/components/watchpost/FlagIcon";
import { ProfileDialog } from "@/components/watchpost/ProfileDialog";
import { RoleBadge } from "@/components/watchpost/StatusBadges";
import { useToast } from "@/components/watchpost/ToastBridge";
import { UserAvatar } from "@/components/watchpost/UserAvatar";
import { useAuth } from "@/features/auth/AuthContext";
import { setAppLocale, type SupportedLocale } from "@/i18n";
import { isApplePlatform } from "@/lib/platform";
import { type ThemePreference, useTheme } from "@/lib/theme";
import { cn } from "@/lib/utils";

interface NavItem {
  to: string;
  labelKey: string;
  icon: ComponentType<{ className?: string; strokeWidth?: number }>;
  adminOnly?: boolean;
  end?: boolean;
}

interface NavGroup {
  labelKey: string;
  items: NavItem[];
}

const NAV_GROUPS: NavGroup[] = [
  {
    labelKey: "nav.overview",
    items: [{ to: "/", labelKey: "nav.dashboard", icon: LayoutDashboard, end: true }],
  },
  {
    labelKey: "nav.delivery",
    items: [
      { to: "/rules", labelKey: "nav.rules", icon: GitBranch },
      { to: "/watch-sources", labelKey: "nav.watchSources", icon: FolderSearch },
      { to: "/channels", labelKey: "nav.channels", icon: Webhook },
      { to: "/templates", labelKey: "nav.templates", icon: LayoutTemplate },
    ],
  },
  {
    labelKey: "nav.operations",
    items: [
      { to: "/deliveries", labelKey: "nav.deliveries", icon: Send },
      { to: "/shares", labelKey: "shares.title", icon: Link2 },
      { to: "/queue", labelKey: "nav.queue", icon: Activity },
      { to: "/events", labelKey: "nav.events", icon: FileSearch },
    ],
  },
  {
    labelKey: "nav.administration",
    items: [
      { to: "/settings", labelKey: "nav.settings", icon: Settings },
      { to: "/users", labelKey: "nav.users", icon: Users, adminOnly: true },
    ],
  },
];

export function BrandMark({ className }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 256 256"
      fill="none"
      aria-hidden="true"
      className={cn("size-7 shrink-0", className)}
    >
      <rect width="256" height="256" rx="56" fill="var(--primary)" />
      <g fill="var(--primary-foreground)" transform="translate(38.4,38.4) scale(0.7)">
        <path d="M20 64 L64 20 L200 20 L160 60 L84 60 L60 84 L60 160 L20 200 Z" />
        <path d="M236 192 L192 236 L56 236 L96 196 L172 196 L196 172 L196 96 L236 56 Z" />
        <path d="M128 84 L172 128 L128 172 L84 128 Z" />
      </g>
    </svg>
  );
}

export function AppShell() {
  const { t, i18n } = useTranslation();
  const { principal, meta, isAdmin, canOperate, authRequired, logout } = useAuth();
  const { preference, resolved, setPreference } = useTheme();
  const { pushToast } = useToast();
  const navigate = useNavigate();
  const location = useLocation();

  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  const [commandOpen, setCommandOpen] = useState(false);
  const [profileOpen, setProfileOpen] = useState(false);
  const mainRef = useRef<HTMLElement>(null);
  const prevPathRef = useRef(location.pathname);

  useEffect(() => {
    if (prevPathRef.current !== location.pathname) {
      prevPathRef.current = location.pathname;
      mainRef.current?.focus({ preventScroll: false });
    }
  }, [location.pathname]);

  const currentLocale: SupportedLocale = i18n.language.startsWith("zh") ? "zh-CN" : "en";
  const applePlatform = isApplePlatform();
  const canEditProfile = Boolean(principal && !principal.anonymous && !principal.is_machine);
  const accountDisplayName = principal?.anonymous
    ? t("app.name")
    : principal?.display_name?.trim() || principal?.username || t("app.name");

  const handleLogout = async () => {
    await logout();
    pushToast(t("auth.signedOut"), "info");
    void navigate("/login", { replace: true });
  };

  const renderUserMenuTrigger = () => (
    <Menu>
      <MenuTrigger
        className="flex min-w-0 flex-1 cursor-pointer items-center gap-2 rounded-lg px-2 py-1.5 text-left outline-none transition-colors hover:bg-accent/70 focus-visible:ring-2 focus-visible:ring-ring data-popup-open:bg-accent/80"
        aria-label={t("profile.accountMenu")}
      >
        {principal && !principal.anonymous ? (
          <UserAvatar name={accountDisplayName} avatarUrl={principal.avatar_url} size="sm" />
        ) : (
          <BrandMark className="size-6" />
        )}
        <span className="min-w-0 flex-1 truncate text-sm font-semibold tracking-tight text-foreground">
          {accountDisplayName}
        </span>
        <ChevronsUpDown className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
      </MenuTrigger>

      <MenuPopup align="start" sideOffset={6} className="w-60">
        <div className="flex items-center gap-2.5 px-2.5 py-2">
          {principal && !principal.anonymous ? (
            <UserAvatar name={accountDisplayName} avatarUrl={principal.avatar_url} size="md" />
          ) : (
            <BrandMark className="size-8" />
          )}
          <div className="min-w-0 flex-1">
            <p className="truncate text-sm font-medium text-foreground">{accountDisplayName}</p>
            <p className="truncate text-xs text-muted-foreground">
              {principal?.anonymous
                ? t("auth.anonymousSession")
                : principal?.email || `@${principal?.username ?? "user"}`}
            </p>
          </div>
          {principal ? <RoleBadge role={principal.role} /> : null}
        </div>

        {canEditProfile ? (
          <>
            <MenuSeparator />
            <MenuGroup>
              <MenuItem onClick={() => setProfileOpen(true)}>
                <UserRound aria-hidden="true" />
                <span>{t("profile.editProfile")}</span>
              </MenuItem>
            </MenuGroup>
          </>
        ) : null}

        <MenuSeparator />

        <MenuGroup>
          <MenuSub>
            <MenuSubTrigger>
              <FlagIcon locale={currentLocale} />
              <span>{t("locale.label")}</span>
            </MenuSubTrigger>
            <MenuSubPopup className="w-44">
              <MenuRadioGroup
                value={currentLocale}
                onValueChange={(next) => setAppLocale(next as SupportedLocale)}
              >
                <MenuRadioItem value="zh-CN">
                  <span className="inline-flex items-center gap-2">
                    <FlagIcon locale="zh-CN" />
                    <span>{t("locale.zhCN")}</span>
                  </span>
                </MenuRadioItem>
                <MenuRadioItem value="en">
                  <span className="inline-flex items-center gap-2">
                    <FlagIcon locale="en" />
                    <span>{t("locale.en")}</span>
                  </span>
                </MenuRadioItem>
              </MenuRadioGroup>
            </MenuSubPopup>
          </MenuSub>

          <MenuSub>
            <MenuSubTrigger>
              {resolved === "dark" ? <Moon aria-hidden="true" /> : <Sun aria-hidden="true" />}
              <span>{t("theme.label")}</span>
            </MenuSubTrigger>
            <MenuSubPopup className="w-44">
              <MenuRadioGroup
                value={preference}
                onValueChange={(next) => setPreference(next as ThemePreference)}
              >
                <MenuRadioItem value="light">
                  <span className="inline-flex items-center gap-2">
                    <Sun className="size-3.5 text-muted-foreground" aria-hidden="true" />
                    <span>{t("theme.light")}</span>
                  </span>
                </MenuRadioItem>
                <MenuRadioItem value="dark">
                  <span className="inline-flex items-center gap-2">
                    <Moon className="size-3.5 text-muted-foreground" aria-hidden="true" />
                    <span>{t("theme.dark")}</span>
                  </span>
                </MenuRadioItem>
                <MenuRadioItem value="system">
                  <span className="inline-flex items-center gap-2">
                    <Monitor className="size-3.5 text-muted-foreground" aria-hidden="true" />
                    <span>{t("theme.system")}</span>
                  </span>
                </MenuRadioItem>
              </MenuRadioGroup>
            </MenuSubPopup>
          </MenuSub>
        </MenuGroup>

        {authRequired && principal && !principal.anonymous ? (
          <>
            <MenuSeparator />
            <MenuGroup>
              <MenuItem variant="destructive" onClick={() => void handleLogout()}>
                <LogOut aria-hidden="true" />
                <span>{t("auth.signOut")}</span>
              </MenuItem>
            </MenuGroup>
          </>
        ) : null}
      </MenuPopup>
    </Menu>
  );

  const renderSidebarNav = (inDrawer = false) => (
    <div className="flex h-full flex-col bg-sidebar">
      {/* Workspace & account switcher row */}
      <div className="flex items-center gap-1 px-2.5 pb-1.5 pt-2.5">
        {renderUserMenuTrigger()}
        {inDrawer ? (
          <DrawerClose
            render={<Button variant="ghost" size="icon-sm" aria-label={t("app.closeNavigation")} />}
          >
            <X aria-hidden="true" />
          </DrawerClose>
        ) : (
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  variant="ghost"
                  size="icon-sm"
                  onClick={() => setSidebarCollapsed(true)}
                  aria-label={t("app.collapseSidebar")}
                  className="text-muted-foreground hover:text-foreground"
                />
              }
            >
              <PanelLeftClose className="size-4" aria-hidden="true" />
            </TooltipTrigger>
            <TooltipPopup side="right">{t("app.collapseSidebar")}</TooltipPopup>
          </Tooltip>
        )}
      </div>

      {/* Quick search trigger row */}
      <div className="px-2.5 pb-2">
        <Button
          variant="ghost"
          size="sm"
          onClick={() => {
            setMobileNavOpen(false);
            setCommandOpen(true);
          }}
          className="h-8 w-full justify-between px-2.5 font-normal text-muted-foreground hover:bg-accent/70 hover:text-foreground"
        >
          <span className="inline-flex min-w-0 items-center gap-2">
            <Search className="size-3.5 shrink-0" aria-hidden="true" />
            <span className="truncate">{t("common.search")}</span>
          </span>
          <KbdGroup className="opacity-75">
            <Kbd>{applePlatform ? "⌘" : "Ctrl"}</Kbd>
            <Kbd>K</Kbd>
          </KbdGroup>
        </Button>
      </div>

      {/* Navigation groups — clean spacing, no divider lines */}
      <nav
        aria-label={t("app.name")}
        className="flex-1 overflow-y-auto px-2.5 pb-4 pt-1 overscroll-contain"
      >
        <div className="flex flex-col gap-5">
          {NAV_GROUPS.map((group) => {
            const visibleItems = group.items.filter((item) => !item.adminOnly || isAdmin);
            if (visibleItems.length === 0) return null;
            return (
              <div key={group.labelKey}>
                <p className="mb-1 px-2.5 text-xs font-medium text-muted-foreground/80">
                  {t(group.labelKey)}
                </p>
                <ul className="flex flex-col gap-0.5">
                  {visibleItems.map((item) => {
                    const Icon = item.icon;
                    return (
                      <li key={item.to}>
                        <NavLink
                          to={item.to}
                          end={item.end}
                          onClick={() => setMobileNavOpen(false)}
                          className={({ isActive }) =>
                            cn(
                              "flex h-8 items-center gap-2.5 rounded-md px-2.5 text-sm outline-none",
                              "transition-[background-color,color] duration-150 ease-out",
                              "focus-visible:ring-2 focus-visible:ring-ring",
                              isActive
                                ? "bg-accent font-medium text-foreground"
                                : "font-normal text-muted-foreground hover:bg-accent/60 hover:text-foreground",
                            )
                          }
                        >
                          {({ isActive }) => (
                            <>
                              <Icon
                                className={cn(
                                  "size-4 shrink-0",
                                  isActive ? "text-primary" : "text-muted-foreground/85",
                                )}
                                strokeWidth={isActive ? 2 : 1.75}
                              />
                              <span className="truncate">{t(item.labelKey)}</span>
                            </>
                          )}
                        </NavLink>
                      </li>
                    );
                  })}
                </ul>
              </div>
            );
          })}
        </div>
      </nav>

      {/* Subtle brand footer in sidebar */}
      <div className="px-4 py-3 text-xs text-muted-foreground/70">
        <div className="flex items-center justify-between gap-2">
          <span className="inline-flex items-center gap-1.5 font-medium">
            <BrandMark className="size-4 rounded-[4px]" />
            <span>{t("app.name")}</span>
          </span>
          {meta?.version ? <span className="font-mono text-[11px]">v{meta.version}</span> : null}
        </div>
      </div>
    </div>
  );

  const isWideWorkspace = location.pathname.startsWith("/templates/");

  return (
    <TooltipProvider delay={250}>
      <div className="flex min-h-dvh bg-background text-foreground">
        <a
          href="#main-content"
          className="visually-hidden fixed start-3 top-3 z-50 rounded-lg bg-primary px-3 py-2 text-sm font-medium text-primary-foreground shadow-md"
        >
          {t("app.skipToContent")}
        </a>

        {/* Primary navigation sidebar (desktop) */}
        {!sidebarCollapsed ? (
          <aside className="hidden w-60 shrink-0 border-e border-border/70 bg-sidebar lg:sticky lg:top-0 lg:block lg:h-dvh">
            {renderSidebarNav(false)}
          </aside>
        ) : null}

        {/* Mobile navigation drawer */}
        <Drawer open={mobileNavOpen} onOpenChange={setMobileNavOpen} position="left">
          <DrawerPopup className="w-72 max-w-[85vw] p-0" variant="straight">
            {renderSidebarNav(true)}
          </DrawerPopup>
        </Drawer>

        {/* Right main content area — no full-width topbar on desktop */}
        <div className="flex min-w-0 flex-1 flex-col">
          {/* Mobile-only compact bar */}
          <div className="sticky top-0 z-20 flex h-12 items-center justify-between gap-2 bg-background/95 px-3 backdrop-blur-xs lg:hidden">
            <Button
              variant="ghost"
              size="icon-sm"
              onClick={() => setMobileNavOpen(true)}
              aria-label={t("app.openNavigation")}
            >
              <MenuIcon className="size-4" aria-hidden="true" />
            </Button>
            {canOperate && (
              <Button
                variant="ghost"
                size="icon-sm"
                onClick={() => navigate("/shares?new=1")}
                aria-label={t("shares.quick")}
              >
                <Link2 className="size-4" />
              </Button>
            )}
            <Button
              variant="ghost"
              size="icon-sm"
              onClick={() => setCommandOpen(true)}
              aria-label={t("common.search")}
            >
              <Search className="size-4" aria-hidden="true" />
            </Button>
          </div>

          {/* Floating expand toggle when desktop sidebar is collapsed */}
          {sidebarCollapsed ? (
            <div className="fixed start-3 top-3 z-30 hidden lg:block">
              <Tooltip>
                <TooltipTrigger
                  render={
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      onClick={() => setSidebarCollapsed(false)}
                      aria-label={t("app.expandSidebar")}
                      className="text-muted-foreground hover:bg-accent hover:text-foreground"
                    />
                  }
                >
                  <PanelLeftOpen className="size-4" aria-hidden="true" />
                </TooltipTrigger>
                <TooltipPopup side="right">{t("app.expandSidebar")}</TooltipPopup>
              </Tooltip>
            </div>
          ) : null}

          {meta?.dry_run || meta?.sandbox_unrestricted ? (
            <div className="flex flex-wrap items-center gap-3 bg-warning/8 px-5 py-2 text-xs font-medium text-warning-foreground sm:px-10">
              {meta?.dry_run ? (
                <output className="inline-flex items-center gap-1.5">
                  <AlertTriangle className="size-3.5 shrink-0" aria-hidden="true" />
                  <span>{t("app.dryRunBanner")}</span>
                </output>
              ) : null}
              {meta?.sandbox_unrestricted ? (
                <Badge variant="warning">
                  <AlertTriangle aria-hidden="true" />
                  <span>{t("app.sandboxUnrestricted")}</span>
                </Badge>
              ) : null}
            </div>
          ) : null}

          <main
            id="main-content"
            ref={mainRef}
            tabIndex={-1}
            className={cn(
              "mx-auto w-full flex-1 px-5 py-6 outline-none sm:px-10 sm:py-9",
              isWideWorkspace ? "max-w-[1440px]" : "max-w-5xl",
            )}
          >
            <Outlet context={{ openCommandPalette: () => setCommandOpen(true) }} />
          </main>
        </div>

        <CommandPalette open={commandOpen} onOpenChange={setCommandOpen} />
        <ProfileDialog open={profileOpen} onClose={() => setProfileOpen(false)} />
      </div>
    </TooltipProvider>
  );
}
