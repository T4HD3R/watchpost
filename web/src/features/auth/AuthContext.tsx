import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
} from "react";
import { api, getStoredToken, onUnauthorized, setStoredToken, unwrap } from "@/api/client";

export interface Principal {
  user_id?: string;
  username: string;
  display_name?: string;
  email?: string;
  avatar_url?: string;
  role: "viewer" | "operator" | "admin";
  is_machine: boolean;
  anonymous: boolean;
}

export interface SystemMeta {
  product: string;
  version: string;
  environment: string;
  recipient_origin?: string;
  dry_run: boolean;
  sandbox_unrestricted: boolean;
  watch_roots: string[];
  drivers: string[];
}

interface AuthContextValue {
  initialized: boolean;
  authRequired: boolean;
  setupTokenRequired: boolean;
  authenticated: boolean;
  loading: boolean;
  principal: Principal | null;
  meta: SystemMeta | null;
  isAdmin: boolean;
  canOperate: boolean;
  applySessionToken: (token: string) => Promise<void>;
  logout: () => Promise<void>;
  refreshAuth: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient();
  const [token, setToken] = useState<string | null>(() => getStoredToken());

  const statusQuery = useQuery({
    queryKey: ["auth", "status"],
    queryFn: async () => unwrap(await api.GET("/api/v1/auth/status")),
    staleTime: 15_000,
    retry: 1,
  });

  const metaQuery = useQuery({
    queryKey: ["system", "meta"],
    queryFn: async () => unwrap(await api.GET("/api/v1/meta")),
    staleTime: 30_000,
    retry: 1,
  });

  const initialized = statusQuery.data?.initialized ?? true;
  const authRequired = statusQuery.data?.auth_required ?? false;
  const setupTokenRequired = statusQuery.data?.setup_token_required ?? false;

  const shouldFetchMe = statusQuery.isSuccess && initialized && (!authRequired || Boolean(token));

  const meQuery = useQuery({
    queryKey: ["auth", "me", token ?? "anon"],
    enabled: shouldFetchMe,
    queryFn: async () => unwrap(await api.GET("/api/v1/auth/me")),
    staleTime: 30_000,
    retry: false,
  });

  useEffect(() => {
    return onUnauthorized(() => {
      if (getStoredToken()) {
        setStoredToken(null);
        setToken(null);
        void queryClient.invalidateQueries({ queryKey: ["auth"] });
      }
    });
  }, [queryClient]);

  const applySessionToken = useCallback(
    async (newToken: string) => {
      setStoredToken(newToken);
      setToken(newToken);
      await queryClient.invalidateQueries({ queryKey: ["auth"] });
      await queryClient.invalidateQueries({ queryKey: ["system", "meta"] });
    },
    [queryClient],
  );

  const logout = useCallback(async () => {
    try {
      await api.POST("/api/v1/auth/logout");
    } catch {
      // Clear local session even if token already expired server-side.
    }
    setStoredToken(null);
    setToken(null);
    queryClient.clear();
    await queryClient.invalidateQueries({ queryKey: ["auth", "status"] });
  }, [queryClient]);

  const refreshAuth = useCallback(async () => {
    await queryClient.invalidateQueries({ queryKey: ["auth"] });
    await queryClient.invalidateQueries({ queryKey: ["system", "meta"] });
  }, [queryClient]);

  const principal = (meQuery.data as Principal | undefined) ?? null;
  const authenticated = Boolean(principal) || (!authRequired && initialized);
  const loading = statusQuery.isLoading || (shouldFetchMe && meQuery.isLoading);

  const isAdmin = principal ? principal.role === "admin" : !authRequired;
  const canOperate = principal
    ? principal.role === "admin" || principal.role === "operator"
    : !authRequired;

  const value = useMemo<AuthContextValue>(
    () => ({
      initialized,
      authRequired,
      setupTokenRequired,
      authenticated,
      loading,
      principal,
      meta: (metaQuery.data as SystemMeta | undefined) ?? null,
      isAdmin,
      canOperate,
      applySessionToken,
      logout,
      refreshAuth,
    }),
    [
      initialized,
      authRequired,
      setupTokenRequired,
      authenticated,
      loading,
      principal,
      metaQuery.data,
      isAdmin,
      canOperate,
      applySessionToken,
      logout,
      refreshAuth,
    ],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error("useAuth must be used within AuthProvider");
  }
  return ctx;
}
