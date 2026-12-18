import { useCallback } from "react";
import { type NavigateOptions, type To, useNavigate } from "react-router";

export type TransitionDirection = "default" | "forward" | "backward";

/**
 * Direct SPA navigation wrapper. Keeps console route switches immediate and flicker-free.
 */
export function useViewNavigate() {
  const navigate = useNavigate();

  return useCallback(
    (to: To, _direction: TransitionDirection = "default", options?: NavigateOptions) => {
      void navigate(to, options);
    },
    [navigate],
  );
}
