import { useCallback, useEffect, useState } from "react";

export type ThemePreference = "system" | "light" | "dark";
export type ResolvedTheme = "light" | "dark";

const STORAGE_KEY = "watchpost-color-scheme";

function getSystemTheme(): ResolvedTheme {
  if (typeof window === "undefined" || !window.matchMedia) {
    return "light";
  }
  return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

function readPreference(): ThemePreference {
  try {
    const val = localStorage.getItem(STORAGE_KEY);
    if (val === "light" || val === "dark") {
      return val;
    }
  } catch {
    // Ignore restricted storage environments.
  }
  return "system";
}

function suppressTransitionsBriefly(): void {
  if (typeof document === "undefined") return;
  const style = document.createElement("style");
  style.textContent = "*, *::before, *::after { transition: none !important; }";
  document.head.append(style);
  void document.body.offsetHeight;
  requestAnimationFrame(() => {
    requestAnimationFrame(() => {
      style.remove();
    });
  });
}

function applyThemeToDocument(pref: ThemePreference): void {
  if (typeof document === "undefined") return;
  let meta = document.querySelector<HTMLMetaElement>('meta[name="color-scheme"]');
  if (!meta) {
    meta = document.createElement("meta");
    meta.name = "color-scheme";
    document.head.append(meta);
  }
  meta.content = pref === "system" ? "light dark" : pref;

  const resolved: ResolvedTheme = pref === "system" ? getSystemTheme() : pref;
  document.documentElement.classList.toggle("dark", resolved === "dark");
}

const listeners = new Set<() => void>();
let currentPref: ThemePreference = readPreference();

// Ensure class is synced immediately on module evaluation.
applyThemeToDocument(currentPref);

function setGlobalPreference(next: ThemePreference): void {
  suppressTransitionsBriefly();
  currentPref = next;
  applyThemeToDocument(next);
  try {
    if (next === "system") {
      localStorage.removeItem(STORAGE_KEY);
    } else {
      localStorage.setItem(STORAGE_KEY, next);
    }
  } catch {
    // Theme still applies to current session even if persistence is blocked.
  }
  for (const l of listeners) {
    l();
  }
}

export function useTheme() {
  const [preference, setPreferenceState] = useState<ThemePreference>(currentPref);
  const [systemTheme, setSystemTheme] = useState<ResolvedTheme>(getSystemTheme);

  useEffect(() => {
    const sync = () => setPreferenceState(currentPref);
    listeners.add(sync);

    const mql = window.matchMedia("(prefers-color-scheme: dark)");
    const onSystemChange = (event: MediaQueryListEvent) => {
      suppressTransitionsBriefly();
      setSystemTheme(event.matches ? "dark" : "light");
      applyThemeToDocument(currentPref);
    };
    mql.addEventListener("change", onSystemChange);

    const onStorage = (event: StorageEvent) => {
      if (event.key === STORAGE_KEY) {
        const next = readPreference();
        suppressTransitionsBriefly();
        currentPref = next;
        applyThemeToDocument(next);
        setPreferenceState(next);
      }
    };
    window.addEventListener("storage", onStorage);

    return () => {
      listeners.delete(sync);
      mql.removeEventListener("change", onSystemChange);
      window.removeEventListener("storage", onStorage);
    };
  }, []);

  const resolved: ResolvedTheme = preference === "system" ? systemTheme : preference;

  const setPreference = useCallback((next: ThemePreference) => {
    setGlobalPreference(next);
  }, []);

  // Two-state quick toggle follows modern-web-guidance dark-mode-toggle:
  // target = opposite of currently rendered scheme; if target matches system, clear override so system resumes.
  const toggleTheme = useCallback(() => {
    const sys = getSystemTheme();
    const currentlyRendered: ResolvedTheme = currentPref === "system" ? sys : currentPref;
    const target: ResolvedTheme = currentlyRendered === "dark" ? "light" : "dark";
    setGlobalPreference(target === sys ? "system" : target);
  }, []);

  return {
    preference,
    systemTheme,
    resolved,
    setPreference,
    toggleTheme,
  };
}
