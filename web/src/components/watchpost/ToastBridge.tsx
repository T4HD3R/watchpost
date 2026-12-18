import { createContext, type ReactNode, useCallback, useContext } from "react";
import {
  AnchoredToastProvider,
  anchoredToastManager,
  ToastProvider,
  toastManager,
} from "@/components/ui/toast";

export type ToastTone = "success" | "error" | "info" | "warning";

interface ToastContextValue {
  pushToast: (message: string, tone?: ToastTone, description?: string) => void;
}

const ToastContext = createContext<ToastContextValue | null>(null);

export function AppToastProvider({ children }: { children: ReactNode }) {
  const pushToast = useCallback(
    (message: string, tone: ToastTone = "info", description?: string) => {
      toastManager.add({
        title: message,
        description,
        type: tone,
        // Keep error notifications visible longer so operators can read diagnostic codes.
        timeout: tone === "error" ? 12_000 : 4500,
      });
    },
    [],
  );

  return (
    <ToastProvider position="top-right">
      <AnchoredToastProvider>
        <ToastContext.Provider value={{ pushToast }}>{children}</ToastContext.Provider>
      </AnchoredToastProvider>
    </ToastProvider>
  );
}

export function useToast() {
  const ctx = useContext(ToastContext);
  if (!ctx) {
    throw new Error("useToast must be used within AppToastProvider");
  }
  return ctx;
}

export { anchoredToastManager, toastManager };
